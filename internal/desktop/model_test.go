package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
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

// The process page draws columns the summary does not collect, so the
// model says which kind of list it holds.
func TestThePortsSummaryMarksTheListAndYieldsToANewerFullRead(t *testing.T) {
	model := NewModel()
	summary := domain.Result[[]domain.Process]{Data: testProcesses()[:1], Complete: true}
	model.Apply(PortsLoadedEvent{
		Gen:          1,
		Result:       domain.Result[[]domain.Port]{Data: []domain.Port{{Protocol: "tcp", LocalPort: 3000}}},
		Processes:    &summary,
		ProcessesGen: 1,
	})
	if !model.ProcessesSummary() {
		t.Error("the list the ports carried is not marked as a summary")
	}
	if got := len(model.Processes().Rows); got != 1 {
		t.Errorf("%d processes from the ports collection, want 1", got)
	}

	model.Apply(ProcessesLoadedEvent{
		Gen:    2,
		Result: domain.Result[[]domain.Process]{Data: testProcesses(), Complete: true},
	})
	if model.ProcessesSummary() {
		t.Error("a full collection still marks the list as a summary")
	}

	// A ports collection that started before the full read answers after it:
	// its summary is older and must not replace the newer list.
	model.Apply(PortsLoadedEvent{
		Gen:          2,
		Result:       domain.Result[[]domain.Port]{Data: []domain.Port{{Protocol: "tcp", LocalPort: 3000}}},
		Processes:    &summary,
		ProcessesGen: 1,
	})
	if model.ProcessesSummary() {
		t.Error("an older summary replaced the newer full list")
	}
	if got := len(model.Processes().Rows); got != len(testProcesses()) {
		t.Errorf("%d processes after an older summary landed, want %d", got, len(testProcesses()))
	}
}

// A ports collection running while the process page is open answers with a
// summary, which carries no owner, parent, state or command line. It is the
// newer answer for the counters and for which processes exist, but it must
// not blank the columns the table was read with.
func TestANewerPortsSummaryKeepsTheFullRowsColumns(t *testing.T) {
	model := loadedProcesses(t, []domain.Process{
		{PID: 10, Name: "node", Username: "dev", Cmdline: "node server.js", PPID: 1, Status: "running", CPUPercent: 1.5},
		{PID: 20, Name: "gone", Username: "dev"},
	})
	summary := domain.Result[[]domain.Process]{
		Data: []domain.Process{
			{PID: 10, Name: "node", CPUPercent: 9.5},
			{PID: 30, Name: "new", CPUPercent: 0.5},
		},
		Complete: true,
	}
	model.Apply(PortsLoadedEvent{
		Gen:          2,
		Result:       domain.Result[[]domain.Port]{Data: []domain.Port{{Protocol: "tcp", LocalPort: 3000}}},
		Processes:    &summary,
		ProcessesGen: 2,
	})

	rows := model.Processes().Rows
	if len(rows) != 2 {
		t.Fatalf("%d rows, want the summary's two", len(rows))
	}
	var node, fresh *domain.Process
	for i := range rows {
		switch rows[i].PID {
		case 10:
			node = &rows[i]
		case 30:
			fresh = &rows[i]
		}
	}
	if node == nil || fresh == nil {
		t.Fatalf("rows = %+v, want PIDs 10 and 30", rows)
	}
	if node.Username != "dev" || node.Cmdline != "node server.js" ||
		node.PPID != 1 || node.Status != "running" {
		t.Errorf("node lost its full row's fields: %+v", node)
	}
	if node.CPUPercent != 9.5 {
		t.Errorf("node CPU = %v, want the summary's newer 9.5", node.CPUPercent)
	}
	if model.ProcessesSummary() {
		t.Error("the merged list is still marked as a summary")
	}
}

