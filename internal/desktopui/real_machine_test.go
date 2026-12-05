//go:build darwin

package desktopui

// A real-machine drive of the window: the same view and controller the app
// runs, over the real system rather than the fixtures. It is skipped unless
// SYSKIT_REAL=1, because it reads the machine it runs on.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
)

type realHarness struct {
	app    *App
	model  *desktop.Model
	tester *ui.Tester
	mu     sync.Mutex
}

func newRealHarness(t *testing.T) *realHarness {
	t.Helper()
	model := desktop.NewModel()
	view := New(model, nil, config.Store{})
	view.Clipboard = func(string) {}
	h := &realHarness{app: view, model: model}
	view.Controller = desktop.NewController(app.NewContainer(), func(event desktop.Event) {
		h.mu.Lock()
		view.Model.Apply(event)
		h.mu.Unlock()
	})
	view.Window = nil
	model.SetAutoRefresh(false)
	h.tester = ui.NewTester(view.View, 1280, 900)
	return h
}

func (h *realHarness) settle(t *testing.T) {
	t.Helper()
	h.tester.Frame()
	deadline := time.Now().Add(30 * time.Second)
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
		if !loading {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("collections did not finish")
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.tester.Frame()
}

func (h *realHarness) texts() []string { return h.tester.Texts() }

func (h *realHarness) hasText(want string) bool {
	for _, text := range h.texts() {
		if text == want {
			return true
		}
	}
	return false
}

func TestRealMachineDrive(t *testing.T) {
	if os.Getenv("SYSKIT_REAL") == "" {
		t.Skip("set SYSKIT_REAL=1 to read this machine")
	}
	h := newRealHarness(t)

	// --- overview ------------------------------------------------------
	h.app.Model.SetTab(desktop.TabOverview)
	h.app.Refresh()
	h.settle(t)
	overview := h.app.Model.Overview()
	if overview.State != desktop.StateReady || !overview.Loaded {
		t.Fatalf("overview state = %v (err %q)", overview.State, overview.Err)
	}
	if overview.Data.Processes < 10 {
		t.Errorf("only %d processes on the overview", overview.Data.Processes)
	}
	if overview.Data.TCPPorts == 0 {
		t.Errorf("no TCP ports counted: %+v", overview.Data)
	}
	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Overview", "Processes", "TCP ports", "Network"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the overview does not show %q", want)
		}
	}
	t.Logf("overview: %d processes, %d tcp ports, %d udp ports, %d connections",
		overview.Data.Processes, overview.Data.TCPPorts, overview.Data.UDPPorts, overview.Data.TCPConnections)

	// --- processes -----------------------------------------------------
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Refresh()
	h.settle(t)
	processes := h.app.Model.Processes()
	if processes.State != desktop.StateReady || len(processes.Rows) == 0 {
		t.Fatalf("processes state = %v, %d rows (err %q)", processes.State, len(processes.Rows), processes.Err)
	}
	if h.hasText("Failed") || h.hasText("失败") {
		t.Errorf("the processes page reports a failure: %v", h.texts())
	}
	all := len(h.app.Model.ProcessRows())
	t.Logf("processes: %d rows, complete=%v warnings=%v", all, processes.Complete, processes.Warnings)

	// Search filters what is held; it collects nothing. It searches for this
	// test binary, whose name the process table is sure to carry.
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	selfName := strings.TrimSuffix(filepath.Base(selfExe), filepath.Ext(selfExe))
	h.app.Model.SetSearch(selfName)
	h.tester.Frame()
	filtered := h.app.Model.ProcessRows()
	if len(filtered) == 0 || len(filtered) >= all {
		t.Errorf("search %q filtered %d of %d rows", selfName, len(filtered), all)
	}
	for _, row := range filtered {
		haystack := strings.ToLower(row.Process.Name + " " + row.Process.Username + " " +
			row.Process.Executable + " " + row.Process.Cmdline)
		if !strings.Contains(haystack, strings.ToLower(selfName)) {
			t.Errorf("a row with nothing matching survived the search: %+v", row.Process)
		}
	}
	h.app.Model.SetSearch("")
	h.tester.Frame()

	// A header click sorts.
	if err := h.tester.Click("CPU %"); err != nil {
		t.Fatalf("click the CPU header: %v", err)
	}
	h.tester.Frame()
	if got := h.app.Model.ProcessSort(); got.Column != "cpu" {
		t.Errorf("clicking CPU %% sorted by %q", got.Column)
	}
	if err := h.tester.Click("CPU %"); err != nil {
		t.Fatalf("click the CPU header again: %v", err)
	}
	h.tester.Frame()
	if got := h.app.Model.ProcessSort(); !got.Descending {
		t.Errorf("a second click on CPU %% did not reverse the order: %+v", got)
	}

	// Selecting a row shows its details.
	self := strconv.Itoa(os.Getpid())
	h.app.Model.SelectProcess(self)
	h.tester.Frame()
	// The confirmation shows the command line once the full read lands, and
	// grows a line when it does: wait for that read, so the click below is
	// aimed at the dialog as it stays.
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, ok := h.app.Model.ProcessDetail(self); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the full read of process %s did not land", self)
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.tester.Frame()
	exe, _ := os.Executable()
	if !strings.Contains(strings.Join(h.texts(), " "), exe) {
		t.Errorf("the details do not name %q: %v", exe, h.texts())
	}

	// The terminate dialog opens, and cancelling leaves the process alone.
	var selfRow desktop.ProcessRow
	for _, row := range h.app.Model.ProcessRows() {
		if row.Process.PID == int32(os.Getpid()) {
			selfRow = row
			break
		}
	}
	if selfRow.Process.PID == 0 {
		t.Fatalf("this process (%s) is not in the process list", self)
	}
	h.app.openKill(selfRow)
	h.tester.Frame()
	if !h.hasText("Cancel") {
		t.Fatalf("the terminate dialog did not open: %v", h.texts())
	}
	if err := h.tester.Click("Cancel"); err != nil {
		t.Fatalf("cancel the terminate dialog: %v", err)
	}
	h.tester.Frame()

	// --- ports ---------------------------------------------------------
	h.app.Model.SetTab(desktop.TabPorts)
	h.app.Refresh()
	h.settle(t)
	ports := h.app.Model.Ports()
	if ports.State != desktop.StateReady || len(ports.Rows) == 0 {
		t.Fatalf("ports state = %v, %d rows (err %q)", ports.State, len(ports.Rows), ports.Err)
	}
	t.Logf("ports: %d rows", len(ports.Rows))

	// --- network -------------------------------------------------------
	h.app.Model.SetTab(desktop.TabNetwork)
	h.app.Refresh()
	h.settle(t)
	connections := h.app.Model.Connections()
	if connections.State != desktop.StateReady || len(connections.Rows) == 0 {
		t.Fatalf("connections state = %v, %d rows (err %q)", connections.State, len(connections.Rows), connections.Err)
	}
	t.Logf("connections: %d rows", len(connections.Rows))

	// --- files: who owns a file this process holds open ----------------
	heldPath := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(heldPath, []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(heldPath)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()

	h.app.Model.SetTab(desktop.TabFiles)
	h.app.fileMode = fileModeOwners
	query := desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: heldPath}
	h.app.Model.SetFileQuery(query)
	h.app.Controller.RefreshFiles(h.app.ctx, query)
	h.settle(t)
	files := h.app.Model.Files()
	if files.State != desktop.StateReady || len(files.Rows) == 0 {
		t.Fatalf("file owners state = %v, %d rows (err %q)", files.State, len(files.Rows), files.Err)
	}
	found := false
	for _, row := range files.Rows {
		if row.PID == int32(os.Getpid()) {
			found = true
		}
	}
	if !found {
		t.Errorf("the owners of %q do not include this process (%d): %+v", heldPath, os.Getpid(), files.Rows)
	}
	t.Logf("file owners of a held file: %d rows", len(files.Rows))

	// --- handles: this process -----------------------------------------
	h.app.fileMode = fileModeHandle
	h.app.Model.SetHandlePID(self)
	h.app.Controller.RefreshHandles(h.app.ctx, self)
	h.settle(t)
	handles := h.app.Model.Handles()
	if handles.State != desktop.StateReady || len(handles.Rows) == 0 {
		t.Fatalf("handles state = %v, %d rows (err %q)", handles.State, len(handles.Rows), handles.Err)
	}
	t.Logf("handles of %s: %d rows", self, len(handles.Rows))

	// --- settings ------------------------------------------------------
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()
	if err := h.tester.Click("Dark"); err != nil {
		t.Fatalf("click Dark: %v", err)
	}
	h.tester.Frame()
	if got := h.app.Theme(); got != "dark" {
		t.Errorf("theme after Dark = %q", got)
	}
	if err := h.tester.Click("Light"); err != nil {
		t.Fatalf("click Light: %v", err)
	}
	h.tester.Frame()
	if got := h.app.Theme(); got != "light" {
		t.Errorf("theme after Light = %q", got)
	}

	// Updates are the updater plugin's window: the page's button asks the
	// app for one, and a harness without the plugin records the ask.
	asked := 0
	h.app.CheckUpdates = func() { asked++ }
	if err := h.tester.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	h.tester.Frame()
	if asked != 1 {
		t.Errorf("the button asked %d times, want once", asked)
	}

	// --- language ------------------------------------------------------
	h.app.ApplySettings(config.Config{Language: "zh-Hans"})
	h.tester.Frame()
	if !h.hasText("设置") {
		t.Errorf("the Chinese settings page did not appear: %v", h.texts())
	}
	h.app.ApplySettings(config.Config{Language: "en"})
	h.tester.Frame()
	if !h.hasText("Settings") {
		t.Errorf("the English settings page did not come back: %v", h.texts())
	}
}
