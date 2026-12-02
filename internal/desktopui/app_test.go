package desktopui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// The view is tested headless, as MyGo's own widgets are: the tester
// builds real frames, clicks labels and types keys, so an assertion about
// text on screen is an assertion about what a person would read.

type fakeSystem struct {
	mu sync.Mutex

	processes []domain.Process
	ports     []domain.Port
	files     []domain.FileOwner
	handles   []domain.Handle
	overview  domain.Overview

	processCalls int
	tableCalls   int
	summaryCalls int
	portCalls    int
	fileCalls    int
	handleCalls  int
	lastFilePath string
	lastFilePID  int32
	lastHandleID int32

	terminateCalls int
	terminatedPID  int32
	terminateErr   error
	signalled      []domain.TerminationKind

	released   []releaseCall
	releaseErr error

	hostsData []byte
	hostsErr  error
}

// releaseCall is one CloseFileHandle the fake recorded.
type releaseCall struct {
	pid    int32
	handle uint64
	path   string
}

func (s *fakeSystem) ListProcesses(context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processCalls++
	return append([]domain.Process(nil), s.processes...), nil
}

// ListProcessTable is the process page's periodic read: the columns'
// fields, without the command line and thread count a details card shows.
func (s *fakeSystem) ListProcessTable(context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tableCalls++
	return append([]domain.Process(nil), s.processes...), nil
}

// ListProcessSummaries is the ranking-fields read the real system offers:
// the ports page's tree collects through it.
func (s *fakeSystem) ListProcessSummaries(context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summaryCalls++
	return append([]domain.Process(nil), s.processes...), nil
}

func (s *fakeSystem) GetProcess(_ context.Context, pid int32) (*domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, process := range s.processes {
		if process.PID == pid {
			copied := process
			return &copied, nil
		}
	}
	return nil, domain.ErrProcessNotFound
}

func (s *fakeSystem) KillProcess(context.Context, int32) error { return domain.ErrUnsupported }

func (s *fakeSystem) HostsPath() string { return `C:\Windows\System32\drivers\etc\hosts` }

func (s *fakeSystem) ReadHosts(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.hostsData...), s.hostsErr
}

func (s *fakeSystem) TerminateProcess(_ context.Context, pid int32, kind domain.TerminationKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminateCalls++
	s.terminatedPID = pid
	if s.terminateErr != nil {
		return s.terminateErr
	}
	s.signalled = append(s.signalled, kind)
	return nil
}

func (s *fakeSystem) ListPorts(context.Context) ([]domain.Port, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.portCalls++
	return append([]domain.Port(nil), s.ports...), nil
}

func (s *fakeSystem) ListConnections(context.Context) ([]domain.Connection, error) {
	return []domain.Connection{{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 5555, RemoteAddr: "10.0.0.1", RemotePort: 443, State: "ESTABLISHED", PID: 10}}, nil
}

func (s *fakeSystem) FindFileOwners(_ context.Context, path string) ([]domain.FileOwner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileCalls++
	s.lastFilePath = path
	return append([]domain.FileOwner(nil), s.files...), nil
}

// CloseFileHandle makes the fake a platform the Files page offers a release
// on, and records what a confirmation asked it to close.
func (s *fakeSystem) CloseFileHandle(_ context.Context, pid int32, handle uint64, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, releaseCall{pid: pid, handle: handle, path: path})
	return s.releaseErr
}

func (s *fakeSystem) FindProcessFiles(_ context.Context, pid int32) ([]domain.FileOwner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileCalls++
	s.lastFilePID = pid
	return append([]domain.FileOwner(nil), s.files...), nil
}

func (s *fakeSystem) ListProcessHandles(_ context.Context, pid int32) ([]domain.Handle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handleCalls++
	s.lastHandleID = pid
	return append([]domain.Handle(nil), s.handles...), nil
}

// The counters the tests read while a collection may still be running.

func (s *fakeSystem) portScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.portCalls
}

// processScanCount is every read of the process list, whichever fields it
// asked for: what a test that only cares that the page collected reads.
func (s *fakeSystem) processScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processCalls + s.tableCalls
}

// fullProcessScanCount is the reads that carry command lines.
func (s *fakeSystem) fullProcessScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processCalls
}

func (s *fakeSystem) tableScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tableCalls
}

func (s *fakeSystem) summaryScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summaryCalls
}

