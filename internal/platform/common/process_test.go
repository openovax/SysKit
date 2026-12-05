package common

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	gprocess "github.com/shirou/gopsutil/v4/process"

	"github.com/openovax/syskit/internal/domain"
)

type fakeProcessSource struct {
	pids           []int32
	handles        map[int32]processHandle
	totalMemory    uint64
	pidsErr        error
	newErr         error
	totalMemoryErr error

	mu               sync.Mutex
	pidsCalls        int
	totalMemoryCalls int
}

func (s *fakeProcessSource) PidsWithContext(ctx context.Context) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.pidsCalls++
	s.mu.Unlock()
	return append([]int32(nil), s.pids...), s.pidsErr
}

func (s *fakeProcessSource) NewProcessWithContext(ctx context.Context, pid int32) (processHandle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.newErr != nil {
		return nil, s.newErr
	}
	handle, ok := s.handles[pid]
	if !ok {
		return nil, gprocess.ErrorProcessNotRunning
	}
	return handle, nil
}

func (s *fakeProcessSource) TotalMemoryWithContext(ctx context.Context) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	s.totalMemoryCalls++
	s.mu.Unlock()
	return s.totalMemory, s.totalMemoryErr
}

type fakeProcess struct {
	pid         int32
	name        string
	executable  string
	cmdline     string
	ppid        int32
	username    string
	cpuPercent  float64
	rss         uint64
	threads     int32
	zeroThreads bool
	startMillis int64
	status      []string
	times       *cpu.TimesStat
	ioCounters  *gprocess.IOCountersStat
	ioErr       error

	nameErr       error
	exeErr        error
	cmdlineErr    error
	ppidErr       error
	usernameErr   error
	cpuPercentErr error
	memoryErr     error
	threadsErr    error
	createTimeErr error
	statusErr     error
	timesErr      error
	killErr       error
	nameHook      func()
}

func (p *fakeProcess) NameWithContext(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.nameHook != nil {
		p.nameHook()
	}
	if p.nameErr != nil {
		return "", p.nameErr
	}
	if p.name == "" {
		return "process", nil
	}
	return p.name, nil
}

func (p *fakeProcess) ExeWithContext(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.exeErr != nil {
		return "", p.exeErr
	}
	if p.executable == "" {
		return "/bin/process", nil
	}
	return p.executable, nil
}

func (p *fakeProcess) CmdlineWithContext(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.cmdlineErr != nil {
		return "", p.cmdlineErr
	}
	if p.cmdline == "" {
		return "process --run", nil
	}
	return p.cmdline, nil
}

func (p *fakeProcess) PpidWithContext(ctx context.Context) (int32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if p.ppidErr != nil {
		return 0, p.ppidErr
	}
	if p.ppid == 0 {
		return 1, nil
	}
	return p.ppid, nil
}

func (p *fakeProcess) UsernameWithContext(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if p.usernameErr != nil {
		return "", p.usernameErr
	}
	if p.username == "" {
		return "user", nil
	}
	return p.username, nil
}

func (p *fakeProcess) CPUPercentWithContext(ctx context.Context) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return p.cpuPercent, p.cpuPercentErr
}

func (p *fakeProcess) MemoryInfoWithContext(ctx context.Context) (*gprocess.MemoryInfoStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.memoryErr != nil {
		return nil, p.memoryErr
	}
	return &gprocess.MemoryInfoStat{RSS: p.rss, VMS: p.rss * 2}, nil
}

func (p *fakeProcess) NumThreadsWithContext(ctx context.Context) (int32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if p.threadsErr != nil {
		return 0, p.threadsErr
	}
	if p.threads == 0 {
		if p.zeroThreads {
			return 0, nil
		}
		return 1, nil
	}
	return p.threads, nil
}

func (p *fakeProcess) CreateTimeWithContext(ctx context.Context) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if p.createTimeErr != nil {
		return 0, p.createTimeErr
	}
	if p.startMillis == 0 {
		return 1_700_000_000_000, nil
	}
	return p.startMillis, nil
}

func (p *fakeProcess) StatusWithContext(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.statusErr != nil {
		return nil, p.statusErr
	}
	if p.status == nil {
		return []string{"running"}, nil
	}
	return append([]string(nil), p.status...), nil
}

func (p *fakeProcess) TimesWithContext(ctx context.Context) (*cpu.TimesStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.timesErr != nil {
		return nil, p.timesErr
	}
	if p.times == nil {
		return &cpu.TimesStat{User: 1.25, System: 2.5}, nil
	}
	return p.times, nil
}

