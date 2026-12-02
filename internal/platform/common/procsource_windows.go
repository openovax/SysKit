//go:build windows

package common

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"sync"
	"time"
	"unsafe"

	"github.com/shirou/gopsutil/v4/mem"
	gprocess "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
)

// newProcessSource is the source this platform reads processes with.
func newProcessSource() processSource {
	return windowsProcessSource{gopsutilProcessSource{}}
}

// windowsProcessSource reads the whole process list from one toolhelp
// snapshot: a process's name, parent and thread count come from that one
// table, where gopsutil answers each from a snapshot of its own. Its parent
// read costs a full enumeration per process, and its name read goes through
// the executable, which the system refuses for a protected process: a row
// from those reads alone names such a process "pid-N". The counters still
// come from gopsutil, one process at a time.
type windowsProcessSource struct {
	gopsutilProcessSource
}

var (
	_ processSource     = windowsProcessSource{}
	_ bulkProcessSource = windowsProcessSource{}
)

// snapshotEntry is what the toolhelp table says about one process.
type snapshotEntry struct {
	name    string
	ppid    int32
	threads int32
}

// snapshotProcesses reads the toolhelp process table once.
func snapshotProcesses() (map[int32]snapshotEntry, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
			return map[int32]snapshotEntry{}, nil
		}
		return nil, err
	}
	entries := make(map[int32]snapshotEntry, 512)
	for {
		entries[int32(entry.ProcessID)] = snapshotEntry{
			name:    windows.UTF16ToString(entry.ExeFile[:]),
			ppid:    int32(entry.ParentProcessID),
			threads: int32(entry.Threads),
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				break
			}
			// A list that stopped early is not a complete list: saying so
			// beats showing a truncated process table as the machine's.
			return nil, err
		}
	}
	return entries, nil
}

