package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type FileService struct {
	files     ports.FileProvider
	processes *ProcessService
	source    string
	now       func() time.Time
	// current is who this process runs as, which decides whose handles it may
	// close. It is a field so that a test can fix the account it speaks about.
	current func() (string, error)
}

func NewFileService(system ports.System) *FileService {
	return NewFileServiceWithProcessService(system, NewProcessService(system))
}

func NewFileServiceWithProcessService(system ports.System, processes *ProcessService) *FileService {
	return &FileService{
		files:     system,
		processes: processes,
		source:    resourceSource(),
		now:       time.Now,
		current:   currentUsername,
	}
}

// SetCurrentUserForTest fixes the user a release compares against. It exists
// so that a test can speak about "this user's processes" without depending on
// who runs the suite; production reads the real account.
func (s *FileService) SetCurrentUserForTest(name string) {
	s.current = func() (string, error) { return name, nil }
}

func (s *FileService) FindOwners(ctx context.Context, path string) (domain.Result[[]domain.FileOwner], error) {
	if strings.TrimSpace(path) == "" {
		return domain.Result[[]domain.FileOwner]{}, errors.New("file path must not be blank")
	}
	return s.collect(ctx, func() ([]domain.FileOwner, error) {
		return s.files.FindFileOwners(ctx, path)
	})
}

func (s *FileService) ListProcessFiles(ctx context.Context, pid int32) (domain.Result[[]domain.FileOwner], error) {
	if pid <= 0 {
		return domain.Result[[]domain.FileOwner]{}, fmt.Errorf("process ID must be positive, got %d", pid)
	}
	return s.collect(ctx, func() ([]domain.FileOwner, error) {
		return s.files.FindProcessFiles(ctx, pid)
	})
}

// ErrReleasingSelf is returned for this very process: closing a handle the
// tool holds would change it under itself.
var ErrReleasingSelf = errors.New("refusing to release a handle held by SysKit itself")

// ReleaseHandle closes one file handle a process holds, which releases the
// file without ending the process. It is an action, not a collection: the
// page asks once and reports what happened.
//
// It holds the same boundary the terminator does: SysKit closes a handle only
// in a process this user owns, and never in itself. Closing another user's
// handle is the same act on another user's work that ending their process
// would be, and the rule is decided here so it reads the same whether or not
// the tool happens to run elevated.
func (s *FileService) ReleaseHandle(ctx context.Context, pid int32, handle string, path string) error {
	if pid <= 0 {
		return fmt.Errorf("process ID must be positive, got %d", pid)
	}
	if int(pid) == os.Getpid() {
		return ErrReleasingSelf
	}
	closer, ok := s.files.(ports.FileHandleCloser)
	if !ok {
		return fmt.Errorf("%w: releasing a file handle", domain.ErrUnsupported)
	}
	process, err := s.processes.GetProcess(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if process.Data == nil {
		if err != nil {
			return err
		}
		return fmt.Errorf("read process %d before releasing its handle: no process data returned", pid)
	}
	if owner := strings.TrimSpace(process.Data.Username); owner == "" {
		return fmt.Errorf("%w: the process's owner could not be read", domain.ErrNotOwned)
	} else if self, userErr := s.current(); userErr != nil {
		return fmt.Errorf("%w: this user could not be read: %v", domain.ErrNotOwned, userErr)
	} else if !sameUser(owner, self) {
		return fmt.Errorf("%w: it belongs to %s, and SysKit may release only %s's handles",
			domain.ErrNotOwned, owner, self)
	}
	value, err := strconv.ParseUint(strings.TrimSpace(handle), 10, 64)
	if err != nil || value == 0 {
		return fmt.Errorf("handle %q is not a handle number", handle)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return closer.CloseFileHandle(ctx, pid, value, path)
}

func (s *FileService) collect(ctx context.Context, fetch func() ([]domain.FileOwner, error)) (domain.Result[[]domain.FileOwner], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.FileOwner]{}, err
	}

	owners, err := fetch()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[[]domain.FileOwner]{}, ctxErr
	}
	if isContextError(err) {
		return domain.Result[[]domain.FileOwner]{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return domain.Result[[]domain.FileOwner]{}, err
	}
	providerErr := err

	data := make([]domain.FileOwner, len(owners))
	copy(data, owners)
	if err := sortFileOwners(ctx, data); err != nil {
		return domain.Result[[]domain.FileOwner]{}, err
	}

	pids := make([]int32, len(data))
	for i := range data {
		pids[i] = data[i].PID
	}
	names, nameWarnings, namesComplete, err := resolveProcessNames(ctx, s.processes, pids)
	if err != nil {
		return domain.Result[[]domain.FileOwner]{}, err
	}
	for i := range data {
		data[i].Process = names[data[i].PID]
	}
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.FileOwner]{}, err
	}

	complete, warnings := resourceStatus(providerErr)
	if !namesComplete {
		complete = false
	}
	warnings = append(warnings, nameWarnings...)

	return domain.Result[[]domain.FileOwner]{
		Data:        data,
		CollectedAt: s.now().UTC(),
		Source:      s.source,
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}
