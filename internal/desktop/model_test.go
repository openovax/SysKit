package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"syskit/internal/domain"
)

func testProcesses() []domain.Process {
	return []domain.Process{
		{PID: 10, Name: "node", Username: "dev", MemoryRSS: 100, CPUPercent: 1.5},
		{PID: 20, Name: "chrome", Username: "dev", MemoryRSS: 300, CPUPercent: 0.5},
		{PID: 30, Name: "postgres", Username: "postgres", MemoryRSS: 200, CPUPercent: 2.5},
	}
}

func loadedProcesses(t *testing.T, processes []domain.Process) *Model {
	t.Helper()
	model := NewModel()
	model.Apply(ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Data:        processes,
			CollectedAt: time.Unix(1_700_000_000, 0),
			Complete:    true,
		},
	})
	return model
}

func processNames(rows []ProcessRow) []string {
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Process.Name
	}
	return names
}

func TestApplyMarksSectionReadyWithProvenance(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	section := model.Processes()
	if section.State != StateReady {
		t.Errorf("state %q, want %q", section.State, StateReady)
	}
	if !section.Loaded || !section.Complete {
		t.Errorf("loaded %v complete %v, want true true", section.Loaded, section.Complete)
	}
	if got := len(section.Rows); got != 3 {
		t.Errorf("%d rows, want 3", got)
	}
	if want := time.Unix(1_700_000_000, 0); !section.CollectedAt.Equal(want) {
		t.Errorf("collected at %v, want %v", section.CollectedAt, want)
	}
}

func TestSectionKeepsRowsWhileLoadingAndAfterFailure(t *testing.T) {
	model := loadedProcesses(t, testProcesses())

	// A section that already holds rows stays ready while it collects
	// again: flipping to "loading" cleared the table on every refresh,
	// which read as the page reloading whenever anything moved.
	model.Apply(StartedEvent{What: KindProcesses, Gen: 2})
	section := model.Processes()
	if section.State != StateReady {
		t.Errorf("state %q while refreshing rows it already had, want ready", section.State)
	}
	if !section.Refreshing {
		t.Error("the section does not report that it is refreshing")
	}
	if len(section.Rows) != 3 {
		t.Errorf("%d rows while refreshing, want the 3 kept", len(section.Rows))
	}

	failure := errors.New("access denied")
	model.Apply(FailedEvent{What: KindProcesses, Gen: 2, Err: failure})
	section = model.Processes()
	if section.State != StateFailed {
		t.Errorf("state %q, want %q", section.State, StateFailed)
	}
	if section.Err != failure.Error() {
		t.Errorf("error %q, want %q", section.Err, failure.Error())
	}
	if len(section.Rows) != 3 {
		t.Errorf("%d rows after a failure, want the 3 stale ones", len(section.Rows))
	}
}

func TestCancelledIsNotAFailure(t *testing.T) {
	model := NewModel()
	model.Apply(CancelledEvent{What: KindPorts, Gen: 1})
	section := model.Ports()
	if section.State != StateCancelled {
		t.Errorf("state %q, want %q", section.State, StateCancelled)
	}
	if section.Err != "" {
		t.Errorf("error %q, want none", section.Err)
	}
}

func TestSearchFiltersEveryPageWithoutCollecting(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.Apply(PortsLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Port]{
		Data: []domain.Port{{Protocol: "tcp", LocalPort: 3000, PID: 10, Process: "node"}},
	}})

	model.SetSearch("nginx")
	if rows := model.ProcessRows(); len(rows) != 0 {
		t.Errorf("%d process rows for a search matching nothing, want 0", len(rows))
	}
	if rows := model.PortRows(); len(rows) != 0 {
		t.Errorf("%d port rows for a search matching nothing, want 0", len(rows))
	}

	// One search box serves every page: the same text matches a process
	// and the port it listens on.
	model.SetSearch("node")
	if got, want := processNames(model.ProcessRows()), []string{"node"}; !equalStrings(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	if rows := model.PortRows(); len(rows) != 1 {
		t.Errorf("%d port rows after searching node, want the port it listens on", len(rows))
	}

	// Searching is a filter over what is held: no collection started, so
	// every row is still there once the box is cleared.
	model.SetSearch("")
	if len(model.ProcessRows()) != 3 || len(model.PortRows()) != 1 {
		t.Errorf("rows after clearing the search: %d processes, %d ports", len(model.ProcessRows()), len(model.PortRows()))
	}
}