// ListProcesses reads the machine's processes for a page that shows the
// fields of detail.
func (s windowsProcessSource) ListProcesses(ctx context.Context, detail processDetail) ([]domain.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := snapshotProcesses()
	if err != nil {
		return nil, fmt.Errorf("snapshot processes: %w", err)
	}

	var readErrors []error
	var totalMemory uint64
	if stat, memErr := readWithContext(ctx, mem.VirtualMemoryWithContext); memErr != nil {
		readErrors = append(readErrors, fmt.Errorf("read total memory: %w", memErr))
	} else if stat != nil {
		totalMemory = stat.Total
	}

	pids := make([]int32, 0, len(entries))
	for pid := range entries {
		if pid > 0 {
			pids = append(pids, pid)
		}
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })

	// One thread-table query answers every process's state. A failure there
	// costs the state column its accuracy, not the scan: the rows still land,
	// each readable process shown as running.
	states, _ := queryProcessStates()

	type processResult struct {
		process *domain.Process
		err     error
	}
	jobs := make(chan int32, len(pids))
	results := make(chan processResult, len(pids))
	workerCount := min(runtime.GOMAXPROCS(0), maxProcessWorkers)
	if workerCount > len(pids) {
		workerCount = len(pids)
	}
	if workerCount < 1 {
		workerCount = 1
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
				process, readErr := s.readProcess(ctx, pid, entries[pid], states[pid], totalMemory, detail)
				if ctx.Err() != nil {
					return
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
	for result := range results {
		if result.process != nil {
			processes = append(processes, *result.process)
		}
		if result.err != nil {
			readErrors = append(readErrors, result.err)
		}
	}
	sort.Slice(processes, func(i, j int) bool { return processes[i].PID < processes[j].PID })
	// A scan that read nothing because every process was refused is a
	// failure, not a partial answer.
	partial := len(processes) > 0
	if err := SummarizeScanErrors("process scan", readErrors, partial); err != nil {
		return processes, err
	}
	return processes, nil
}

// readProcess reads the fields of one process, taking the name, parent and
// thread count from the snapshot that was read once for the whole scan, and
// the state from the thread table read once for the same scan.
func (s windowsProcessSource) readProcess(ctx context.Context, pid int32, entry snapshotEntry, state processRuntimeState, totalMemory uint64, detail processDetail) (*domain.Process, error) {
	handle, err := readWithContext(ctx, func(ctx context.Context) (processHandle, error) {
		return s.NewProcessWithContext(ctx, pid)
	})
	if err != nil {
		if errors.Is(err, gprocess.ErrorProcessNotRunning) {
			return nil, nil
		}
		return nil, fmt.Errorf("open process %d: %w", pid, err)
	}
	if handle == nil {
		return nil, fmt.Errorf("open process %d: no process handle returned", pid)
	}

	process := &domain.Process{PID: pid, Name: entry.name, PPID: entry.ppid}
	if process.Name == "" {
		if pid == 4 {
			process.Name = "System"
		} else {
			process.Name = fmt.Sprintf("pid-%d", pid)
		}
	}
	if detail == detailFull {
		process.Threads = entry.threads
	}

	// A protected process refuses every counter read with an access error.
	// That is not a failed scan: its name, parent and thread count are in the
	// snapshot, and the counters are genuinely unavailable, which the row
	// says by showing them as unknown rather than as zeros.
	metricsUnknown := false

	times, timesErr := readWithContext(ctx, handle.TimesWithContext)
	if timesErr != nil || times == nil {
		metricsUnknown = true
	} else {
		process.CPUTimeSeconds = times.User + times.System
	}
	// The counters carry no percentage of their own, and gopsutil's is a
	// lifetime average that costs two more reads; the start time it would
	// divide by is read here anyway, so the average is computed from it.
	if created, err := readWithContext(ctx, handle.CreateTimeWithContext); err == nil {
		process.StartTime = time.UnixMilli(created)
		if uptime := time.Since(process.StartTime).Seconds(); uptime > 0 {
			process.CPUPercent = 100 * process.CPUTimeSeconds / uptime
		}
	}
	if info, err := readWithContext(ctx, handle.MemoryInfoWithContext); err != nil || info == nil {
		metricsUnknown = true
	} else {
		process.MemoryRSS = info.RSS
		if totalMemory > 0 {
			process.MemoryPercent = float32(100 * float64(info.RSS) / float64(totalMemory))
		}
	}
	if counters, err := readWithContext(ctx, handle.IOCountersWithContext); err == nil && counters != nil {
		process.DiskReadBytes = firstNonZero(counters.DiskReadBytes, counters.ReadBytes)
		process.DiskWriteBytes = firstNonZero(counters.DiskWriteBytes, counters.WriteBytes)
	}
	// The executable names the bundle the overview groups by and the path the
	// ports page shows, so every detail reads it, not only the full one.
	if exe, err := readWithContext(ctx, handle.ExeWithContext); err == nil {
		process.Executable = exe
	}

	if detail >= detailTable {
		// The thread table names a process suspended when every thread waits
		// for the suspended reason; otherwise a process this account can read
		// its CPU times from is running. A protected process refuses that
		// read and its state stays empty.
		switch {
		case state.suspended:
			process.Status = "suspended"
		case times != nil && timesErr == nil:
			process.Status = "running"
		}
		if name, err := readWithContext(ctx, handle.UsernameWithContext); err == nil {
			process.Username = name
		}
	}
	if detail == detailFull {
		if cmdline, err := readWithContext(ctx, handle.CmdlineWithContext); err == nil {
			process.Cmdline = cmdline
		}
	}

	if detail >= detailTable && !metricsUnknown && process.MemoryRSS == 0 && process.CPUTimeSeconds == 0 &&
		process.Username != "" && process.Username != operatorUsername() &&
		(detail != detailFull || process.Threads == 0) {
		metricsUnknown = true
	}
	process.MetricsUnknown = metricsUnknown

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return process, nil
}
