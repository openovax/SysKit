package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type HandleService struct {
	handles   ports.HandleProvider
	processes *ProcessService
	source    string
	now       func() time.Time
}

func NewHandleService(system ports.System) *HandleService {
	return NewHandleServiceWithProcessService(system, NewProcessService(system))
}

func NewHandleServiceWithProcessService(system ports.System, processes *ProcessService) *HandleService {
	return &HandleService{
		handles:   system,
		processes: processes,
		source:    resourceSource(),
		now:       time.Now,
	}
}

func (s *HandleService) ListProcessHandles(ctx context.Context, pid int32) (domain.Result[[]domain.Handle], error) {
	if pid <= 0 {
		return domain.Result[[]domain.Handle]{}, fmt.Errorf("process ID must be positive, got %d", pid)
	}
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.Handle]{}, err
	}

	handles, err := s.handles.ListProcessHandles(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[[]domain.Handle]{}, ctxErr
	}
	if isContextError(err) {
		return domain.Result[[]domain.Handle]{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return domain.Result[[]domain.Handle]{}, err
	}
	providerErr := err

	data := make([]domain.Handle, len(handles))
	copy(data, handles)
	if err := sortHandles(ctx, data); err != nil {
		return domain.Result[[]domain.Handle]{}, err
	}

	pids := make([]int32, len(data))
	for i := range data {
		pids[i] = data[i].PID
	}
	names, nameWarnings, namesComplete, err := resolveProcessNames(ctx, s.processes, pids)
	if err != nil {
		return domain.Result[[]domain.Handle]{}, err
	}
	for i := range data {
		data[i].Process = names[data[i].PID]
	}
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.Handle]{}, err
	}

	complete, warnings := resourceStatus(providerErr)
	if !namesComplete {
		complete = false
	}
	warnings = append(warnings, nameWarnings...)

	return domain.Result[[]domain.Handle]{
		Data:        data,
		CollectedAt: s.now().UTC(),
		Source:      s.source,
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}
