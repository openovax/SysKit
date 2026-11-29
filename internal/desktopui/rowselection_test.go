package desktopui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
)

// The report: a click on a process value showed only a tip card, and the
// details of the process could not be read. A value in a table is plain
// text now, so a click selects its row and the details panel opens; a value
// longer than its column shows itself as the framework's hover tip, which
// asks for no click at all.

const testCmdline = "node /Users/dev/src/api/server.js --port 3000 --inspect"

func (h *harness) countText(want string) int {
	n := 0
	for _, text := range h.texts() {
		if text == want {
			n++
		}
	}
	return n
}

// detailsHarness shows one process with a long command line and selects it,
// which opens the details panel.
func detailsHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{{
				PID: 4321, Name: "node", Username: "dev",
				Executable: "/usr/local/bin/node", Cmdline: testCmdline,
			}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()
	if !h.hasText("Command line") {
		t.Fatalf("the details panel is not showing: %v", h.texts())
	}
	return h
}

func TestTheActionColumnsAreTitled(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: processesResult()})
	h.tester.Frame()
	if _, ok := h.tester.AccessByRole(ui.RoleColumnHeader, h.app.strings.Tables.Actions); !ok {
		t.Errorf("the processes table has no %q column header: %v",
			h.app.strings.Tables.Actions, h.texts())
	}

	h.app.Model.Apply(desktop.PortsLoadedEvent{Gen: 1, Result: portsResult()})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()
	if _, ok := h.tester.AccessByRole(ui.RoleColumnHeader, h.app.strings.Tables.Actions); !ok {
		t.Errorf("the ports table has no %q column header: %v",
			h.app.strings.Tables.Actions, h.texts())
	}
}

func TestTheActionColumnIsTitledInChinese(t *testing.T) {
	h := newHarness(t, nil)
	h.app.SetLanguage(i18n.Chinese)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: processesResult()})
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()
	if _, ok := h.tester.AccessByRole(ui.RoleColumnHeader, "操作"); !ok {
		t.Errorf("the processes table has no 操作 column header: %v", h.texts())
	}
}

func TestAClickOnAProcessCellSelectsTheRowAndOpensItsDetails(t *testing.T) {
	h := newHarness(t, nil)
	// The full read carries the command line; the periodic list does not.
	h.system.mu.Lock()
	h.system.processes = []domain.Process{
		{PID: 10, Name: "node", Username: "dev"},
		{PID: 20, Name: "postgres", Username: "dev",
			Executable: "/opt/homebrew/bin/postgres", Cmdline: testCmdline},
	}
	h.system.mu.Unlock()

	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{
				{PID: 10, Name: "node", Username: "dev"},
				{PID: 20, Name: "postgres", Username: "dev",
					Executable: "/opt/homebrew/bin/postgres"},
			},
		},
	})
	h.tester.Frame()

	h.click(t, "postgres")
	h.tester.Frame()

	if got := h.app.Model.SelectedProcessIdentity(); got != "20" {
		t.Errorf("a click on the row selected %q, want 20", got)
	}
	if !waitForProcessDetail(h, "20", 2*time.Second) {
		t.Fatal("a click on the row asked for no full read")
	}
	h.tester.Frame()
	if !h.hasText(h.app.strings.Details.Title) || !h.hasText("Command line") {
		t.Fatalf("the details panel did not open on the row click: %v", h.texts())
	}
	if got := h.countText(testCmdline); got != 1 {
		t.Errorf("the command line shows %d times, want once in the details panel", got)
	}
	if h.app.openCard != "" {
		t.Errorf("a click opened the tip card %q, want the details panel", h.app.openCard)
	}

	h.click(t, "Copy Command line")
	h.tester.Frame()
	h.mu.Lock()
	copied := append([]string(nil), h.copied...)
	h.mu.Unlock()
	if len(copied) == 0 || copied[len(copied)-1] != testCmdline {
		t.Errorf("the details copy button copied %v, want %q", copied, testCmdline)
	}
}

