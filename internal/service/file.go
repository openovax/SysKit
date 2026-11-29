package service

import (
	"context"
	"errors"
	"fmt"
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
	}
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
	for i := range data {
		data[i].LockState = domain.FileLockStateUnknown
	}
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