func (p *fakeProcess) IOCountersWithContext(ctx context.Context) (*gprocess.IOCountersStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p.ioCounters, p.ioErr
}

func (p *fakeProcess) KillWithContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.killErr
}

func TestListProcessesSortsAndPreservesPartialData(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{20, 10},
		handles: map[int32]processHandle{
			10: &fakeProcess{pid: 10, name: "ten", startMillis: 1000, rss: 100},
			20: &fakeProcess{pid: 20, name: "twenty", startMillis: 2000, rss: 200, usernameErr: domain.ErrPermissionDenied},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 2}
	processes, err := provider.ListProcesses(context.Background())
	// A field the platform would not give leaves that column empty; it does
	// not make the scan partial, because every row is still there. macOS
	// refuses the command line of its own protected processes while their
	// PID, memory and CPU read fine, and counting that as partial made every
	// page report incomplete data on every scan.
	if err != nil {
		t.Fatalf("error = %v, want none: a degraded field is not a partial scan", err)
	}
	if len(processes) != 2 || processes[0].PID != 10 || processes[1].PID != 20 {
		t.Fatalf("processes = %#v", processes)
	}
	if processes[0].MemoryPercent != 10 || processes[1].MemoryPercent != 20 {
		t.Fatalf("memory percentages = %v, %v", processes[0].MemoryPercent, processes[1].MemoryPercent)
	}
}

