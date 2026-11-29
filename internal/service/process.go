package service

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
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
	return s.listProcesses(ctx, s.provider.ListProcesses)
}

// ListProcessSummaries lists the processes with the fields a ranking page
// reads: identity, name, executable and the counters it ranks by. The
// command line, parent, user and thread count are each a call of their own
// per process, which a page that shows no such column does not ask for.
func (s *ProcessService) ListProcessSummaries(ctx context.Context) (domain.Result[[]domain.Process], error) {
	read := s.provider.ListProcesses
	if summary, ok := s.provider.(ports.ProcessSummaryProvider); ok {
		read = summary.ListProcessSummaries
	}
	return s.listProcesses(ctx, read)
}

// ListProcessTable lists the processes with the fields the process table
// shows: the columns of names, parents, owners and counters, without the
// command line and the thread count that only the details card and the
// termination confirmation read. Those are read for one process, on demand.
//
// A provider without the read answers with the whole list, so a platform
// that cannot skip the two fields still shows the page.
func (s *ProcessService) ListProcessTable(ctx context.Context) (domain.Result[[]domain.Process], error) {
	read := s.provider.ListProcesses
	if table, ok := s.provider.(ports.ProcessTableProvider); ok {
		read = table.ListProcessTable
	}
	return s.listProcesses(ctx, read)
}

func (s *ProcessService) listProcesses(ctx context.Context, read func(context.Context) ([]domain.Process, error)) (domain.Result[[]domain.Process], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.Process]{}, err
	}

	processes, err := read(ctx)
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
		processes[i].CPUPercent, processes[i].DiskReadRate, processes[i].DiskWriteRate =
			s.sampler.Sample(processes[i], collectedAt)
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
		process.CPUPercent, process.DiskReadRate, process.DiskWriteRate =
			s.sampler.Sample(*process, collectedAt)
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
