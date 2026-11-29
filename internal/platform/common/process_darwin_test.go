//go:build darwin

package common

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gprocess "github.com/shirou/gopsutil/v4/process"

	"github.com/openovax/syskit/internal/domain"
)

// TestDarwinBulkReadMatchesThePerProcessReads checks the bulk scan against
// the process calls it replaced: the start time must be the same kernel
// record gopsutil reads, the name is the executable's, and a summary keeps
// exactly the fields a ranking reads.
func TestDarwinBulkReadMatchesThePerProcessReads(t *testing.T) {
	ctx := context.Background()
	pid := int32(os.Getpid())
	provider := NewProcessProvider()

	summaries, summaryErr := provider.ListProcessSummaries(ctx)
	tableRows, tableErr := provider.ListProcessTable(ctx)
	fullRows, fullErr := provider.ListProcesses(ctx)
	summary := findProcess(t, summaries, summaryErr, pid)
	table := findProcess(t, tableRows, tableErr, pid)
	full := findProcess(t, fullRows, fullErr, pid)

	handle, err := gprocess.NewProcessWithContext(ctx, pid)
	if err != nil {
		t.Fatalf("open current process: %v", err)
	}
	createTime, err := handle.CreateTimeWithContext(ctx)
	if err != nil {
		t.Fatalf("read create time: %v", err)
	}

	for name, process := range map[string]*domain.Process{"summary": summary, "table": table, "full": full} {
		if process.Name == "" || process.Executable == "" {
			t.Errorf("%s: name %q executable %q, want both read", name, process.Name, process.Executable)
		}
		if process.MemoryRSS == 0 || process.StartTime.IsZero() {
			t.Errorf("%s: memory %d start %v, want both read", name, process.MemoryRSS, process.StartTime)
		}
		if got := process.StartTime.UnixMilli(); got != createTime {
			t.Errorf("%s: start %d ms, want %d ms as gopsutil reads it", name, got, createTime)
		}
	}

	// The table's columns take their parents, state and user from the bulk
	// record, and the counters it shares with the summary.
	if table.PPID != full.PPID || table.Username != full.Username || table.Status != full.Status {
		t.Errorf("table: ppid %d user %q status %q, want %d/%q/%q from the bulk record",
			table.PPID, table.Username, table.Status, full.PPID, full.Username, full.Status)
	}
	// The two fields no column shows are left to the on-demand full read.
	if table.Cmdline != "" || table.Threads != 0 {
		t.Errorf("table read a card field: cmdline %q, threads %d", table.Cmdline, table.Threads)
	}

	if full.PPID != int32(os.Getppid()) {
		t.Errorf("PPID = %d, want %d", full.PPID, os.Getppid())
	}
	if account := operatorUsername(); account != "" && full.Username != account {
		t.Errorf("username = %q, want %q", full.Username, account)
	}
	if full.Threads == 0 || full.Status == "" || full.Cmdline == "" {
		t.Errorf("full: threads %d status %q cmdline %q, want all read",
			full.Threads, full.Status, full.Cmdline)
	}

	if summary.Cmdline != "" || summary.PPID != 0 || summary.Username != "" ||
		summary.Threads != 0 || summary.Status != "" {
		t.Errorf("summary read a detail field: %#v", summary)
	}
}

func findProcess(t *testing.T, processes []domain.Process, err error, want int32) *domain.Process {
	t.Helper()
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("list processes: %v", err)
	}
	for i := range processes {
		if processes[i].PID == want {
			return &processes[i]
		}
	}
	t.Fatalf("PID %d missing from the scan", want)
	return nil
}

// TestDarwinLibprocReadsMatchGopsutil pins the raw libproc bindings to the
// library calls they replaced. A struct layout that drifted, or a time
// unit read wrongly, would show as a mismatch here instead of as numbers
// nobody could tell were wrong on the page.
func TestDarwinLibprocReadsMatchGopsutil(t *testing.T) {
	ctx := context.Background()
	pid := int32(os.Getpid())
	lib, err := loadProcInfoLib()
	if err != nil {
		t.Fatalf("load libproc: %v", err)
	}
	var probe procInfoProbe
	executable, err := probe.executable(lib, pid)
	if err != nil {
		t.Fatalf("proc_pidpath: %v", err)
	}
	if err := probe.taskInfo(lib, pid); err != nil {
		t.Fatalf("proc_pidinfo: %v", err)
	}
	if err := probe.rusage(lib, pid); err != nil {
		t.Fatalf("proc_pid_rusage: %v", err)
	}

	handle, err := gprocess.NewProcessWithContext(ctx, pid)
	if err != nil {
		t.Fatalf("open current process: %v", err)
	}
	wantExecutable, err := handle.ExeWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil executable: %v", err)
	}
	if executable != wantExecutable {
		t.Errorf("executable = %q, want %q", executable, wantExecutable)
	}

	memory, err := handle.MemoryInfoWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil memory: %v", err)
	}
	// The two reads are not simultaneous, so the resident size may move;
	// a wrong field would be off by far more than this.
	diff := float64(memory.RSS) - float64(probe.usage.residentSize)
	if diff < 0 {
		diff = -diff
	}
	if limit := float64(max64(memory.RSS/2, 8<<20)); diff > limit {
		t.Errorf("resident size %d, gopsutil %d: differ by more than %v", probe.usage.residentSize, memory.RSS, limit)
	}

	times, err := handle.TimesWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil times: %v", err)
	}
	rawCPU := float64(probe.usage.userTime+probe.usage.systemTime) / 1e9
	wantCPU := times.User + times.System
	if rawCPU > wantCPU+0.05 || wantCPU-rawCPU > 0.25 {
		t.Errorf("CPU time %.6f s, gopsutil %.6f s: want the same cumulative counter", rawCPU, wantCPU)
	}

	threads, err := handle.NumThreadsWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil threads: %v", err)
	}
	if diff := probe.task.threadnum - threads; diff < -2 || diff > 2 {
		t.Errorf("threads = %d, gopsutil %d", probe.task.threadnum, threads)
	}

	counters, err := handle.IOCountersWithContext(ctx)
	if err == nil && counters != nil {
		if counters.DiskReadBytes < probe.usage.diskBytesRead || counters.DiskWriteBytes < probe.usage.diskBytesWritten {
			t.Errorf("disk %d/%d, gopsutil %d/%d: cumulative counters cannot shrink",
				probe.usage.diskBytesRead, probe.usage.diskBytesWritten,
				counters.DiskReadBytes, counters.DiskWriteBytes)
		}
	}
}