func (s *fakeSystem) fileScan() (pid int32, path string, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastFilePID, s.lastFilePath, s.fileCalls
}

func (s *fakeSystem) handleScan() (pid int32, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastHandleID, s.handleCalls
}

var _ ports.System = (*fakeSystem)(nil)

func testSystem() *fakeSystem {
	return &fakeSystem{
		processes: []domain.Process{
			{PID: 10, Name: "node", Username: "dev", MemoryRSS: 200 << 20, CPUPercent: 3.5, Status: "running"},
			{PID: 20, Name: "postgres", Username: "postgres", MemoryRSS: 100 << 20, Status: "sleeping"},
		},
		ports: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 5432, State: "LISTEN", PID: 20, Process: "postgres"},
		},
		files: []domain.FileOwner{
			{PID: 20, Process: "postgres", Path: "/var/lib/postgres/data", FD: "12", Access: "read-write"},
		},
		handles: []domain.Handle{
			{PID: 10, Process: "node", Type: "file", HandleID: "7", Name: "/tmp/log"},
		},
	}
}

// harness is a view, its fake system and the headless window.
type harness struct {
	app    *App
	model  *desktop.Model
	system *fakeSystem
	tester *ui.Tester
	mu     sync.Mutex
	done   chan struct{}
	// copied is what the copy buttons put on the pasteboard.
	copied []string
}

// newHarness builds a view over a fake system. The controller publishes
// into a queue that the test drains on the UI thread, which is what the
// window does: events arrive from goroutines and are applied by Update.
func newHarness(t *testing.T, configure func(*harness)) *harness {
	t.Helper()
	system := testSystem()
	h := &harness{
		model:  desktop.NewModel(),
		system: system,
		done:   make(chan struct{}),
	}
	h.app = New(h.model, nil, config.Store{})
	// The pasteboard belongs to the system and is written on the main
	// thread; a headless test has no main loop to write on, so the value is
	// kept here instead and the buttons can be pressed.
	h.app.Clipboard = func(value string) {
		h.mu.Lock()
		h.copied = append(h.copied, value)
		h.mu.Unlock()
	}
	// The app's terminator judges ownership against a fixed user, so the
	// tests speak about this user's processes whatever account runs them.
	container := app.NewContainerWithSystem(system)
	container.Terminator.SetCurrentUserForTest("dev")
	container.Files.SetCurrentUserForTest("dev")
	h.app.Controller = desktop.NewController(container, func(event desktop.Event) {
		h.mu.Lock()
		h.app.Model.Apply(event)
		h.mu.Unlock()
	})
	// Tests apply events through the model directly, so the app's own
	// publisher does nothing: there is no window to update.
	h.app.Window = nil
	if configure != nil {
		configure(h)
	}
	h.tester = ui.NewTester(h.app.View, 1280, 800)
	return h
}

// settle gives the collections in flight time to finish, applying their
// events, and draws the frame that shows them.
func (h *harness) settle(t *testing.T) {
	t.Helper()
	// A frame first: a click's request runs after the frame that saw it, so
	// a collection may not have started yet when this is called. Waiting
	// without it found nothing loading and returned before the work began.
	h.tester.Frame()
	deadline := time.Now().Add(2 * time.Second)
	// A tick's collection starts on the UI thread and its scans run on
	// goroutines, so a busy process may not have scheduled them when the
	// first look finds nothing loading. An idle reading is believed only
	// after it persists across a few turns of the scheduler.
	idle := 0
	for {
		h.mu.Lock()
		loading := false
		for _, state := range []desktop.LoadState{
			h.model.Processes().State, h.model.Ports().State,
			h.model.Connections().State, h.model.Files().State,
			h.model.Handles().State, h.model.Overview().State,
		} {
			if state == desktop.StateLoading {
				loading = true
				break
			}
		}
		h.mu.Unlock()
		if loading {
			idle = 0
		} else {
			idle++
		}
		if idle >= 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("collections did not finish")
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.tester.Frame()
}

func (h *harness) texts() []string { return h.tester.Texts() }

// tick is one live-refresh tick, as the app's own timer sends it: the frame
// first records the window's state, and the collection that follows is
// applied by settle.
func (h *harness) tick(t *testing.T) {
	t.Helper()
	h.tester.Frame()
	h.app.refreshTick()
	h.settle(t)
}

// lastNotice is the message the page raised last.
func lastNotice(a *App) string { return a.lastMessage }

func (h *harness) hasText(want string) bool {
	for _, text := range h.texts() {
		if text == want {
			return true
		}
	}
	return false
}

// clickSSHView chooses one of the SSH page's view switches. Its labels can
// also name a sidebar page, so the radio is found by role, not by text.
func (h *harness) clickSSHView(t *testing.T, label string) {
	t.Helper()
	info, ok := h.tester.AccessByRole(ui.RoleRadio, label)
	if !ok {
		t.Fatalf("no ssh view %q: %v", label, h.texts())
	}
	h.tester.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	h.tester.Frame()
}

func (h *harness) click(t *testing.T, label string) {
	t.Helper()
	if err := h.tester.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts: %v)", label, err, h.texts())
	}
}

