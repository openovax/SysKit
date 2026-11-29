package service

import (
	"context"
	"errors"
	"sort"
	"time"

	"syskit/internal/domain"
	"syskit/internal/ports"
)

type ProcessService struct {
	provider ports.ProcessProvider
	sampler  *ProcessSampler
	source   string
	now      func() time.Time
}

func NewProcessService(provider ports.ProcessProvider) *ProcessService {
	return &ProcessService{
		provider: provider,
		sampler:  NewProcessSampler(),
		source:   "gopsutil/process",
		now:      time.Now,
	}
}

func (s *ProcessService) ListProcesses(ctx context.Context) (domain.Result[[]domain.Process], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.Process]{}, err
	}

	processes, err := s.provider.ListProcesses(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[[]domain.Process]{}, ctxErr
	}
	if isContextError(err) {
		return domain.Result[[]domain.Process]{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return domain.Result[[]domain.Process]{}, err
	}

	collectedAt := s.now()
	var sortErr error
	sort.Slice(processes, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		sortErr = ctx.Err()
		if sortErr != nil {
			return false
		}
		return processes[i].PID < processes[j].PID
	})
	if sortErr != nil {
		return domain.Result[[]domain.Process]{}, sortErr
	}
	for i := range processes {
		if err := ctx.Err(); err != nil {
			return domain.Result[[]domain.Process]{}, err
		}
		processes[i].CPUPercent = s.sampler.Calculate(processes[i], collectedAt)
		processes[i].DiskReadRate, processes[i].DiskWriteRate = s.sampler.Rates(processes[i], collectedAt)
	}
	s.sampler.Prune(processes)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[[]domain.Process]{}, ctxErr
	}

	complete, warnings := processResultStatus(err)
	return domain.Result[[]domain.Process]{
		Data:        processes,
		CollectedAt: collectedAt.UTC(),
		Source:      s.source,
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}

func (s *ProcessService) GetProcess(ctx context.Context, pid int32) (domain.Result[*domain.Process], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[*domain.Process]{}, err
	}

	process, err := s.provider.GetProcess(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[*domain.Process]{}, ctxErr
	}
	if isContextError(err) {
		return domain.Result[*domain.Process]{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return domain.Result[*domain.Process]{}, err
	}
	if process == nil && err == nil {
		return domain.Result[*domain.Process]{}, domain.ErrProcessNotFound
	}

	if err := ctx.Err(); err != nil {
		return domain.Result[*domain.Process]{}, err
	}
	collectedAt := s.now()
	if process != nil {
		process.CPUPercent = s.sampler.Calculate(*process, collectedAt)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[*domain.Process]{}, ctxErr
	}

	complete, warnings := processResultStatus(err)
	return domain.Result[*domain.Process]{
		Data:        process,
		CollectedAt: collectedAt.UTC(),
		Source:      s.source,
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}

func processResultStatus(err error) (bool, []string) {
	if errors.Is(err, domain.ErrPartialResult) {
		return false, []string{err.Error()}
	}
	return true, nil
}