func TestGetProcessMapsNotRunningAndHonorsCancellation(t *testing.T) {
	provider := &ProcessProvider{source: &fakeProcessSource{newErr: gprocess.ErrorProcessNotRunning}, workers: 1}
	if _, err := provider.GetProcess(context.Background(), 99); !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("error = %v, want process not found", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.ListProcesses(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestGetProcessPopulatesEveryField(t *testing.T) {
	source := &fakeProcessSource{
		handles: map[int32]processHandle{
			42: &fakeProcess{
				pid:         42,
				name:        "worker",
				executable:  "/usr/bin/worker",
				cmdline:     "worker --serve",
				ppid:        7,
				username:    "alice",
				cpuPercent:  7.5,
				rss:         250,
				threads:     6,
				startMillis: 1_700_000_000_123,
				status:      []string{"sleeping", "waiting"},
				times:       &cpu.TimesStat{User: 3.5, System: 4.5},
			},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	got, err := provider.GetProcess(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetProcess error = %v", err)
	}
	want := domain.Process{
		PID:            42,
		PPID:           7,
		Name:           "worker",
		Executable:     "/usr/bin/worker",
		Cmdline:        "worker --serve",
		Username:       "alice",
		CPUPercent:     7.5,
		MemoryRSS:      250,
		MemoryPercent:  25,
		Threads:        6,
		StartTime:      time.UnixMilli(1_700_000_000_123),
		Status:         "sleeping,waiting",
		CPUTimeSeconds: 8,
	}
	if got == nil || *got != want {
		t.Fatalf("process = %#v, want %#v", got, want)
	}
}

func TestDiskCountersUseTheShapeThePlatformReports(t *testing.T) {
	// gopsutil fills ReadBytes/WriteBytes on Linux and Windows, and
	// DiskReadBytes/DiskWriteBytes where storage is distinguished from all
	// I/O (macOS and Linux). Reading only ReadBytes left every macOS disk
	// rate at zero.
	source := &fakeProcessSource{
		handles: map[int32]processHandle{
			1: &fakeProcess{
				pid: 1, name: "darwin", startMillis: 1000, username: "alice",
				ioCounters: &gprocess.IOCountersStat{DiskReadBytes: 4096, DiskWriteBytes: 8192},
			},
			2: &fakeProcess{
				pid: 2, name: "windows", startMillis: 1000, username: "alice",
				ioCounters: &gprocess.IOCountersStat{ReadBytes: 100, WriteBytes: 200},
			},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	for _, test := range []struct {
		pid         int32
		read, write uint64
	}{
		{pid: 1, read: 4096, write: 8192},
		{pid: 2, read: 100, write: 200},
	} {
		got, err := provider.GetProcess(context.Background(), test.pid)
		if err != nil {
			t.Fatalf("GetProcess(%d): %v", test.pid, err)
		}
		if got.DiskReadBytes != test.read || got.DiskWriteBytes != test.write {
			t.Errorf("PID %d disk = %d/%d, want %d/%d",
				test.pid, got.DiskReadBytes, got.DiskWriteBytes, test.read, test.write)
		}
	}
}

// TestProcessMetricsThePlatformWithheldAreMarkedUnknown covers the silent
// case macOS has: a protected process reports RSS, threads and CPU time as
// zero without an error, so the row must say the numbers are unknown rather
// than let a reader act on a zero that was never measured.
func TestProcessMetricsThePlatformWithheldAreMarkedUnknown(t *testing.T) {
	if operatorUsername() == "" {
		t.Skip("current user is unavailable")
	}
	other := "not-" + operatorUsername()
	tests := []struct {
		name    string
		process *fakeProcess
		want    bool
	}{
		{
			name:    "another user's process reporting positional zeros",
			process: &fakeProcess{pid: 1, username: other, zeroThreads: true, times: &cpu.TimesStat{}},
			want:    true,
		},
		{
			name:    "our own process reporting real zeros",
			process: &fakeProcess{pid: 2, username: operatorUsername(), zeroThreads: true, times: &cpu.TimesStat{}},
			want:    false,
		},
		{
			name:    "another user's process whose counters read",
			process: &fakeProcess{pid: 3, username: other, rss: 4096},
			want:    false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &ProcessProvider{
				source: &fakeProcessSource{
					handles:     map[int32]processHandle{tt.process.pid: tt.process},
					totalMemory: 1 << 20,
				},
				workers: 1,
			}
			got, err := provider.GetProcess(context.Background(), tt.process.pid)
			if err != nil {
				t.Fatalf("GetProcess: %v", err)
			}
			if got.MetricsUnknown != tt.want {
				t.Fatalf("MetricsUnknown = %v, want %v for %#v", got.MetricsUnknown, tt.want, got)
			}
		})
	}
}

func TestProcessFieldReadFailureMarksMetricsUnknown(t *testing.T) {
	handle := &fakeProcess{pid: 9, username: operatorUsername(), memoryErr: errors.New("memory denied")}
	provider := &ProcessProvider{
		source:  &fakeProcessSource{handles: map[int32]processHandle{9: handle}, totalMemory: 1 << 20},
		workers: 1,
	}
	got, err := provider.GetProcess(context.Background(), 9)
	if err != nil {
		t.Fatalf("GetProcess: %v", err)
	}
	if !got.MetricsUnknown {
		t.Fatalf("MetricsUnknown = false, want true when memory info could not be read")
	}
}

func TestGetProcessPreservesPartialFieldData(t *testing.T) {
	readErr := errors.New("field read failed")
	tests := []struct {
		name      string
		configure func(*fakeProcess)
	}{
		{name: "name", configure: func(p *fakeProcess) { p.nameErr = readErr }},
		{name: "executable", configure: func(p *fakeProcess) { p.exeErr = readErr }},
		{name: "cmdline", configure: func(p *fakeProcess) { p.cmdlineErr = readErr }},
		{name: "ppid", configure: func(p *fakeProcess) { p.ppidErr = readErr }},
		{name: "username", configure: func(p *fakeProcess) { p.usernameErr = readErr }},
		{name: "cpu percent", configure: func(p *fakeProcess) { p.cpuPercentErr = readErr }},
		{name: "memory", configure: func(p *fakeProcess) { p.memoryErr = readErr }},
		{name: "threads", configure: func(p *fakeProcess) { p.threadsErr = readErr }},
		{name: "create time", configure: func(p *fakeProcess) { p.createTimeErr = readErr }},
		{name: "status", configure: func(p *fakeProcess) { p.statusErr = readErr }},
		{name: "cpu times", configure: func(p *fakeProcess) { p.timesErr = readErr }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handle := &fakeProcess{pid: 5}
			tt.configure(handle)
			provider := &ProcessProvider{
				source: &fakeProcessSource{
					handles:     map[int32]processHandle{5: handle},
					totalMemory: 1000,
				},
				workers: 1,
			}

			got, err := provider.GetProcess(context.Background(), 5)
			if got == nil || got.PID != 5 {
				t.Fatalf("process = %#v, want the row for PID 5", got)
			}
			// The row is kept and the failed field is empty. Only a whole
			// process that cannot be read makes a result partial; one field
			// the platform withholds does not, or a machine with protected
			// processes would always look half-read.
			if err != nil && !errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("error = %v, want none or a partial result", err)
			}
		})
	}
}

func TestGetProcessCreateTimeFailureLeavesZeroStartTime(t *testing.T) {
	provider := &ProcessProvider{
		source: &fakeProcessSource{
			handles: map[int32]processHandle{
				9: &fakeProcess{pid: 9, createTimeErr: domain.ErrPermissionDenied},
			},
			totalMemory: 1000,
		},
		workers: 1,
	}

	got, err := provider.GetProcess(context.Background(), 9)
	if !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("error = %v, want partial result", err)
	}
	if got == nil || !got.StartTime.IsZero() {
		t.Fatalf("process = %#v, want zero start time", got)
	}
}

func TestGetProcessUsesPIDNameWhenNameUnavailable(t *testing.T) {
	provider := &ProcessProvider{
		source: &fakeProcessSource{
			handles: map[int32]processHandle{
				7: &fakeProcess{pid: 7, nameErr: domain.ErrPermissionDenied},
			},
			totalMemory: 1000,
		},
		workers: 1,
	}

	got, err := provider.GetProcess(context.Background(), 7)
	// The row is kept under a stand-in name, which is a degradation of one
	// column rather than a missing process.
	if err != nil {
		t.Fatalf("error = %v, want none for a process with a degraded name", err)
	}
	if got == nil || got.Name != "pid-7" {
		t.Fatalf("process = %#v, want fallback name pid-7", got)
	}
}

func TestGetProcessTreatsVanishedHandleAsNotFound(t *testing.T) {
	tests := []struct {
		name     string
		vanished error
	}{
		{name: "process not running", vanished: gprocess.ErrorProcessNotRunning},
		// The identity read's ENOENT is /proc/<pid> gone on Linux, which is
		// how a process that ended between the listing and the read reports.
		{name: "identity entry missing", vanished: fs.ErrNotExist},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &ProcessProvider{
				source: &fakeProcessSource{
					handles: map[int32]processHandle{
						8: &fakeProcess{pid: 8, nameErr: tt.vanished},
					},
					totalMemory: 1000,
				},
				workers: 1,
			}

			if _, err := provider.GetProcess(context.Background(), 8); !errors.Is(err, domain.ErrProcessNotFound) {
				t.Fatalf("error = %v, want process not found", err)
			}
		})
	}
}

func TestListProcessesSkipsVanishedProcesses(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{3, 1, 2},
		handles: map[int32]processHandle{
			1: &fakeProcess{pid: 1, name: "one"},
			3: &fakeProcess{pid: 3, nameErr: gprocess.ErrorProcessNotRunning},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 2}

	processes, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses error = %v", err)
	}
	if len(processes) != 1 || processes[0].PID != 1 {
		t.Fatalf("processes = %#v, want only PID 1", processes)
	}
}