func TestOverviewDrawsCountsFromOneCollection(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Refresh()
	h.settle(t)

	for _, want := range []string{"Overview", "Processes", "TCP ports", "Largest resident sets", "node"} {
		if !h.hasText(want) {
			t.Errorf("no %q on the overview: %v", want, h.texts())
		}
	}
	// The overview ranks processes, so it reads the summary fields: a full
	// scan would pay per-process reads whose columns it does not show.
	if got := h.system.summaryScanCount(); got != 1 {
		t.Errorf("%d summary process scans for one overview, want 1", got)
	}
	if got := h.system.processScanCount(); got != 0 {
		t.Errorf("%d full process scans for one overview, want none", got)
	}
}

func TestSidebarSwitchesPagesAndCollectsThatPageOnly(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Refresh()
	h.settle(t)

	h.click(t, "Ports")
	h.app.Refresh()
	h.settle(t)
	// The port page groups by program, so the number is its own column and
	// the program is the folder above it. The groups start folded, so one is
	// opened here before its rows are read.
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()
	if !h.hasText("5432") {
		t.Errorf("no port 5432 on the ports page: %v", h.texts())
	}
	if !h.hasText("postgres") {
		t.Errorf("the port's program is missing: %v", h.texts())
	}

	h.click(t, "Network")
	h.app.Refresh()
	h.settle(t)
	if !h.hasText("ESTABLISHED") {
		t.Errorf("no connection state on the network page: %v", h.texts())
	}
}

func TestTheSidebarListsEveryPageAndOpensTheSSHPage(t *testing.T) {
	h := newHarness(t, nil)
	for i := range desktop.TabIDs {
		title := h.app.pageTitle(desktop.Tab(i))
		if !h.hasText(title) {
			t.Errorf("the sidebar has no item for %q: %v", title, h.texts())
		}
	}

	h.click(t, h.app.pageTitle(desktop.TabSSH))
	h.app.Refresh()
	h.settle(t)
	if tab := h.app.Model.Tab(); tab != desktop.TabSSH {
		t.Errorf("clicking SSH opened %q, want ssh", tab.ID())
	}
}

func TestPortsTreeCollectsSummariesAndTheProcessPageCollectsTheRest(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Ports")
	h.settle(t)

	// The tree names each owner; that needs no command line or user, which
	// a full scan pays a read per process for. The summary is the one the
	// ports collection read to name the rows, so one refresh reads it once.
	if got := h.system.summaryScanCount(); got != 1 {
		t.Errorf("%d summary process scans for one ports collection, want 1", got)
	}
	if got := h.system.processScanCount(); got != 0 {
		t.Errorf("%d full process scans for the port tree, want none", got)
	}
	if !h.hasText("postgres") {
		t.Errorf("the tree does not name the port's owner: %v", h.texts())
	}

	// The process page's columns read fields the summary does not carry, so
	// arriving collects again even though the section holds rows.
	h.click(t, "Processes")
	if !waitForProcessCalls(h, 1, 2*time.Second) {
		t.Fatal("the process page did not collect for its own columns")
	}
	h.settle(t)
	if !h.hasText("node") {
		t.Errorf("the process page shows no rows: %v", h.texts())
	}
}

func TestSearchFiltersTheTableWithoutCollecting(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Processes")
	h.app.Refresh()
	h.settle(t)
	if !h.hasText("node") || !h.hasText("postgres") {
		t.Fatalf("both processes should show: %v", h.texts())
	}

	h.system.mu.Lock()
	before := h.system.processCalls
	h.system.mu.Unlock()

	h.app.Model.SetSearch("node")
	h.tester.Frame()
	if h.hasText("postgres") {
		t.Errorf("postgres still shows after searching node: %v", h.texts())
	}
	if !h.hasText("node") {
		t.Errorf("node does not show after searching it: %v", h.texts())
	}

	h.system.mu.Lock()
	after := h.system.processCalls
	h.system.mu.Unlock()
	if after != before {
		t.Errorf("%d scans for a search, want none: searching filters what is held", after-before)
	}
}

