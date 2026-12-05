//go:build !windows

// The ProcFS provider reads Linux's /proc tree; Windows has no equivalent
// layout, and its path and permission semantics do not match this code.

package common

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

const procStartTimeTailIndex = 19

type ProcFSProvider struct {
	root     string
	readDir  func(string) ([]os.DirEntry, error)
	readFile func(string) ([]byte, error)
	readLink func(string) (string, error)
	stat     func(string) (os.FileInfo, error)
}

var _ ports.FileProvider = (*ProcFSProvider)(nil)
var _ ports.HandleProvider = (*ProcFSProvider)(nil)

func NewProcFSProvider() *ProcFSProvider {
	return newProcFSProvider("/proc")
}

func newProcFSProvider(root string) *ProcFSProvider {
	return &ProcFSProvider{
		root:     root,
		readDir:  os.ReadDir,
		readFile: os.ReadFile,
		readLink: os.Readlink,
		stat:     os.Stat,
	}
}

func (p *ProcFSProvider) FindFileOwners(ctx context.Context, path string) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query, err := PrepareFileQuery(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("prepare file query %q: %w", path, err)
	}
	if err := p.ensureProcRoot(ctx); err != nil {
		return nil, err
	}
	owners, err := p.scanAll(ctx, &query)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return owners, err
}

func (p *ProcFSProvider) FindProcessFiles(ctx context.Context, pid int32) ([]domain.FileOwner, error) {
	if err := p.ensureProcRoot(ctx); err != nil {
		return nil, err
	}
	files, _, err := p.scanProcess(ctx, pid, nil, true, false)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return files, err
}

func (p *ProcFSProvider) ListProcessHandles(ctx context.Context, pid int32) ([]domain.Handle, error) {
	if err := p.ensureProcRoot(ctx); err != nil {
		return nil, err
	}
	_, handles, err := p.scanProcess(ctx, pid, nil, false, true)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return handles, err
}

func (p *ProcFSProvider) ensureProcRoot(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := p.stat(p.root)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: proc root %q: %w", domain.ErrUnsupported, p.root, err)
		}
		return fmt.Errorf("stat proc root %q: %w", p.root, ClassifyPermission(err))
	}
	if info == nil || !info.IsDir() {
		return fmt.Errorf("%w: proc root %q is not a directory", domain.ErrUnsupported, p.root)
	}
	return nil
}

func (p *ProcFSProvider) listPIDs(ctx context.Context) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := p.readDir(p.root)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: read proc root %q: %w", domain.ErrUnsupported, p.root, err)
		}
		return nil, fmt.Errorf("read proc root %q: %w", p.root, ClassifyPermission(err))
	}

	pids := make([]int32, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.ParseInt(entry.Name(), 10, 32)
		if err != nil || pid <= 0 {
			continue
		}
		pids = append(pids, int32(pid))
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	return pids, nil
}

func (p *ProcFSProvider) processStart(pid int32) (uint64, error) {
	statPath := filepath.Join(p.root, strconv.Itoa(int(pid)), "stat")
	data, err := p.readFile(statPath)
	if err != nil {
		return 0, fmt.Errorf("read process %d stat: %w", pid, err)
	}
	closingParen := strings.LastIndexByte(string(data), ')')
	if closingParen < 0 {
		return 0, fmt.Errorf("parse process %d stat: missing closing parenthesis", pid)
	}
	fields := strings.Fields(string(data[closingParen+1:]))
	if len(fields) <= procStartTimeTailIndex {
		return 0, fmt.Errorf("parse process %d stat: missing starttime", pid)
	}
	start, err := strconv.ParseUint(fields[procStartTimeTailIndex], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse process %d starttime: %w", pid, err)
	}
	return start, nil
}

