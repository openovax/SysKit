//go:build windows

package common

import (
	"context"
	"os"
	"testing"
)

// One snapshot must name every process it lists, and with the snapshot's
// parent. gopsutil names a process by opening its executable, which the
// system refuses for a protected one, so a row read that way names it
// "pid-N"; and it answers the parent with a full table enumeration per
// process, which is most of a scan's cost. The table built here has to agree
// with the one snapshot on both fields for every process the snapshot named.
func TestWindowsSnapshotNamesEveryProcess(t *testing.T) {
	entries, err := snapshotProcesses()
	if err != nil {
		t.Fatalf("snapshotProcesses error = %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("snapshot listed no processes")
	}

	processes, err := NewProcessProvider().ListProcessTable(context.Background())
	if err != nil {
		t.Fatalf("ListProcessTable error = %v", err)
	}
	byPID := make(map[int32]int, len(processes))
	for i, process := range processes {
		byPID[process.PID] = i
	}
	// A process that exited between this snapshot and the scan's own is gone
	// from the table, which is correct; only the ones still there are compared.
	expected, matched := 0, 0
	for pid, entry := range entries {
		if pid <= 0 {
			continue
		}
		expected++
		index, ok := byPID[pid]
		if !ok {
			continue
		}
		matched++
		process := processes[index]
		if process.PPID != entry.ppid {
			t.Errorf("process %d ppid = %d, want %d from the snapshot", pid, process.PPID, entry.ppid)
		}
		if entry.name != "" && process.Name != entry.name {
			t.Errorf("process %d name = %q, want %q from the snapshot", pid, process.Name, entry.name)
		}
	}
	if matched*2 < expected {
		t.Errorf("only %d of %d snapshotted processes made it into the table", matched, expected)
	}
}

// And the thread table must cover this process: it is running, and it has at
// least one thread. A layout that did not match the platform would read a
// different ID out of the table and lose the entry.
func TestWindowsQueryProcessStatesCoversThisProcess(t *testing.T) {
	states, err := queryProcessStates()
	if err != nil {
		t.Fatalf("queryProcessStates error = %v", err)
	}
	if len(states) == 0 {
		t.Fatal("the thread table listed no processes")
	}
	self, ok := states[int32(os.Getpid())]
	if !ok {
		t.Fatal("the test process is missing from the thread table")
	}
	if self.suspended {
		t.Error("the test process is reported suspended")
	}
	if self.threads < 1 {
		t.Errorf("test process threads = %d, want at least one", self.threads)
	}
}
