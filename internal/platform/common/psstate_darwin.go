//go:build darwin

package common

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Reading every process's state in one call.
//
// gopsutil's StatusWithContext starts `ps` once per process on macOS: measured
// here at 3.8 ms a call against 4 µs for the other fields, which made a scan of
// 553 processes take nine tenths of a second and made live data impossible.
// One `ps` for the whole machine answers the same question in about ten
// milliseconds.
//
// The table is read once per scan and shared by every worker. A failure is not
// fatal: a process whose state could not be read simply has none, exactly as
// before, and the scan is not marked partial for it.

// psStates is the state of every process, by PID, as read by one `ps`.
type psStates struct {
	mu     sync.RWMutex
	byPID  map[int32]string
	readAt time.Time
}

// psStateTTL is how long one reading serves. A scan reads it once, and a page
// that refreshes once a second asks again; within a scan the table cannot
// change in a way that matters to a table of numbers.
const psStateTTL = 250 * time.Millisecond

var stateTable psStates

// processState returns the reported state of a process, from the shared table.
func processState(ctx context.Context, pid int32) ([]string, bool) {
	state, ok := stateTable.lookup(ctx, pid)
	if !ok {
		return nil, false
	}
	return []string{state}, true
}

// lookup answers from the table, reading it when it is old or empty.
func (s *psStates) lookup(ctx context.Context, pid int32) (string, bool) {
	s.mu.RLock()
	fresh := time.Since(s.readAt) < psStateTTL
	state, ok := s.byPID[pid]
	s.mu.RUnlock()
	if fresh && ok {
		return state, true
	}

	s.refresh(ctx)

	s.mu.RLock()
	defer s.mu.RUnlock()
	state, ok = s.byPID[pid]
	return state, ok
}

// refresh reads the whole table.
func (s *psStates) refresh(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Another worker may have refreshed while this one waited. A reading
	// that failed still counts as one: retrying it for every process in the
	// scan would start one ps per process, the cost this table exists to
	// avoid.
	if time.Since(s.readAt) < psStateTTL {
		return
	}

	output, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,state=").Output()
	if err != nil {
		// Keep what the last reading had rather than emptying the column for
		// every process because one call failed.
		s.readAt = time.Now()
		return
	}

	table := make(map[int32]string, 512)
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.ParseInt(fields[0], 10, 32)
		if err != nil || pid <= 0 {
			continue
		}
		table[int32(pid)] = normalizePSState(fields[1])
	}
	s.byPID = table
	s.readAt = time.Now()
}

// normalizePSState turns ps's state letters into the words the rest of the app
// speaks, so that a state reads the same whichever collector produced it.
//
// ps prints one letter and may append flags, as "Ss" for a sleeping session
// leader or "R+" for a running process in the foreground.
func normalizePSState(state string) string {
	if state == "" {
		return ""
	}
	switch state[0] {
	case 'R':
		return "running"
	case 'S', 'I':
		return "sleep"
	case 'T':
		return "stop"
	case 'Z':
		return "zombie"
	case 'U':
		return "wait"
	default:
		return strings.ToLower(state)
	}
}