// The details card reads fields the periodic table list leaves out, so it
// asks for one process in full; the ask is made once, and the answer lives
// only as long as the list it describes.
func TestAFullReadIsAskedOnceAndDroppedWithItsList(t *testing.T) {
	model := loadedProcesses(t, testProcesses())

	if model.NeedsProcessDetail("") {
		t.Error("an empty identity asked for a read")
	}
	if _, ok := model.ProcessDetail("10"); ok {
		t.Error("a detail was known before one was read")
	}
	if !model.NeedsProcessDetail("10") {
		t.Error("the first frame did not ask for the full read")
	}
	if model.NeedsProcessDetail("10") {
		t.Error("a frame drawn before the answer asked again")
	}

	model.Apply(ProcessDetailLoadedEvent{
		Gen: 1,
		Result: domain.Result[*domain.Process]{Data: &domain.Process{
			PID: 10, Name: "node", Cmdline: "node server.js",
		}},
	})
	full, ok := model.ProcessDetail("10")
	if !ok || full.Cmdline != "node server.js" {
		t.Fatalf("detail = %#v (known %v), want the read process", full, ok)
	}
	if model.NeedsProcessDetail("10") {
		t.Error("a known detail was asked for again")
	}

	// A list answers for the processes it names: a PID reused by another
	// program must not be described by the older read.
	model.Apply(ProcessesLoadedEvent{
		Gen:    2,
		Result: domain.Result[[]domain.Process]{Data: testProcesses()},
	})
	if _, ok := model.ProcessDetail("10"); ok {
		t.Error("a full read survived the list it belonged to")
	}
	if !model.NeedsProcessDetail("10") {
		t.Error("the new list did not allow a fresh read")
	}
}

// A read that lands after the list dropped its row has nobody to describe:
// keeping it would put an old program's details under a row the page no
// longer holds.
func TestALateFullReadIsDropped(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	model.Apply(ProcessesLoadedEvent{
		Gen: 2,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data:     []domain.Process{{PID: 20, Name: "other"}},
		},
	})
	model.Apply(ProcessDetailLoadedEvent{
		Gen: 1,
		Result: domain.Result[*domain.Process]{Data: &domain.Process{
			PID: 10, Name: "node", Cmdline: "node server.js",
		}},
	})
	if _, ok := model.ProcessDetail("10"); ok {
		t.Error("a full read for a row no longer listed was kept")
	}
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

// The network column counts the connections a process owns, and the count
// travels with the list so the table needs no collection of its own.
func TestProcessRowsCarryTheConnectionCount(t *testing.T) {
	model := NewModel()
	model.Apply(ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Data:     testProcesses(),
			Complete: true,
		},
		Connections: map[int32]int{10: 3, 30: 1},
	})

	counts := make(map[string]int)
	for _, row := range model.ProcessRows() {
		if !row.ConnectionsKnown {
			t.Errorf("%s: count unknown, want it from the list", row.Process.Name)
		}
		counts[row.Process.Name] = row.Connections
	}
	if counts["node"] != 3 || counts["chrome"] != 0 || counts["postgres"] != 1 {
		t.Errorf("counts %v, want node 3, chrome 0, postgres 1", counts)
	}

	model.SortProcesses("connections")
	if got, want := processNames(model.ProcessRows()), []string{"chrome", "postgres", "node"}; !equalStrings(got, want) {
		t.Errorf("by connections: %q, want %q", got, want)
	}
}

// A list that landed without a connection read must say the count is unknown
// rather than show a zero it never measured.
func TestFailedConnectionReadLeavesTheColumnUnknown(t *testing.T) {
	model := loadedProcesses(t, testProcesses())
	for _, row := range model.ProcessRows() {
		if row.ConnectionsKnown {
			t.Errorf("%s: count known without a connection read", row.Process.Name)
		}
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

func TestTheProcessTableStartsWithTheHeaviestCPUFirst(t *testing.T) {
	model := loadedProcesses(t, []domain.Process{
		{PID: 1, Name: "quiet", CPUPercent: 0.2, MemoryRSS: 10},
		{PID: 2, Name: "busy", CPUPercent: 9, MemoryRSS: 10},
		{PID: 3, Name: "twin", CPUPercent: 0.2, MemoryRSS: 900},
	})
	// A process page is opened to find what is using the machine.
	if got := model.ProcessSort(); got.Column != "cpu" || !got.Descending {
		t.Errorf("default order %+v, want cpu descending", got)
	}
	// Of two processes using as much CPU, the one holding more memory is
	// heavier.
	if got, want := processNames(model.ProcessRows()), []string{"busy", "twin", "quiet"}; !equalStrings(got, want) {
		t.Errorf("default rows %q, want %q", got, want)
	}

	// The first click on the CPU header reverses the default; it does not
	// ask for the order already shown.
	model.SortProcesses("cpu")
	if got := model.ProcessSort(); got.Column != "cpu" || got.Descending {
		t.Errorf("after one click %+v, want cpu ascending", got)
	}
	if got, want := processNames(model.ProcessRows()), []string{"quiet", "twin", "busy"}; !equalStrings(got, want) {
		t.Errorf("rows after one click %q, want %q", got, want)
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
