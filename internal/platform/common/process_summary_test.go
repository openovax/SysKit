package common

import (
	"context"
	"errors"
	"testing"

	gprocess "github.com/shirou/gopsutil/v4/process"

	"github.com/openovax/syskit/internal/domain"
)

// TestSummaryLeavesTheDetailFieldsToTheFullList pins the split: a summary
// row carries what a ranking reads, and the command line, parent, user,
// thread count and status - a call each per process - stay empty.
func TestSummaryLeavesTheDetailFieldsToTheFullList(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{1},
		handles: map[int32]processHandle{
			1: &fakeProcess{
				pid: 1, name: "worker", executable: "/usr/bin/worker",
				cmdline: "worker --serve", ppid: 7, username: "alice", rss: 100,
				ioCounters: &gprocess.IOCountersStat{DiskReadBytes: 4096, DiskWriteBytes: 8192},
			},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	summaries, err := provider.ListProcessSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListProcessSummaries error = %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %#v, want one row", summaries)
	}
	summary := summaries[0]
	if summary.Name != "worker" || summary.Executable != "/usr/bin/worker" ||
		summary.MemoryRSS != 100 || summary.CPUTimeSeconds != 3.75 ||
		summary.DiskReadBytes != 4096 || summary.DiskWriteBytes != 8192 ||
		summary.StartTime.IsZero() {
		t.Fatalf("summary lost a field a ranking reads: %#v", summary)
	}
	if summary.Cmdline != "" || summary.PPID != 0 || summary.Username != "" ||
		summary.Threads != 0 || summary.Status != "" {
		t.Fatalf("summary read a detail field: %#v", summary)
	}

	full, err := provider.ListProcesses(context.Background())
	if err != nil {
		t.Fatalf("ListProcesses error = %v", err)
	}
	if len(full) != 1 {
		t.Fatalf("processes = %#v, want one row", full)
	}
	// The state is not asserted by value: on macOS the full path answers it
	// from the shared `ps` table when that is fresher, whatever the fake
	// handle reports.
	if got := full[0]; got.Cmdline != "worker --serve" || got.PPID != 7 ||
		got.Username != "alice" || got.Threads != 1 || got.Status == "" {
		t.Fatalf("full list lost a detail field: %#v", got)
	}
}

// fakeBulkSource stands in for a platform that reads every process in fewer
// calls, and records which detail the provider asked for.
type fakeBulkSource struct {
	fakeProcessSource
	calls  int
	detail processDetail
}

func (s *fakeBulkSource) ListProcesses(_ context.Context, detail processDetail) ([]domain.Process, error) {
	s.calls++
	s.detail = detail
	return []domain.Process{{PID: 1, Name: "bulk"}}, nil
}

// TestBulkSourceReceivesTheDetailTheCallerAskedFor checks that a summary
// request reaches a source with a bulk read without falling back to the
// one-process-at-a-time path, which this source would fail.
func TestBulkSourceReceivesTheDetailTheCallerAskedFor(t *testing.T) {
	source := &fakeBulkSource{fakeProcessSource: fakeProcessSource{pidsErr: errors.New("generic path used")}}
	provider := &ProcessProvider{source: source, workers: 1}

	summaries, err := provider.ListProcessSummaries(context.Background())
	if err != nil {
		t.Fatalf("ListProcessSummaries error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Name != "bulk" {
		t.Fatalf("summaries = %#v, want the bulk source's row", summaries)
	}
	if source.detail != detailSummary {
		t.Fatalf("detail = %v, want detailSummary", source.detail)
	}
	if _, err := provider.ListProcesses(context.Background()); err != nil {
		t.Fatalf("ListProcesses error = %v", err)
	}
	if source.detail != detailFull {
		t.Fatalf("detail = %v, want detailFull", source.detail)
	}
	if _, err := provider.ListProcessTable(context.Background()); err != nil {
		t.Fatalf("ListProcessTable error = %v", err)
	}
	if source.detail != detailTable {
		t.Fatalf("detail = %v, want detailTable", source.detail)
	}
}

// TestTableScanKeepsTheColumnsAndSkipsTheCardFields pins the middle read:
// the table's columns - parent, user, state and the counters - are read,
// while the command line and the thread count, which only the details card
// and the confirmation show, are not.
func TestTableScanKeepsTheColumnsAndSkipsTheCardFields(t *testing.T) {
	source := &fakeProcessSource{
		pids: []int32{1},
		handles: map[int32]processHandle{
			1: &fakeProcess{
				pid: 1, name: "worker", executable: "/usr/bin/worker",
				cmdline: "worker --serve", ppid: 7, username: "alice",
				rss: 100, threads: 4,
			},
		},
		totalMemory: 1000,
	}
	provider := &ProcessProvider{source: source, workers: 1}

	rows, err := provider.ListProcessTable(context.Background())
	if err != nil {
		t.Fatalf("ListProcessTable error = %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %#v, want one row", rows)
	}
	row := rows[0]
	if row.Cmdline != "" || row.Threads != 0 {
		t.Errorf("table row read a card field: cmdline %q, threads %d", row.Cmdline, row.Threads)
	}
	if row.PPID != 7 || row.Username != "alice" || row.Status == "" || row.MemoryRSS != 100 {
		t.Errorf("table row lost a column: %#v", row)
	}
}