func TestSearchMatchesAnyTermAcrossFields(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.SetSearch("dev 20")
	rows := model.ProcessRows()
	if len(rows) != 1 || rows[0].Process.Name != "chrome" {
		t.Fatalf("rows %q, want [chrome]", processNames(rows))
	}
	model.SetSearch("postgres")
	if rows := model.ProcessRows(); len(rows) != 1 || rows[0].Process.PID != 30 {
		t.Errorf("rows %q, want the process whose user is postgres", processNames(rows))
	}
}

func TestSelectionFollowsItsItemAcrossReorderAndSearch(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.SelectProcess("20")
	if _, ok := model.SelectedProcess(); !ok {
		t.Fatal("the chosen process is not among the rows")
	}

	// A refresh reports the same processes in another order.
	reordered := []domain.Process{
		{PID: 30, Name: "postgres"},
		{PID: 20, Name: "chrome"},
		{PID: 10, Name: "node"},
	}
	model.Apply(ProcessesLoadedEvent{Gen: 2, Result: domain.Result[[]domain.Process]{Data: reordered, Complete: true}})
	selected, ok := model.SelectedProcess()
	if !ok {
		t.Fatal("the choice was lost when the rows were reordered")
	}
	if selected.Process.PID != 20 {
		t.Errorf("chose PID %d, want 20", selected.Process.PID)
	}

	// A search that still shows the item keeps it.
	model.Apply(ProcessesLoadedEvent{Gen: 3, Result: domain.Result[[]domain.Process]{Data: testProcesses(), Complete: true}})
	model.SetSearch("chrome")
	if selected, ok := model.SelectedProcess(); !ok || selected.Process.PID != 20 {
		t.Errorf("choice after a search: %v %v, want PID 20", selected.Process.PID, ok)
	}
}

func TestSelectionClearsWhenItsItemIsGone(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.SelectProcess("20")
	model.Apply(ProcessesLoadedEvent{Gen: 2, Result: domain.Result[[]domain.Process]{
		Data: []domain.Process{{PID: 10, Name: "node"}},
	}})
	if identity := model.SelectedProcessIdentity(); identity != "" {
		t.Errorf("selection %q survived its process, want none", identity)
	}
	if _, ok := model.SelectedProcess(); ok {
		t.Error("a process that no longer exists is still selected")
	}
}

func TestDuplicateEntriesGetDistinctTableKeys(t *testing.T) {
	model := NewModel()
	duplicate := domain.Port{Protocol: "udp", LocalAddr: "0.0.0.0", LocalPort: 5353, PID: 85}
	model.Apply(PortsLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Port]{Data: []domain.Port{duplicate, duplicate}}})

	rows := model.PortRows()
	if len(rows) != 2 {
		t.Fatalf("%d rows, want 2", len(rows))
	}
	if rows[0].Key == rows[1].Key {
		t.Errorf("both rows have key %q, which a table cannot tell apart", rows[0].Key)
	}
	if rows[0].Identity != rows[1].Identity {
		t.Errorf("identities %q and %q differ, want one item", rows[0].Identity, rows[1].Identity)
	}
}

