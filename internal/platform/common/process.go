package common

import (
	"context"
	"errors"
	"fmt"
	"os/user"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	gprocess "github.com/shirou/gopsutil/v4/process"

	"syskit/internal/domain"
	"syskit/internal/ports"
)

const maxProcessWorkers = 8

type processHandle interface {
	NameWithContext(context.Context) (string, error)
	ExeWithContext(context.Context) (string, error)
	CmdlineWithContext(context.Context) (string, error)
	PpidWithContext(context.Context) (int32, error)
	UsernameWithContext(context.Context) (string, error)
	CPUPercentWithContext(context.Context) (float64, error)
	MemoryInfoWithContext(context.Context) (*gprocess.MemoryInfoStat, error)
	NumThreadsWithContext(context.Context) (int32, error)
	CreateTimeWithContext(context.Context) (int64, error)
	StatusWithContext(context.Context) ([]string, error)
	TimesWithContext(context.Context) (*cpu.TimesStat, error)
	IOCountersWithContext(context.Context) (*gprocess.IOCountersStat, error)
	KillWithContext(context.Context) error
}

type processSource interface {
	PidsWithContext(context.Context) ([]int32, error)
	NewProcessWithContext(context.Context, int32) (processHandle, error)
	TotalMemoryWithContext(context.Context) (uint64, error)
}

type ProcessProvider struct {
	source  processSource
	workers int
}

var _ ports.ProcessProvider = (*ProcessProvider)(nil)
var _ processSource = gopsutilProcessSource{}

func NewProcessProvider() *ProcessProvider {
	return &ProcessProvider{
		source:  gopsutilProcessSource{},
		workers: min(runtime.GOMAXPROCS(0), maxProcessWorkers),
	}
}

type gopsutilProcessSource struct{}

func (gopsutilProcessSource) PidsWithContext(ctx context.Context) ([]int32, error) {
	return gprocess.PidsWithContext(ctx)
}

func (gopsutilProcessSource) NewProcessWithContext(ctx context.Context, pid int32) (processHandle, error) {
	handle, err := gprocess.NewProcessWithContext(ctx, pid)
	if err != nil {
		return nil, err
	}
	return handle, nil
}

func (gopsutilProcessSource) TotalMemoryWithContext(ctx context.Context) (uint64, error) {
	stat, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return 0, err
	}
	if stat == nil {
		return 0, errors.New("virtual memory information unavailable")
	}
	return stat.Total, nil
}

func (p *ProcessProvider) ListProcesses(ctx context.Context) ([]domain.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pids, err := readWithContext(ctx, p.source.PidsWithContext)
	if err != nil {
		return nil, fmt.Errorf("list process IDs: %w", err)
	}
	// PID 0 is the kernel's idle task on several platforms: it has no
	// process to read, and asking for one fails with a message that would
	// otherwise mark every scan partial.
	pids = discardInvalidPIDs(pids)
	totalMemory, memoryErr := readWithContext(ctx, p.source.TotalMemoryWithContext)

	type processResult struct {
		process *domain.Process
		err     error
	}
	jobs := make(chan int32, len(pids))
	results := make(chan processResult, len(pids))
	workerCount := p.workers
	if workerCount < 1 {
		workerCount = 1
	}
	if workerCount > maxProcessWorkers {
		workerCount = maxProcessWorkers
	}
	if workerCount > len(pids) {
		workerCount = len(pids)
	}

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer workers.Done()
			for pid := range jobs {
				if ctx.Err() != nil {
					return
				}
				process, vanished, readErr := p.readProcess(ctx, pid, totalMemory)
				if ctx.Err() != nil {
					return
				}
				if vanished {
					continue
				}
				results <- processResult{process: process, err: readErr}
			}
		}()
	}

sendPIDs:
	for _, pid := range pids {
		select {
		case jobs <- pid:
		case <-ctx.Done():
			break sendPIDs
		}
	}
	close(jobs)
	workers.Wait()
	close(results)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	processes := make([]domain.Process, 0, len(pids))
	var readErrors []error
	if memoryErr != nil {
		readErrors = append(readErrors, fmt.Errorf("read total memory: %w", memoryErr))
	}
	for result := range results {
		if result.process != nil {
			processes = append(processes, *result.process)
		}
		if result.err != nil {
			readErrors = append(readErrors, result.err)
		}
	}
	sort.Slice(processes, func(i, j int) bool {
		return processes[i].PID < processes[j].PID
	})
	if err := SummarizeReadErrors("process scan", readErrors); err != nil {
		return processes, err
	}
	return processes, nil
}

