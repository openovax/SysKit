package desktopui

import (
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// Live data: the page collects on its own while someone is looking at it, and
// stops when nobody is.

func liveHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.SetRefreshInterval(time.Second)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Complete: true, Data: []domain.Process{
			{PID: 10, Name: "node", Username: "dev"},
		}},
	})
	h.tester.Frame()
	return h
}

func TestAFrontWindowCollectsOnItsOwn(t *testing.T) {
	h := liveHarness(t)
	before := h.system.processScanCount()

	h.tester.SetWindowHidden(false)
	h.tester.SetWindowActive(true)
	h.tick(t)

	if got := h.system.processScanCount(); got <= before {
		t.Errorf("%d scans with the window in front, want more than %d",
			got, before)
	}
}

func TestAHiddenWindowStopsCollecting(t *testing.T) {
	// A tool that scans while hidden in the tray is the load it measures, and
	// nobody is reading the numbers.
	h := liveHarness(t)
	h.tester.SetWindowHidden(true)
	h.tester.Frame()

	before := h.system.processScanCount()
	for i := 0; i < 3; i++ {
		h.tick(t)
	}
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans while hidden, want none", got-before)
	}
}

func TestABackgroundWindowStopsCollecting(t *testing.T) {
	// Behind another window is also nobody looking.
	h := liveHarness(t)
	h.tester.SetWindowActive(false)
	h.tester.Frame()

	before := h.system.processScanCount()
	for i := 0; i < 3; i++ {
		h.tick(t)
	}
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans while another window is in front, want none", got-before)
	}
}

func TestAPageLiveSaysSo(t *testing.T) {
	h := liveHarness(t)
	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Live") {
		t.Errorf("a live page does not say so: %v", h.texts())
	}
}

func TestLiveUpdatesKeepTheRowsThatWereThere(t *testing.T) {
	// An update that blanked the table would make a live page flicker; the
	// section keeps its rows until the new ones land.
	h := liveHarness(t)
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindProcesses, Gen: 2})
	h.tester.Frame()

	if !h.hasText("node") {
		t.Errorf("a live update blanked the table: %v", h.texts())
	}
	texts := strings.Join(h.texts(), " ")
	if strings.Contains(texts, "Loading") && !strings.Contains(texts, "node") {
		t.Errorf("a live update shows a loading state instead of rows: %v", h.texts())
	}
}

func TestThePortPageLoadsTheProcessesItsTreeGroupsBy(t *testing.T) {
	// The report that the tree looked wrong on a live page: the ports
	// refreshed every second while the process list the grouping needs was
	// never loaded, so two unrelated programs called "node" merged into one
	// application row.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabPorts)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.SetRefreshInterval(time.Second)
	h.tester.SetWindowHidden(false)
	h.tester.SetWindowActive(true)
	h.tick(t)

	if !h.app.Model.Processes().Loaded {
		t.Error("the port page never collected the processes its tree groups by")
	}
}

func TestOnlyTheClockCollects(t *testing.T) {
	// Frames arrive for other reasons - a pointer moving, a click - and none
	// of them is a collection: the tick is.
	h := liveHarness(t)
	before := h.system.processScanCount()

	for i := 0; i < 6; i++ {
		h.tester.Advance(80 * time.Millisecond)
		h.tester.Move(float32(80*i), 60)
		h.tester.Frame()
	}
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans from frames alone, want none", got-before)
	}

	h.tick(t)
	if got := h.system.processScanCount(); got <= before {
		t.Errorf("no scan on a tick: %d -> %d", before, got)
	}
}