// A Linux kernel thread has no executable behind /proc/<pid>/exe: the
// readlink answers ENOENT while the process is plainly running. That is a
// missing field, not an ended process, and the thread belongs in the list.
func TestListProcessesKeepsProcessesWhoseExecutableIsMissing(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{2, 4},
		handles: map[int32]processHandle{
			2: &fakeProcess{pid: 2, name: "kthreadd", exeErr: fs.ErrNotExist, cmdlineErr: fs.ErrNotExist},
			4: &fakeProcess{pid: 4, name: "kworker/0:1", exeErr: fs.ErrNotExist, cmdlineErr: fs.ErrNotExist},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	processes, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses error = %v, want none for missing optional fields", err)
	}
	if len(processes) != 2 {
		t.Fatalf("%d processes, want both kernel threads: %+v", len(processes), processes)
	}
	if processes[0].Name != "kthreadd" || processes[1].Name != "kworker/0:1" {
		t.Fatalf("processes = %+v, want kthreadd and kworker/0:1", processes)
	}
}

// The identity read is the one that can say the process ended: its entry is
// gone with the process, unlike the fields that can be absent from a live one.
func TestListProcessesSkipsProcessWhoseNameEntryIsMissing(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{1, 3},
		handles: map[int32]processHandle{
			1: &fakeProcess{pid: 1, name: "init"},
			3: &fakeProcess{pid: 3, nameErr: fs.ErrNotExist},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	processes, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses error = %v", err)
	}
	if len(processes) != 1 || processes[0].PID != 1 {
		t.Fatalf("processes = %+v, want only PID 1", processes)
	}
}