func max64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

// TestDarwinArgsRecordMatchesGopsutil checks the one-read argument record
// against the two calls it replaced: the same executable path the scan used
// to read, and the same command line, empty arguments included.
func TestDarwinArgsRecordMatchesGopsutil(t *testing.T) {
	ctx := context.Background()
	pid := int32(os.Getpid())
	lib, err := loadProcInfoLib()
	if err != nil {
		t.Fatalf("load libproc: %v", err)
	}
	var probe procInfoProbe
	executable, argv, err := probe.procArgs(lib, pid)
	if err != nil {
		t.Fatalf("kern.procargs2: %v", err)
	}

	handle, err := gprocess.NewProcessWithContext(ctx, pid)
	if err != nil {
		t.Fatalf("open current process: %v", err)
	}
	wantExecutable, err := handle.ExeWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil executable: %v", err)
	}
	// The record keeps the path the program was launched with, and the path
	// call resolves the file itself: on this machine /var is a symlink into
	// /private/var, so the two spellings can name the same executable.
	gotResolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatalf("resolve %q: %v", executable, err)
	}
	wantResolved, err := filepath.EvalSymlinks(wantExecutable)
	if err != nil {
		t.Fatalf("resolve %q: %v", wantExecutable, err)
	}
	if gotResolved != wantResolved {
		t.Errorf("executable = %q, want %q", executable, wantExecutable)
	}
	wantCmdline, err := handle.CmdlineWithContext(ctx)
	if err != nil {
		t.Fatalf("gopsutil command line: %v", err)
	}
	if got := strings.Join(argv, " "); got != wantCmdline {
		t.Errorf("command line = %q, want %q", got, wantCmdline)
	}
}

func TestParseProcArgsReadsPathArgumentsAndStopsAtTheEnvironment(t *testing.T) {
	record := func(nargs uint32, parts ...string) []byte {
		buffer := binary.LittleEndian.AppendUint32(nil, nargs)
		return append(buffer, []byte(strings.Join(parts, "\x00")+"\x00")...)
	}
	// The path is padded with NULs, an empty argument is kept, and the
	// environment after the arguments is not read.
	buffer := record(3, "/bin/echo", "", "echo", "", "hi", "PATH=/bin")
	executable, argv, err := parseProcArgs(buffer)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if executable != "/bin/echo" {
		t.Errorf("executable = %q", executable)
	}
	if want := []string{"echo", "", "hi"}; strings.Join(argv, "|") != strings.Join(want, "|") {
		t.Errorf("argv = %q, want %q", argv, want)
	}

	if _, _, err := parseProcArgs([]byte{1, 0, 0}); err == nil {
		t.Error("a record shorter than its count parsed")
	}
	if _, _, err := parseProcArgs([]byte{0, 0, 0, 0, 'n', 'o'}); err == nil {
		t.Error("a record without a path parsed")
	}
	if _, argv, err := parseProcArgs(record(0, "/bin/true")); err != nil || len(argv) != 0 {
		t.Errorf("argv = %q, %v; want none", argv, err)
	}
}

func TestCommNameAndStateReadFromTheKernelRecord(t *testing.T) {
	if name := commName([17]byte{'s', 's', 'h', 0}); name != "ssh" {
		t.Errorf("commName = %q, want ssh", name)
	}
	long := [17]byte{}
	for i := range long {
		long[i] = 'x'
	}
	if name := commName(long); name != "xxxxxxxxxxxxxxxxx" {
		t.Errorf("commName = %q, want the full 17 bytes", name)
	}

	for state, want := range map[int8]string{0: "", 1: "sleep", 2: "running", 3: "sleep", 4: "stop", 5: "zombie"} {
		if got := darwinStateName(state); got != want {
			t.Errorf("darwinStateName(%d) = %q, want %q", state, got, want)
		}
	}
}