func TestEmptySearchResultSaysWhy(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Processes")
	h.app.Refresh()
	h.settle(t)
	h.app.Model.SetSearch("nothing-like-this")
	h.tester.Frame()
	if !h.hasText("Nothing matches") {
		t.Errorf("no empty state for a search that matches nothing: %v", h.texts())
	}
}

func TestFailedPageShowsItsError(t *testing.T) {
	h := newHarness(t, nil)
	// Move to the page before the collection fails, so that arriving on
	// the page does not start its own successful one.
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.FailedEvent{
		What: desktop.KindProcesses,
		Gen:  1,
		Err:  domain.ErrPermissionDenied,
	})
	h.tester.Frame()
	// The state is a pill named "Failed", with the reason beside it.
	if !h.hasText("Failed") {
		t.Errorf("a failed page does not say so: %v", h.texts())
	}
	if !h.hasText(domain.ErrPermissionDenied.Error()) {
		t.Errorf("a failed page does not name its reason: %v", h.texts())
	}
}

func TestFilePageAsksBeforeItScans(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Files")
	h.tester.Frame()

	h.system.mu.Lock()
	before := h.system.fileCalls
	h.system.mu.Unlock()
	if before != 0 {
		t.Fatalf("%d file scans before a question was asked, want 0", before)
	}
	if !h.hasText("Ask a question") {
		t.Errorf("the Files page does not explain what to do: %v", h.texts())
	}

	// The button does nothing until there is something to ask about.
	if err := h.tester.Click("Find"); err == nil {
		h.tester.Frame()
	}
	h.system.mu.Lock()
	after := h.system.fileCalls
	h.system.mu.Unlock()
	if after != 0 {
		t.Errorf("%d file scans for an empty question, want 0", after)
	}
}

func TestAutoRefreshIsChosenOnTheSettingsPage(t *testing.T) {
	// The switch moved out of the sidebar: a setting that decides whether
	// the machine is scanned belongs with the other settings, not beside
	// the navigation where it is easy to hit by accident.
	h := newHarness(t, nil)
	if on, _ := h.app.Model.AutoRefresh(); on {
		t.Fatal("auto-refresh starts on; it must be a choice")
	}
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()

	if err := h.tester.Click("5 s"); err != nil {
		t.Fatalf("click 5 s: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()
	on, interval := h.app.Model.AutoRefresh()
	if !on {
		t.Error("choosing a period did not turn auto-refresh on")
	}
	if interval.Seconds() != 5 {
		t.Errorf("interval %v, want 5s", interval)
	}

	if err := h.tester.Click("Off"); err != nil {
		t.Fatalf("click Off: %v", err)
	}
	h.tester.Frame()
	if on, _ := h.app.Model.AutoRefresh(); on {
		t.Error("choosing Off did not turn auto-refresh off")
	}
}

func TestTabsKeepTheirWidgetState(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Processes")
	h.app.Refresh()
	h.settle(t)

	// Leave and come back: the page shows what it had, without a scan.
	h.click(t, "Ports")
	h.tester.Frame()
	h.click(t, "Processes")
	h.tester.Frame()
	if !h.hasText("node") {
		t.Errorf("the process table lost its rows on a page switch: %v", h.texts())
	}
}

// hasTextContaining reports whether any text on screen contains want, for
// rows whose label is longer than the exact string a test would assert.
func hasTextContaining(texts []string, want string) bool {
	for _, text := range texts {
		if strings.Contains(text, want) {
			return true
		}
	}
	return false
}

func TestProtectedProcessMetricsReadAsUnknown(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	// macOS reports positional zeros for a process it protects; the table
	// must show that as unknown, not as a measured zero.
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Process]{
		Complete: true,
		Data: []domain.Process{{
			PID: 1, Name: "launchd", Username: "root", Status: "sleep",
			MetricsUnknown: true,
		}},
	}})
	h.tester.Frame()
	if !h.hasText("—") {
		t.Errorf("withheld metrics do not read as unknown: %v", h.texts())
	}
	if h.hasText("0 B") {
		t.Errorf("a withheld memory counter is shown as zero: %v", h.texts())
	}
}
