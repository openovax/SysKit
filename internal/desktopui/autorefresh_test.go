package desktopui

import (
	"testing"
	"time"

	"syskit/internal/desktop"
)

// Auto-refresh has to actually collect. A switch that turns on and then
// leaves a stale timestamp is worse than no switch: it tells a person the
// numbers are current when they are not.

func TestAutoRefreshCollectsOnItsInterval(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Refresh()
	h.settle(t)

	h.system.mu.Lock()
	before := h.system.processCalls
	h.system.mu.Unlock()

	h.app.Model.SetAutoRefresh(true)
	h.tester.Frame()

	// Three periods, each one frame: the view asks for the next frame
	// itself, which is what the window does between inputs.
	for i := 0; i < 3; i++ {
		h.tester.Advance(desktop.DefaultRefreshInterval)
		h.settle(t)
	}

	h.system.mu.Lock()
	after := h.system.processCalls
	h.system.mu.Unlock()
	if after <= before {
		t.Errorf("%d process scans after three auto-refresh periods, want more than %d: "+
			"the switch is on but nothing is collected", after, before)
	}
}

func TestAutoRefreshStopsWhenTurnedOff(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.tester.Frame()
	h.tester.Advance(desktop.DefaultRefreshInterval)
	h.settle(t)

	h.app.Model.SetAutoRefresh(false)
	h.tester.Frame()

	h.system.mu.Lock()
	before := h.system.processCalls
	h.system.mu.Unlock()

	for i := 0; i < 3; i++ {
		h.tester.Advance(desktop.DefaultRefreshInterval)
		h.tester.Frame()
	}

	h.system.mu.Lock()
	after := h.system.processCalls
	h.system.mu.Unlock()
	if after != before {
		t.Errorf("%d scans after auto-refresh was turned off, want none", after-before)
	}
}

func TestAutoRefreshAsksNothingOfAPageWithNoQuestion(t *testing.T) {
	h := newHarness(t, nil)
	// The Files page has nothing to collect until a path is entered, so
	// auto-refresh must not redraw the window twice a second to do
	// nothing.
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.Model.SetAutoRefresh(true)
	h.tester.Frame()
	h.tester.Advance(desktop.DefaultRefreshInterval)
	h.settle(t)

	h.system.mu.Lock()
	calls := h.system.fileCalls
	h.system.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d file scans without a path, want none", calls)
	}
	if h.tester.FramePending() {
		t.Error("a page with no question keeps asking for frames")
	}
}

func TestAutoRefreshKeepsItsCadenceWhenOtherFramesComeIn(t *testing.T) {
	// A search keystroke draws a frame; that must not reset the period,
	// or a person typing would push the next collection out forever.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.tester.Frame()

	h.tester.Advance(time.Second)
	h.app.Model.SetSearch("l")
	h.tester.Frame()

	h.system.mu.Lock()
	before := h.system.processCalls
	h.system.mu.Unlock()

	h.tester.Advance(desktop.DefaultRefreshInterval)
	h.settle(t)

	h.system.mu.Lock()
	after := h.system.processCalls
	h.system.mu.Unlock()
	if after <= before {
		t.Errorf("%d scans after the period elapsed, want at least one: an "+
			"unrelated frame pushed the collection out", after-before)
	}
}

// TestAutoRefreshSurvivesAFrameBeforeItsPeriod is the fault a person meets
// by clicking: every click, hover and pointer move draws a frame, and a
// frame that arrived before the period was up used to leave the chain
// unarmed. Nothing asked for a frame after that, so the table stopped
// collecting for the rest of the session and the timestamp froze while the
// switch still read "live".
//
// The check moves the clock and draws nothing itself: only a frame the view
// asked for can collect, which is exactly what a window has to rely on.
func TestAutoRefreshSurvivesAFrameBeforeItsPeriod(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.tester.SetWindowHidden(false)
	h.tester.SetWindowActive(true)
	h.app.Refresh()
	h.settle(t)

	// An early frame, as a click draws one: less than a whole period since
	// the last collection, so this frame must not collect, and it must
	// leave the next one asked for.
	h.tester.Advance(desktop.DefaultRefreshInterval / 4)
	h.tester.Frame()

	h.system.mu.Lock()
	before := h.system.processCalls
	h.system.mu.Unlock()

	// Nothing is drawn by hand here. If the early frame armed no timer, the
	// clock moves and no frame follows.
	h.tester.Advance(desktop.DefaultRefreshInterval)
	h.settle(t)

	h.system.mu.Lock()
	after := h.system.processCalls
	h.system.mu.Unlock()
	if after <= before {
		t.Errorf("%d process scans after the period, want more than %d: an early "+
			"frame ended the refresh chain", after, before)
	}
}