// A scan refused for every process read nothing: that is a failure, not a
// partial answer a script would read as an empty machine.
func TestListProcessesWhereEveryProcessIsRefusedIsAFailure(t *testing.T) {
	refusal := domain.ErrPermissionDenied
	provider := &ProcessProvider{
		source:  &fakeProcessSource{pids: []int32{1, 2}, newErr: refusal, totalMemory: 1000},
		workers: 1,
	}
	processes, err := provider.ListProcesses(context.Background())
	if err == nil {
		t.Fatal("error = nil, want the refusal")
	}
	if errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("error = %v, want a failure rather than a partial result", err)
	}
	if !errors.Is(err, refusal) {
		t.Fatalf("error = %v, want it to carry the refusal", err)
	}
	if len(processes) != 0 {
		t.Fatalf("processes = %#v, want none", processes)
	}
}

func TestListProcessesReadsTotalMemoryOnce(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{20, 10},
		handles: map[int32]processHandle{
			10: &fakeProcess{pid: 10, rss: 100},
			20: &fakeProcess{pid: 20, rss: 200},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 2}

	processes, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses error = %v", err)
	}
	if len(processes) != 2 || processes[0].MemoryPercent != 10 || processes[1].MemoryPercent != 20 {
		t.Fatalf("processes = %#v", processes)
	}
	source.mu.Lock()
	calls := source.totalMemoryCalls
	source.mu.Unlock()
	if calls != 1 {
		t.Fatalf("total memory calls = %d, want 1", calls)
	}
}

func TestListProcessesTotalMemoryFailureIsPartial(t *testing.T) {
	memoryErr := errors.New("memory read failed")
	source := &fakeProcessSource{
		pids:           []int32{1},
		handles:        map[int32]processHandle{1: &fakeProcess{pid: 1, rss: 100}},
		totalMemoryErr: memoryErr,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	processes, err := provider.ListProcesses(context.Background())
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, memoryErr) {
		t.Fatalf("error = %v, want partial result wrapping memory error", err)
	}
	if len(processes) != 1 || processes[0].PID != 1 || processes[0].MemoryPercent != 0 {
		t.Fatalf("processes = %#v, want preserved process with zero memory percentage", processes)
	}
}

func TestListProcessesPropagatesPIDFailure(t *testing.T) {
	pidsErr := errors.New("pid read failed")
	provider := &ProcessProvider{
		source:  &fakeProcessSource{pidsErr: pidsErr},
		workers: 1,
	}

	processes, err := provider.ListProcesses(context.Background())
	if !errors.Is(err, pidsErr) {
		t.Fatalf("error = %v, want pid read failure", err)
	}
	if processes != nil {
		t.Fatalf("processes = %#v, want nil", processes)
	}
}