func (p *ProcFSProvider) scanAll(ctx context.Context, query *FileQuery) ([]domain.FileOwner, error) {
	pids, err := p.listPIDs(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}

	owners := make([]domain.FileOwner, 0)
	completedPIDs := 0
	var scanErrors []error
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		files, _, scanErr := p.scanProcess(ctx, pid, query, true, false)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		owners = append(owners, files...)
		if scanErr != nil {
			if errors.Is(scanErr, ErrProcessEndedDuringScan) {
				continue
			}
			scanErrors = append(scanErrors, fmt.Errorf("scan process %d: %w", pid, scanErr))
		} else {
			completedPIDs++
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(scanErrors) > 0 {
		// Per-process failures are normal on a machine where another user
		// owns processes: count them per cause rather than printing one
		// line each.
		partial := !(completedPIDs == 0 && len(owners) == 0)
		return owners, SummarizeScanErrors("file scan", scanErrors, partial)
	}
	return owners, nil
}

func (p *ProcFSProvider) scanProcess(ctx context.Context, pid int32, query *FileQuery, wantFiles, wantHandles bool) ([]domain.FileOwner, []domain.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	start, err := p.processStart(pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		// Gone before its first file was read: the PID was listed a moment
		// ago, so a whole-machine scan skips it rather than reporting it.
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: PID %d: %w", ErrProcessEndedDuringScan, pid, err)
		}
		return nil, nil, p.mapProcessError(pid, "read start identity", err)
	}

	processDir := filepath.Join(p.root, strconv.Itoa(int(pid)))
	fdDir := filepath.Join(processDir, "fd")
	entries, err := p.readDir(fdDir)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		return nil, nil, p.mapProcessError(pid, "read FD directory", err)
	}
	entries, err = numericFDEntries(ctx, entries)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		return nil, nil, err
	}

	files := make([]domain.FileOwner, 0)
	handles := make([]domain.Handle, 0)
	var scanErrors []error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		fd := entry.Name()
		fdPath := filepath.Join(fdDir, fd)
		target, err := p.readLink(fdPath)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("readlink FD %s: %w", fd, ClassifyPermission(err)))
			continue
		}

		linkType := FDLinkType(target)
		if wantHandles {
			handles = append(handles, domain.Handle{
				PID:      pid,
				Type:     linkType,
				Name:     target,
				HandleID: fd,
			})
		}
		if !wantFiles || linkType != "file" || target == "" {
			continue
		}
		if query != nil {
			if query.Info != nil {
				info, statErr := p.stat(fdPath)
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, nil, ctxErr
				}
				if statErr != nil {
					scanErrors = append(scanErrors, fmt.Errorf("stat FD %s identity: %w", fd, ClassifyPermission(statErr)))
					continue
				}
				if !os.SameFile(query.Info, info) {
					continue
				}
			} else {
				matched, err := query.Matches(target, fdPath)
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, nil, ctxErr
				}
				if err != nil {
					scanErrors = append(scanErrors, fmt.Errorf("match FD %s target %q: %w", fd, target, err))
					continue
				}
				if !matched {
					continue
				}
			}
		}

		access, accessErr := p.readAccess(filepath.Join(processDir, "fdinfo", fd))
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if accessErr != nil {
			scanErrors = append(scanErrors, fmt.Errorf("read fdinfo FD %s: %w", fd, ClassifyPermission(accessErr)))
		}
		files = append(files, domain.FileOwner{
			PID:    pid,
			Path:   target,
			FD:     fd,
			Access: access,
		})
	}

	retainedRows := (wantFiles && len(files) > 0) || (wantHandles && len(handles) > 0)
	end, err := p.processStart(pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		mappedErr := p.mapProcessError(pid, "read end identity", err)
		if errors.Is(err, os.ErrNotExist) {
			if retainedRows {
				return files, handles, errors.Join(domain.ErrPartialResult, mappedErr, errors.Join(scanErrors...))
			}
			return nil, nil, errors.Join(mappedErr, errors.Join(scanErrors...))
		}
		return nil, nil, mappedErr
	}
	if end != start {
		return nil, nil, fmt.Errorf("%w: PID %d start identity changed from %d to %d", domain.ErrProcessNotFound, pid, start, end)
	}
	if len(scanErrors) > 0 {
		// The caller summarizes, once.
		joinedErrors := errors.Join(scanErrors...)
		if retainedRows {
			return files, handles, errors.Join(domain.ErrPartialResult, joinedErrors)
		}
		return files, handles, joinedErrors
	}
	return files, handles, nil
}

func (p *ProcFSProvider) readAccess(path string) (string, error) {
	data, err := p.readFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != "flags" {
			continue
		}
		flags, err := strconv.ParseUint(strings.TrimSpace(value), 8, 32)
		if err != nil {
			return "", nil
		}
		return POSIXAccess(uint32(flags)), nil
	}
	return "", nil
}

func (p *ProcFSProvider) mapProcessError(pid int32, operation string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: PID %d: %w", domain.ErrProcessNotFound, pid, err)
	}
	return fmt.Errorf("%s for PID %d: %w", operation, pid, ClassifyPermission(err))
}

func numericFDEntries(ctx context.Context, entries []os.DirEntry) ([]os.DirEntry, error) {
	type numberedEntry struct {
		entry  os.DirEntry
		number uint64
	}
	numbered := make([]numberedEntry, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		number, ok := parseFD(entry.Name())
		if !ok {
			continue
		}
		numbered = append(numbered, numberedEntry{entry: entry, number: number})
	}
	sort.Slice(numbered, func(i, j int) bool {
		if numbered[i].number == numbered[j].number {
			return numbered[i].entry.Name() < numbered[j].entry.Name()
		}
		return numbered[i].number < numbered[j].number
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make([]os.DirEntry, len(numbered))
	for i, item := range numbered {
		result[i] = item.entry
	}
	return result, nil
}

func parseFD(name string) (uint64, bool) {
	if name == "" {
		return 0, false
	}
	for _, char := range name {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(name, 10, 64)
	return number, err == nil
}