func (p *ProcessProvider) GetProcess(ctx context.Context, pid int32) (*domain.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	totalMemory, memoryErr := readWithContext(ctx, p.source.TotalMemoryWithContext)
	process, vanished, readErr := p.readProcess(ctx, pid, totalMemory)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if vanished {
		return nil, fmt.Errorf("%w: PID %d", domain.ErrProcessNotFound, pid)
	}
	if process == nil {
		if readErr == nil {
			readErr = fmt.Errorf("read process %d: no process data returned", pid)
		}
		return nil, errors.Join(readErr, memoryErr)
	}

	var readErrors []error
	if memoryErr != nil {
		readErrors = append(readErrors, fmt.Errorf("read total memory: %w", memoryErr))
	}
	if readErr != nil {
		readErrors = append(readErrors, readErr)
	}
	if len(readErrors) > 0 {
		return process, errors.Join(domain.ErrPartialResult, errors.Join(readErrors...))
	}
	return process, nil
}

func (p *ProcessProvider) KillProcess(ctx context.Context, pid int32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	handle, err := readWithContext(ctx, func(ctx context.Context) (processHandle, error) {
		return p.source.NewProcessWithContext(ctx, pid)
	})
	if err != nil {
		return mapProcessTerminationError(pid, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	killErr := handle.KillWithContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if killErr != nil {
		return mapProcessTerminationError(pid, killErr)
	}
	return nil
}

// TerminateProcess asks a process to exit.
//
// The polite request is the platform's own signal, so a process gets to
// save its work; the forced one does not let it. Both are best effort: a
// process that has already exited is reported as gone rather than as a
// failure, because from the caller's view it is.
func (p *ProcessProvider) TerminateProcess(ctx context.Context, pid int32, kind domain.TerminationKind) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := signalProcess(pid, kind); err != nil {
		return mapSignalError(pid, err)
	}
	return nil
}

// discardInvalidPIDs drops the IDs that name no process.
func discardInvalidPIDs(pids []int32) []int32 {
	valid := pids[:0]
	for _, pid := range pids {
		if pid > 0 {
			valid = append(valid, pid)
		}
	}
	return valid
}

func mapProcessTerminationError(pid int32, err error) error {
	if errors.Is(err, gprocess.ErrorProcessNotRunning) {
		return fmt.Errorf("%w: PID %d", domain.ErrProcessNotFound, pid)
	}
	return fmt.Errorf("terminate process %d: %w", pid, err)
}

func (p *ProcessProvider) readProcess(ctx context.Context, pid int32, totalMemory uint64) (*domain.Process, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	handle, err := readWithContext(ctx, func(ctx context.Context) (processHandle, error) {
		return p.source.NewProcessWithContext(ctx, pid)
	})
	if err != nil {
		if errors.Is(err, gprocess.ErrorProcessNotRunning) {
			return nil, true, nil
		}
		return nil, false, fmt.Errorf("open process %d: %w", pid, err)
	}
	if handle == nil {
		return nil, false, fmt.Errorf("open process %d: no process handle returned", pid)
	}

	process := &domain.Process{PID: pid}

	// Two kinds of failure, which are not the same thing to a reader.
	//
	// A whole process that could not be read is missing from the list, so
	// the scan is partial: the table is short a row. A single optional field
	// of a process that was read is not: on macOS the system refuses the
	// command line and the executable of its own protected processes while
	// their PID, memory, CPU and name are perfectly readable. Counting those
	// as partial made every page of this app report "partial" on every scan,
	// which is the report that the pages never show complete data.
	var catastrophic []error
	// metricsUnknown is set when one of the counters this row displays
	// could not be read, so that a renderer shows "unknown" rather than a
	// positional zero that looks like a measurement.
	metricsUnknown := false
	recordError := func(field string, err error, required bool) bool {
		if err == nil {
			return false
		}
		if errors.Is(err, gprocess.ErrorProcessNotRunning) {
			return true
		}
		if required {
			catastrophic = append(catastrophic, fmt.Errorf("read process %d %s: %w", pid, field, err))
		}
		return false
	}

	name, err := readWithContext(ctx, handle.NameWithContext)
	if recordError("name", err, false) {
		return nil, true, nil
	}
	process.Name = name
	if process.Name == "" {
		process.Name = fmt.Sprintf("pid-%d", pid)
	}

	process.Executable, err = readWithContext(ctx, handle.ExeWithContext)
	if recordError("executable", err, false) {
		return nil, true, nil
	}
	process.Cmdline, err = readWithContext(ctx, handle.CmdlineWithContext)
	if recordError("command line", err, false) {
		return nil, true, nil
	}
	process.PPID, err = readWithContext(ctx, handle.PpidWithContext)
	if recordError("parent PID", err, false) {
		return nil, true, nil
	}
	process.Username, err = readWithContext(ctx, handle.UsernameWithContext)
	if recordError("username", err, false) {
		return nil, true, nil
	}
	process.CPUPercent, err = readWithContext(ctx, handle.CPUPercentWithContext)
	if err != nil {
		metricsUnknown = true
	}
	if recordError("CPU percent", err, false) {
		return nil, true, nil
	}

	memoryInfo, err := readWithContext(ctx, handle.MemoryInfoWithContext)
	if err != nil {
		metricsUnknown = true
	}
	if recordError("memory info", err, false) {
		return nil, true, nil
	}
	if memoryInfo == nil {
		metricsUnknown = true
	} else {
		process.MemoryRSS = memoryInfo.RSS
		if totalMemory > 0 {
			process.MemoryPercent = float32(100 * float64(memoryInfo.RSS) / float64(totalMemory))
		}
	}

	process.Threads, err = readWithContext(ctx, handle.NumThreadsWithContext)
	if err != nil {
		metricsUnknown = true
	}
	if recordError("thread count", err, false) {
		return nil, true, nil
	}
	createTimeMillis, err := readWithContext(ctx, handle.CreateTimeWithContext)
	if recordError("create time", err, true) {
		return nil, true, nil
	}
	if err == nil {
		process.StartTime = time.UnixMilli(createTimeMillis)
	}

	// The state comes from a table read once per scan where the platform
	// offers one: asking per process started a `ps` for each on macOS, which
	// cost 3.8 ms of a 1.7 ms scan per process.
	if statuses, ok := processStatuses(ctx, pid, handle); ok {
		process.Status = strings.Join(statuses, ",")
	} else {
		statuses, err := readWithContext(ctx, handle.StatusWithContext)
		if recordError("status", err, false) {
			return nil, true, nil
		}
		process.Status = strings.Join(statuses, ",")
	}

	times, err := readWithContext(ctx, handle.TimesWithContext)
	if err != nil {
		metricsUnknown = true
	}
	if recordError("CPU times", err, false) {
		return nil, true, nil
	}
	if times == nil {
		metricsUnknown = true
	} else {
		process.CPUTimeSeconds = times.User + times.System
	}

	// Disk counters are cumulative; a process that cannot report them is
	// not a failure, since several platforms and several processes simply
	// have none. Leaving them zero means "not reported", which the rate
	// stays at rather than inventing a number.
	if counters, ioErr := readWithContext(ctx, handle.IOCountersWithContext); ioErr == nil && counters != nil {
		process.DiskReadBytes = counters.ReadBytes
		process.DiskWriteBytes = counters.WriteBytes
	}

	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	// A protected process is the platform reporting zeros without an error:
	// on macOS RSS, threads and CPU time all read 0 for another user's
	// process that is plainly running. All three at zero for a row that is
	// not ours is that case, not a measurement of zero.
	if !metricsUnknown && process.MemoryRSS == 0 && process.Threads == 0 &&
		process.CPUTimeSeconds == 0 && process.Username != "" &&
		process.Username != operatorUsername() {
		metricsUnknown = true
	}
	process.MetricsUnknown = metricsUnknown
	if len(catastrophic) > 0 {
		return process, false, errors.Join(domain.ErrPartialResult, errors.Join(catastrophic...))
	}
	return process, false, nil
}

// operatorUsername is the account running SysKit. It is read once because
// every process in a scan compares against it.
var (
	operatorOnce sync.Once
	operatorName string
)

func operatorUsername() string {
	operatorOnce.Do(func() {
		if account, err := user.Current(); err == nil {
			operatorName = account.Username
		}
	})
	return operatorName
}

func readWithContext[T any](ctx context.Context, read func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := read(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return zero, ctxErr
	}
	return value, err
}