func TestSortingTogglesDirectionAndKeepsRows(t *testing.T) {
	model := loadedProcesses(t, testProcesses())

	model.SortProcesses("memory")
	if got, want := processNames(model.ProcessRows()), []string{"node", "postgres", "chrome"}; !equalStrings(got, want) {
		t.Errorf("ascending by memory: %q, want %q", got, want)
	}
	model.SortProcesses("memory")
	if got, want := processNames(model.ProcessRows()), []string{"chrome", "postgres", "node"}; !equalStrings(got, want) {
		t.Errorf("descending by memory: %q, want %q", got, want)
	}
	model.SortProcesses("pid")
	if got, want := processNames(model.ProcessRows()), []string{"node", "chrome", "postgres"}; !equalStrings(got, want) {
		t.Errorf("by PID after another column: %q, want %q", got, want)
	}
	if order := model.ProcessSort(); order.Column != "pid" || order.Descending {
		t.Errorf("order %+v, want pid ascending", order)
	}
}

func TestUnknownSortColumnKeepsCollectedOrder(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.mu.Lock()
	model.processSort = SortOrder{Column: "nonsense"}
	model.mu.Unlock()
	if got, want := processNames(model.ProcessRows()), []string{"node", "chrome", "postgres"}; !equalStrings(got, want) {
		t.Errorf("%q, want the collected order %q", got, want)
	}
}

func TestAutoRefreshIsOffAndBoundedByAFloor(t *testing.T) {
	model := NewModel()
	if on, interval := model.AutoRefresh(); on || interval != DefaultRefreshInterval {
		t.Errorf("auto-refresh %v every %v, want off every %v", on, interval, DefaultRefreshInterval)
	}
	model.SetRefreshInterval(time.Nanosecond)
	if _, interval := model.AutoRefresh(); interval != MinRefreshInterval {
		t.Errorf("interval %v, want the floor %v", interval, MinRefreshInterval)
	}
	model.SetAutoRefresh(true)
	if on, _ := model.AutoRefresh(); !on {
		t.Error("auto-refresh did not turn on")
	}
}

func TestTabIDsRoundTrip(t *testing.T) {
	for tab := TabOverview; tab <= TabSettings; tab++ {
		got, ok := TabFromID(tab.ID())
		if !ok || got != tab {
			t.Errorf("%q round trip: got %v %v, want %v", tab.ID(), got, ok, tab)
		}
		if tab.Title() == "" {
			t.Errorf("%v has no title", tab)
		}
	}
	if _, ok := TabFromID("nonsense"); ok {
		t.Error("an unknown tab ID was accepted")
	}
	if got := Tab(99).ID(); got != TabIDs[TabOverview] {
		t.Errorf("out-of-range tab ID %q, want the default", got)
	}
}

func TestOverviewSectionKeepsItsSummaryOnFailure(t *testing.T) {
	model := NewModel()
	model.Apply(OverviewLoadedEvent{Gen: 1, Result: domain.Result[domain.Overview]{
		Data:     domain.Overview{Processes: 42, TCPPorts: 7},
		Complete: true,
	}})
	model.Apply(FailedEvent{What: KindOverview, Gen: 2, Err: context.DeadlineExceeded})

	section := model.Overview()
	if section.State != StateFailed {
		t.Errorf("state %q, want failed", section.State)
	}
	if section.Data.Processes != 42 {
		t.Errorf("summary replaced by a failure: %d processes", section.Data.Processes)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestASupersededCollectionIsDropped(t *testing.T) {
	// Publishing is asynchronous, so an older collection can arrive after
	// the one that replaced it. Applying it would put older rows on screen
	// as the current answer, which is worse than showing the new ones late.
	model := NewModel()
	model.Apply(StartedEvent{What: KindProcesses, Gen: 1})
	model.Apply(StartedEvent{What: KindProcesses, Gen: 2})

	// The newer answer lands first.
	model.Apply(ProcessesLoadedEvent{Gen: 2, Result: domain.Result[[]domain.Process]{
		Complete: true,
		Data:     []domain.Process{{PID: 20, Name: "new"}},
	}})
	// Then the older one, from the collection that was superseded.
	model.Apply(ProcessesLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Process]{
		Complete: true,
		Data:     []domain.Process{{PID: 10, Name: "old"}},
	}})

	rows := model.ProcessRows()
	if len(rows) != 1 || rows[0].Process.Name != "new" {
		t.Fatalf("rows %v, want the newer collection's row", rows)
	}
}