func TestALongValueShowsItsWholeAsATipOnHover(t *testing.T) {
	const name = "com.example.helper.agent.service.daemon"
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data:     []domain.Process{{PID: 70, Name: name, Username: "dev"}},
		},
	})
	h.tester.Frame()
	// The name shows in the cell and as the row's own label; a tip adds one.
	before := h.countText(name)
	if before == 0 {
		t.Fatalf("the name is not on screen: %v", h.texts())
	}

	row, ok := h.tester.Find(name)
	if !ok {
		t.Fatalf("the name is not on screen: %v", h.texts())
	}
	// The row's label box covers the whole row; the tip hangs on the cell's
	// own text, at the start of the Name column.
	column, ok := h.tester.AccessByRole(ui.RoleColumnHeader, h.app.strings.Tables.Name)
	if !ok {
		t.Fatalf("the Name column header is missing: %v", h.texts())
	}
	h.tester.Move(column.Bounds.X+12, row.Y+row.H/2)
	h.tester.Frame()
	// A resting pointer alone shows nothing: the tip waits out its delay.
	h.tester.Advance(300 * time.Millisecond)
	if got := h.countText(name); got != before {
		t.Errorf("the name shows %d times a third of a second into the hover, want %d", got, before)
	}

	h.tester.Advance(400 * time.Millisecond)
	h.tester.Frame()
	if got := h.countText(name); got != before+1 {
		t.Errorf("the name shows %d times after the hover, want a tip beside %d showings: %v",
			got, before, h.texts())
	}

	h.tester.Move(2, 2)
	h.tester.Frame()
	if got := h.countText(name); got != before {
		t.Errorf("the name shows %d times after the pointer left, want %d", got, before)
	}
}

func TestAShortValueCarriesNoTip(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: processesResult()})
	h.tester.Frame()

	box, ok := h.tester.Find("node")
	if !ok {
		t.Fatalf("the name is not on screen: %v", h.texts())
	}
	before := h.countText("node")
	h.tester.Move(box.X+box.W/2, box.Y+box.H/2)
	h.tester.Frame()
	h.tester.Advance(time.Second)
	h.tester.Frame()
	if got := h.countText("node"); got != before {
		t.Errorf("a short name shows %d times with the pointer resting on it, want %d", got, before)
	}
}

func TestTheWarningsCardStillOpensOnAClick(t *testing.T) {
	const warning = "could not read argv of pid 77"
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	at := time.Unix(1_700_000_000, 0)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete:    false,
			Warnings:    []string{warning},
			CollectedAt: at,
			Data: []domain.Process{
				{PID: 10, Name: "node", Username: "dev"},
				{PID: 20, Name: "postgres", Username: "dev"},
			},
		},
	})
	h.tester.Frame()
	if h.hasText(warning) {
		t.Fatalf("the warning shows before its card is opened: %v", h.texts())
	}

	meta := fmt.Sprintf("2 %s · %s", h.app.strings.Status.Rows, localClock(at))
	h.click(t, meta)
	h.tester.Frame()
	if !h.hasText(warning) {
		t.Errorf("a click on the collection time opened no warnings card: %v", h.texts())
	}

	h.tester.Key(0, ui.KeyEscape)
	h.tester.Frame()
	if h.hasText(warning) {
		t.Errorf("Escape left the warnings card open: %v", h.texts())
	}
}

// waitForProcessDetail waits for the full read of a process to reach the
// model: the details panel asks for it while the frame is built, and the
// answer arrives from the collection's goroutine.
func waitForProcessDetail(h *harness, identity string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, ok := h.app.Model.ProcessDetail(identity); ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestTheDetailsPanelReadsTheCommandLineTheTableLeavesOut(t *testing.T) {
	h := newHarness(t, nil)
	h.system.mu.Lock()
	h.system.processes = []domain.Process{{
		PID: 4321, Name: "node", Username: "dev",
		Executable: "/usr/local/bin/node", Cmdline: testCmdline,
	}}
	h.system.mu.Unlock()

	h.app.Model.SetTab(desktop.TabProcesses)
	// The periodic list carries the columns' fields only: no command line.
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{{
				PID: 4321, Name: "node", Username: "dev",
				Executable: "/usr/local/bin/node",
			}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()

	if !waitForProcessDetail(h, "4321", 2*time.Second) {
		t.Fatal("selecting the process asked for no full read")
	}
	h.tester.Frame()
	if !h.hasText(testCmdline) {
		t.Errorf("the details panel shows no command line: %s", strings.Join(h.texts(), " | "))
	}
}