func TestProcessReadersPropagateCancellationDuringHandleRead(t *testing.T) {
	tests := []struct {
		name string
		read func(context.Context, *ProcessProvider) error
	}{
		{
			name: "list",
			read: func(ctx context.Context, provider *ProcessProvider) error {
				_, err := provider.ListProcesses(ctx)
				return err
			},
		},
		{
			name: "get",
			read: func(ctx context.Context, provider *ProcessProvider) error {
				_, err := provider.GetProcess(ctx, 1)
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			provider := &ProcessProvider{
				source: &fakeProcessSource{
					pids: []int32{1},
					handles: map[int32]processHandle{
						1: &fakeProcess{pid: 1, nameHook: cancel},
					},
					totalMemory: 1000,
				},
				workers: 1,
			}

			if err := tt.read(ctx, provider); !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestGetProcessHonorsPreCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &ProcessProvider{source: &fakeProcessSource{}, workers: 1}

	if _, err := provider.GetProcess(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestNewProcessProviderSelectsBoundedWorkers(t *testing.T) {
	want := runtime.GOMAXPROCS(0)
	if want > 8 {
		want = 8
	}
	if got := NewProcessProvider().workers; got != want {
		t.Fatalf("workers = %d, want %d", got, want)
	}
}

func TestGetCurrentProcess(t *testing.T) {
	provider := NewProcessProvider()
	pid := int32(os.Getpid())
	process, err := provider.GetProcess(context.Background(), pid)
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("GetProcess error = %v", err)
	}
	if process == nil || process.PID != pid {
		t.Fatalf("process = %#v, want current PID %d", process, pid)
	}
}

type blockingProcess struct {
	fakeProcess
	gate    chan struct{}
	started chan<- struct{}
	active  *atomic.Int32
	maximum *atomic.Int32
}

func (p *blockingProcess) NameWithContext(ctx context.Context) (string, error) {
	current := p.active.Add(1)
	defer p.active.Add(-1)
	for {
		maximum := p.maximum.Load()
		if current <= maximum || p.maximum.CompareAndSwap(maximum, current) {
			break
		}
	}
	select {
	case p.started <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case <-p.gate:
		return p.fakeProcess.NameWithContext(ctx)
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestListProcessesBoundsWorkerConcurrency(t *testing.T) {
	const pidCount = 16
	gate := make(chan struct{})
	started := make(chan struct{}, pidCount)
	var active atomic.Int32
	var maximum atomic.Int32
	pids := make([]int32, pidCount)
	handles := make(map[int32]processHandle, pidCount)
	for i := range pids {
		pid := int32(i + 1)
		pids[i] = pid
		handles[pid] = &blockingProcess{
			fakeProcess: fakeProcess{pid: pid},
			gate:        gate,
			started:     started,
			active:      &active,
			maximum:     &maximum,
		}
	}
	provider := &ProcessProvider{
		source: &fakeProcessSource{
			pids:        pids,
			handles:     handles,
			totalMemory: 1000,
		},
		workers: 32,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		processes []domain.Process
		err       error
	}
	done := make(chan result, 1)
	go func() {
		processes, err := provider.ListProcesses(ctx)
		done <- result{processes: processes, err: err}
	}()

	var release sync.Once
	closeGate := func() { release.Do(func() { close(gate) }) }
	defer closeGate()
	for i := 0; i < 8; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d process reads started, want 8 concurrent workers", i)
		}
	}
	select {
	case <-started:
		t.Fatal("more than eight process reads started before the worker gate opened")
	case <-time.After(50 * time.Millisecond):
	}
	closeGate()

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("ListProcesses error = %v", got.err)
		}
		if len(got.processes) != pidCount {
			t.Fatalf("process count = %d, want %d", len(got.processes), pidCount)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ListProcesses did not finish after releasing process reads")
	}
	if got := maximum.Load(); got > 8 {
		t.Fatalf("maximum concurrent process reads = %d, want at most 8", got)
	}
}

// The platform's own report on what a failed field means.
//
// On macOS the system withholds the command line and the executable of its
// own protected processes while their PID, memory, CPU and name read fine.
// That is not a failed scan: a field the system withholds stays empty, and
// the answer is still reported complete.

func TestAnOptionalFieldTheSystemWithholdsIsNotAFailedScan(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{10, 20},
		handles: map[int32]processHandle{
			10: &fakeProcess{pid: 10, name: "readable", startMillis: 1000, rss: 100},
			// The protected one: its name and memory read, its command line
			// and executable do not.
			20: &fakeProcess{
				pid: 20, name: "protected", startMillis: 2000, rss: 200,
				cmdlineErr: domain.ErrPermissionDenied,
				exeErr:     domain.ErrPermissionDenied,
			},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 2}
	processes, err := provider.ListProcesses(context.Background())

	if err != nil {
		t.Fatalf("error = %v, want none: both processes were read", err)
	}
	if len(processes) != 2 {
		t.Fatalf("%d processes, want both rows", len(processes))
	}
	for _, process := range processes {
		if process.PID == 20 && process.MemoryRSS != 200 {
			t.Errorf("the protected process lost its memory: %+v", process)
		}
	}
}

func TestAProcessThatCannotBeReadStillMakesTheScanPartial(t *testing.T) {
	// The other half: a whole process missing from the list is a real gap,
	// and the scan must say so.
	source := &fakeProcessSource{
		pids: []int32{10},
		handles: map[int32]processHandle{
			10: &fakeProcess{pid: 10, name: "ok", startMillis: 1000},
		},
		totalMemory: 1000,
		newErr:      domain.ErrPermissionDenied,
	}
	provider := &ProcessProvider{source: source, workers: 1}
	_, err := provider.ListProcesses(context.Background())
	if err == nil {
		t.Fatal("a process that could not be opened left the scan complete")
	}
}

func TestPIDZeroIsNotAskedFor(t *testing.T) {
	// PID 0 is the kernel's idle task on several platforms: it has no
	// process to read, and asking for one failed with a message that marked
	// every scan partial.
	source := &fakeProcessSource{
		pids: []int32{0, 10},
		handles: map[int32]processHandle{
			10: &fakeProcess{pid: 10, name: "ok", startMillis: 1000},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}
	processes, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("error = %v, want none: PID 0 is not a process", err)
	}
	if len(processes) != 1 || processes[0].PID != 10 {
		t.Errorf("processes %+v, want only PID 10", processes)
	}
}
