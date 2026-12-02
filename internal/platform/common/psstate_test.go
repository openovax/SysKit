//go:build darwin

package common

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Reading the state of every process in one call is what makes live data
// possible: asking per process started a `ps` for each, measured at 3.8 ms a
// call, which made a scan of 553 processes take nine tenths of a second.

func TestTheStateTableAnswersForARealProcess(t *testing.T) {
	// PID 1 always exists on macOS.
	state, ok := processState(context.Background(), 1)
	if !ok {
		t.Fatal("no state for PID 1")
	}
	if len(state) != 1 || state[0] == "" {
		t.Fatalf("state %v, want one word", state)
	}
}

func TestTheStateTableServesAWholeScanFromOneRead(t *testing.T) {
	// A second reading inside the window must not run ps again.
	stateTable.mu.Lock()
	stateTable.readAt = time.Time{}
	stateTable.byPID = nil
	stateTable.mu.Unlock()

	start := time.Now()
	for _, pid := range []int32{1} {
		processState(context.Background(), pid)
	}
	first := time.Since(start)

	start = time.Now()
	for _, pid := range []int32{1} {
		processState(context.Background(), pid)
	}
	second := time.Since(start)

	if second >= first {
		t.Errorf("the cached read took %v, the first %v: the table is not reused",
			second, first)
	}
}

func TestPSStatesAreNormalisedToTheAppsWords(t *testing.T) {
	tests := map[string]string{
		"R":  "running",
		"R+": "running",
		"S":  "sleep",
		"Ss": "sleep",
		"T":  "stop",
		"Z":  "zombie",
		"U":  "wait",
		"":   "",
	}
	for raw, want := range tests {
		if got := normalizePSState(raw); got != want {
			t.Errorf("normalizePSState(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A ps that fails once is not run again for every process in the scan: the
// failed reading holds the table for the same window a good one does.
func TestAFailedStateReadIsNotRetriedPerProcess(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho x >> \"$SYSKIT_PS_CALLS\"\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SYSKIT_PS_CALLS", calls)

	stateTable.mu.Lock()
	stateTable.readAt = time.Time{}
	stateTable.byPID = nil
	stateTable.mu.Unlock()
	t.Cleanup(func() {
		stateTable.mu.Lock()
		stateTable.readAt = time.Time{}
		stateTable.byPID = nil
		stateTable.mu.Unlock()
	})

	for _, pid := range []int32{1, 2, 3, 4} {
		processState(context.Background(), pid)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatalf("the fake ps did not run: %v", err)
	}
	if got := strings.Count(string(data), "x"); got != 1 {
		t.Fatalf("ps ran %d times for one failed reading, want 1", got)
	}
}
