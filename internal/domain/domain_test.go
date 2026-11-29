package domain

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestProcessJSONOmitsInternalCPUTime(t *testing.T) {
	payload, err := json.Marshal(Process{PID: 42, CPUTimeSeconds: 3.5})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "CPUTimeSeconds") || strings.Contains(string(payload), "cpu_time") {
		t.Fatalf("internal CPU time leaked into JSON: %s", payload)
	}
}

func TestResultJSONContainsCollectionMetadata(t *testing.T) {
	result := Result[[]Port]{
		Data:        []Port{{Protocol: "tcp", LocalPort: 8080}},
		CollectedAt: time.Date(2026, 11, 28, 1, 2, 3, 0, time.UTC),
		Source:      "test",
		Complete:    false,
		Warnings:    []string{"partial"},
	}
	payload, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"data"`, `"collected_at"`, `"source"`, `"complete":false`, `"warnings"`} {
		if !strings.Contains(string(payload), field) {
			t.Fatalf("missing %s in %s", field, payload)
		}
	}
}

func TestSentinelErrorsAreDistinct(t *testing.T) {
	all := []error{ErrPermissionDenied, ErrUnsupported, ErrProcessNotFound, ErrPartialResult}
	for i := range all {
		for j := i + 1; j < len(all); j++ {
			if errors.Is(all[i], all[j]) {
				t.Fatalf("errors %d and %d are not distinct", i, j)
			}
		}
	}
}

func TestHandleNameJSONOmitsEmptyName(t *testing.T) {
	payload, err := json.Marshal(Handle{PID: 7, Process: "demo", Type: "File", HandleID: "4"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), `"name"`) {
		t.Fatalf("empty handle name must be omitted: %s", payload)
	}

	payload, err = json.Marshal(Handle{PID: 7, Process: "demo", Type: "File", Name: "demo.log", HandleID: "4"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"name":"demo.log"`) {
		t.Fatalf("non-empty handle name missing: %s", payload)
	}
}

func TestFileOwnerLockStateJSON(t *testing.T) {
	item := FileOwner{PID: 7, Process: "demo", Path: "/tmp/a", LockState: FileLockStateUnknown}
	data, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `"lock_state":"unknown"`) {
		t.Fatalf("lock state missing: %s", got)
	}
	if strings.Contains(got, `"locked"`) {
		t.Fatalf("legacy boolean leaked: %s", got)
	}
	if FileLockStateUnknown != "unknown" || FileLockStateLocked != "locked" || FileLockStateUnlocked != "unlocked" {
		t.Fatal("unexpected lock state constants")
	}
}
