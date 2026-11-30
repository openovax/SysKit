package desktopui

import (
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// Live refresh has to actually collect. A switch that turns on and then
// leaves a stale timestamp is worse than no switch: it tells a person the
// numbers are current when they are not.
//
// The period belongs to the app's own timer, not to frames: a frame comes
// only when something asks for one - a pointer move, a click - so a period
// counted in frames followed the pointer instead of the clock. What the
// tests below drive by hand is one tick, the same call the timer makes.

func TestLiveRefreshRunsOnItsOwnClock(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.SetRefreshInterval(20 * time.Millisecond)
	h.app.Refresh()
	h.settle(t)

	before := h.system.processScanCount()
	h.app.StartRefresh()
	// No frame is drawn from here on: only the app's timer runs, which is
	// the shape of a window nobody is touching.
	if !waitForProcessCalls(h, before+1, 2*time.Second) {
		t.Fatal("the timer never collected, with no frame to drive it")
	}
}

func TestLiveRefreshStopsWhenTurnedOff(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.tick(t)

	h.app.Model.SetAutoRefresh(false)
	before := h.system.processScanCount()
	for i := 0; i < 3; i++ {
		h.tick(t)
	}
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans after live refresh was turned off, want none", got-before)
	}
}

func TestLiveRefreshAsksNothingOfAPageWithNoQuestion(t *testing.T) {
	h := newHarness(t, nil)
	// The Files page has nothing to collect until a path is entered, so a
	// tick must not ask it anything.
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.Model.SetAutoRefresh(true)
	h.tick(t)
	h.tick(t)

	h.system.mu.Lock()
	got := h.system.fileCalls
	h.system.mu.Unlock()
	if got != 0 {
		t.Errorf("%d file scans without a path, want none", got)
	}
	if h.tester.FramePending() {
		t.Error("a page with no question keeps asking for frames")
	}
}

func TestLiveRefreshSkipsACollectionStillInFlight(t *testing.T) {
	// A scan that outlasts the period must not stack: a pile of scans is the
	// load the tool measures.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindProcesses, Gen: 1})
	h.tester.Frame()

	before := h.system.processScanCount()
	h.app.refreshTick()
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans while one was in flight, want none", got-before)
	}
}

// A refresh over rows already shown keeps the section ready and marks it
// refreshing, not loading. The tick used to read that as "not collecting" and
// start a new scan, which superseded and cancelled the one in flight; on a
// platform whose scan outlasts the period that cancelled scan was the only
// one there would ever be, and the table froze on its first collection.
func TestLiveRefreshSkipsARefreshStillInFlight(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Process]{
		Data:     []domain.Process{{PID: 1, Name: "init"}},
		Complete: true,
	}})
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindProcesses, Gen: 2})
	h.tester.Frame()

	before := h.system.processScanCount()
	h.app.refreshTick()
	// The scan starts on its own goroutine, so give a wrong tick the moment it
	// needs to be seen: a tick that started one is the bug.
	time.Sleep(30 * time.Millisecond)
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans while a refresh was in flight, want none", got-before)
	}
}

// TestFramesDoNotCollect is the report: moving the pointer across the window
// draws frames, and those frames used to collect. Only the clock collects
// now, so a page that is being looked at is not scanned faster when the
// pointer moves.
func TestFramesDoNotCollect(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.SetRefreshInterval(time.Second)
	h.tick(t)

	before := h.system.processScanCount()
	for i := 0; i < 8; i++ {
		h.tester.Move(float32(60*i), 40)
		h.tester.Frame()
	}
	if got := h.system.processScanCount(); got != before {
		t.Errorf("%d scans from pointer-driven frames, want none", got-before)
	}

	h.tick(t)
	if got := h.system.processScanCount(); got <= before {
		t.Errorf("%d scans after a tick, want more than %d", got, before)
	}
}

// waitForProcessCalls waits for the fake system to be scanned want times
// without drawing a frame: the collection runs on its own goroutine, so it
// arrives a moment after the timer that asked for it.
func waitForProcessCalls(h *harness, want int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if h.system.processScanCount() >= want {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(2 * time.Millisecond)
	}
}
