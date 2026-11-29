//go:build darwin

package common

import (
	"context"
	"errors"
	"fmt"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	gprocess "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/unix"

	"github.com/openovax/syskit/internal/domain"
)

// Reading a whole machine's processes on macOS.
//
// The fields every process shares - its name, parent, user and start time -
// are one entry of one `kern.proc.all` syscall, and asking for them one
// process at a time through gopsutil re-read that same kernel record four
// times per process: measured on a 550-process machine as about 260 ms of
// CPU per scan, over half the scan. The bulk read takes about 3 ms.
//
// What differs per process stays per process: the executable's path, the
// command line, the task's memory, threads and CPU time, and the disk
// counters. A summary scan reads only what a dashboard ranks by, and skips
// the command line and the thread count.

// darwinScanWorkers bounds the concurrent per-process calls: the kernel
// serializes enough of them that more workers raise the scan's CPU without
// lowering its time.
const darwinScanWorkers = 4

// darwinCommCut is the length at which p_comm has to be assumed cut: the
// field holds 16 bytes, and the kernel terminates it always, so a name of
// this length or more is read back short of its real length.
const darwinCommCut = 15

// newProcessSource is the source this platform reads processes with.
func newProcessSource() processSource {
	return darwinProcessSource{}
}

type darwinProcessSource struct {
	gopsutilProcessSource
}

var _ bulkProcessSource = darwinProcessSource{}

// darwinProcessEntry is what the bulk read knows of one process before the
// per-process calls run.
type darwinProcessEntry struct {
	pid   int32
	ppid  int32
	uid   uint32
	state string
	start time.Time
	name  string
}

// ListProcesses reads the machine's processes: one sysctl for what they
// share, then the calls only the fields that differ need.
func (s darwinProcessSource) ListProcesses(ctx context.Context, detail processDetail) ([]domain.Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	kinfos, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	lib, err := loadProcInfoLib()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	totalMemory, memoryErr := s.TotalMemoryWithContext(ctx)
	now := time.Now()

	entries := make([]darwinProcessEntry, 0, len(kinfos))
	for _, kinfo := range kinfos {
		pid := kinfo.Proc.P_pid
		// PID 0 is the kernel's idle task: it has no process to read.
		if pid <= 0 {
			continue
		}
		entries = append(entries, darwinProcessEntry{
			pid:   pid,
			ppid:  kinfo.Eproc.Ppid,
			uid:   kinfo.Eproc.Pcred.P_ruid,
			state: darwinStateName(kinfo.Proc.P_stat),
			start: time.Unix(kinfo.Proc.P_starttime.Sec, int64(kinfo.Proc.P_starttime.Usec)*1000),
			name:  commName(kinfo.Proc.P_comm),
		})
	}

	jobs := make(chan darwinProcessEntry, len(entries))
	results := make(chan *domain.Process, len(entries))
	workerCount := min(runtime.GOMAXPROCS(0), darwinScanWorkers)
	if workerCount < 1 {
		workerCount = 1
	}
	if workerCount > len(entries) {
		workerCount = len(entries)
	}
	var workers sync.WaitGroup
	workers.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer workers.Done()
			probe := &procInfoProbe{}
			for entry := range jobs {
				if ctx.Err() != nil {
					return
				}
				// libproc reports failure through the calling thread's errno,
				// read through __error, so the reads must happen on the thread
				// that made the call.
				runtime.LockOSThread()
				process := readDarwinProcess(ctx, entry, detail, totalMemory, now, lib, probe)
				runtime.UnlockOSThread()
				if process != nil {
					results <- process
				}
			}
		}()
	}
sendEntries:
	for _, entry := range entries {
		select {
		case jobs <- entry:
		case <-ctx.Done():
			break sendEntries
		}
	}
	close(jobs)
	workers.Wait()
	close(results)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	processes := make([]domain.Process, 0, len(entries))
	for process := range results {
		processes = append(processes, *process)
	}
	sort.Slice(processes, func(i, j int) bool { return processes[i].PID < processes[j].PID })
	if memoryErr != nil {
		return processes, SummarizeReadErrors("process scan", []error{fmt.Errorf("read total memory: %w", memoryErr)})
	}
	return processes, nil
}

// readDarwinProcess fills what the bulk read cannot, through libproc. A
// summary scan needs two calls per process - the executable, and one rusage
// read carrying CPU time, memory and disk - and a table scan the same two,
// taking its parents, state and user from the bulk record. A full scan also
// reads the argument record, which carries the command line, and adds the
// task info for the thread count. A process that ended while the scan ran
// is reported as nil. A counter the platform would not report marks the
// row's metrics unknown rather than failing the scan, as the generic path
// does.
func readDarwinProcess(ctx context.Context, entry darwinProcessEntry, detail processDetail, totalMemory uint64, now time.Time, lib *procInfoLib, probe *procInfoProbe) *domain.Process {
	if ctx.Err() != nil {
		return nil
	}
	process := &domain.Process{
		PID:       entry.pid,
		Name:      entry.name,
		StartTime: entry.start,
	}
	metricsUnknown := false

	// One read of the kernel's argument record answers both the executable
	// and the command line, where a path call and a command-line call
	// resolved the same record twice; a summary needs only the path, which
	// its own call reads from that record as well.
	executable := ""
	var err error
	if detail == detailFull {
		var argv []string
		var execPath string
		execPath, argv, err = probe.procArgs(lib, entry.pid)
		if err != nil && isProcessGone(err) {
			return nil
		}
		if err == nil {
			process.Cmdline = strings.Join(argv, " ")
			// The record keeps the path the program was launched with, which
			// may be relative; the path call resolves the executable itself.
			if filepath.IsAbs(execPath) {
				executable = execPath
			} else {
				executable, err = probe.executable(lib, entry.pid)
			}
		} else {
			// The kernel may refuse the record of a protected process while
			// its path alone is readable.
			executable, err = probe.executable(lib, entry.pid)
		}
		if err != nil && isProcessGone(err) {
			return nil
		}
	} else {
		executable, err = probe.executable(lib, entry.pid)
		if err != nil && isProcessGone(err) {
			return nil
		}
	}
	process.Executable = executable
	if process.Name == "" {
		process.Name = fmt.Sprintf("pid-%d", entry.pid)
	} else if executable != "" && len(process.Name) >= darwinCommCut {
		// p_comm holds 16 bytes and is always terminated by the kernel, so
		// a long name reads cut short rather than as unterminated bytes.
		// The executable's own name is whole, and is the same name when it
		// starts with what was cut.
		if base := filepath.Base(executable); base != "." && base != string(filepath.Separator) &&
			strings.HasPrefix(base, process.Name) {
			process.Name = base
		}
	}

	if detail >= detailTable {
		process.PPID = entry.ppid
		process.Status = entry.state
		process.Username = usernameByUID(entry.uid)
	}

	// proc_pid_rusage reports CPU time in nanoseconds on every architecture,
	// and the same resident size the task info carries; one call answers
	// what three separate gopsutil calls did.
	if err := probe.rusage(lib, entry.pid); err != nil {
		if isProcessGone(err) {
			return nil
		}
		metricsUnknown = true
	} else {
		process.MemoryRSS = probe.usage.residentSize
		if totalMemory > 0 {
			process.MemoryPercent = float32(100 * float64(process.MemoryRSS) / float64(totalMemory))
		}
		process.CPUTimeSeconds = float64(probe.usage.userTime+probe.usage.systemTime) / float64(time.Second)
		// The first scan has no earlier sample to compare against; the
		// lifetime average is what the counters give for it, at no call.
		if age := now.Sub(entry.start).Seconds(); age > 0 {
			process.CPUPercent = process.CPUTimeSeconds / age * 100
		}
		process.DiskReadBytes = probe.usage.diskBytesRead
		process.DiskWriteBytes = probe.usage.diskBytesWritten
	}

	if detail == detailFull {
		if err := probe.taskInfo(lib, entry.pid); err != nil {
			if isProcessGone(err) {
				return nil
			}
			metricsUnknown = true
		} else {
			process.Threads = probe.task.threadnum
		}
	}

	if detail >= detailTable && !metricsUnknown && process.MemoryRSS == 0 && process.CPUTimeSeconds == 0 &&
		process.Username != "" && process.Username != operatorUsername() &&
		(detail != detailFull || process.Threads == 0) {
		metricsUnknown = true
	}
	process.MetricsUnknown = metricsUnknown
	return process
}

// isProcessGone reports a process that ended while the scan ran, which is
// not an error to report for that row. libproc answers a vanished PID with
// ESRCH and gopsutil with its own not-running error or a plain message.
func isProcessGone(err error) bool {
	return err != nil && (errors.Is(err, gprocess.ErrorProcessNotRunning) ||
		errors.Is(err, syscall.ESRCH) ||
		strings.Contains(err.Error(), "no such process"))
}

// commName reads p_comm, which holds 16 bytes of name.
func commName(comm [17]byte) string {
	for i, b := range comm {
		if b == 0 {
			return string(comm[:i])
		}
	}
	return string(comm[:])
}

// darwinStateName turns the state code of extern_proc into the word the
// rest of the app speaks: SIDL, SRUN, SSLEEP, SSTOP and SZOMB are 1 to 5,
// and ps writes them as I, R, S, T and Z.
func darwinStateName(state int8) string {
	switch state {
	case 1:
		return normalizePSState("I")
	case 2:
		return normalizePSState("R")
	case 3:
		return normalizePSState("S")
	case 4:
		return normalizePSState("T")
	case 5:
		return normalizePSState("Z")
	}
	return ""
}

// Usernames by user ID.
//
// The bulk read carries each process's user ID, and turning one into the
// account's name is a lookup in the directory service per distinct account
// rather than per process; the cache adds the time bound that keeps a
// renamed account from reading under its old name forever.
const uidNameTTL = 5 * time.Minute

var uidNames struct {
	sync.Mutex
	byUID map[uint32]uidName
}

type uidName struct {
	name string
	at   time.Time
}

func usernameByUID(uid uint32) string {
	uidNames.Lock()
	entry, ok := uidNames.byUID[uid]
	uidNames.Unlock()
	if ok && time.Since(entry.at) < uidNameTTL {
		return entry.name
	}
	name := ""
	if account, err := user.LookupId(strconv.FormatUint(uint64(uid), 10)); err == nil {
		name = account.Username
	}
	uidNames.Lock()
	if uidNames.byUID == nil {
		uidNames.byUID = make(map[uint32]uidName)
	}
	uidNames.byUID[uid] = uidName{name: name, at: time.Now()}
	uidNames.Unlock()
	return name
}
