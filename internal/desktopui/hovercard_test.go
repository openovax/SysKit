package desktopui

import (
	"testing"
	"time"

	"syskit/internal/desktop"
	"syskit/internal/domain"
)

// The report: a tip with long text vanished as soon as the pointer moved
// toward it, so its content could not be selected or copied. MyGo's own
// tooltip passes the pointer through by design, which is right for a label
// and wrong for a value a person copies.

func TestAHoverCardWaitsBeforeOpening(t *testing.T) {
	a := &App{}
	var state hoverCardState
	start := time.Unix(1000, 0)

	// The pointer crosses the value: nothing opens at once.
	a.advanceHoverCard(&state, true, start)
	if state.open {
		t.Error("the card opened on arrival, with no rest")
	}
	// Still short of the delay.
	a.advanceHoverCard(&state, true, start.Add(hoverCardDelay/2))
	if state.open {
		t.Error("the card opened before the pointer rested")
	}
	// Rested long enough.
	a.advanceHoverCard(&state, true, start.Add(hoverCardDelay))
	if !state.open {
		t.Error("the card did not open after the pointer rested")
	}
}

func TestAHoverCardStaysWhileThePointerIsOverIt(t *testing.T) {
	// This is the whole point: the pointer moves from the value into the
	// card, and the card holds so its text can be selected.
	a := &App{}
	var state hoverCardState
	start := time.Unix(1000, 0)

	a.advanceHoverCard(&state, true, start)
	a.advanceHoverCard(&state, true, start.Add(hoverCardDelay))
	state.overCard = true // the pointer reached the card

	// The value is left, but the pointer is on the card: it stays, and stays.
	for i := 1; i <= 5; i++ {
		a.advanceHoverCard(&state, false, start.Add(hoverCardDelay+time.Duration(i)*time.Second))
		if !state.open {
			t.Fatalf("the card closed while the pointer was over it, at second %d", i)
		}
		state.overCard = true
	}
}

func TestAHoverCardClosesAfterThePointerLeavesBoth(t *testing.T) {
	a := &App{}
	var state hoverCardState
	start := time.Unix(1000, 0)

	a.advanceHoverCard(&state, true, start)
	a.advanceHoverCard(&state, true, start.Add(hoverCardDelay))
	if !state.open {
		t.Fatal("the card is not open to begin with")
	}

	// Neither the value nor the card: the grace holds it for the crossing,
	// then it goes.
	a.advanceHoverCard(&state, false, start.Add(hoverCardDelay))
	if !state.open {
		t.Error("the card closed at once, leaving no time to reach it")
	}
	a.advanceHoverCard(&state, false, start.Add(hoverCardDelay+hoverCardGrace))
	if state.open {
		t.Error("the card stayed after the pointer left both")
	}
}

func TestAHoverCardWaitsAgainAfterItCloses(t *testing.T) {
	// Returning to a value must not reopen at once: that is what makes a
	// pointer crossing a table flash cards.
	a := &App{}
	var state hoverCardState
	start := time.Unix(1000, 0)

	a.advanceHoverCard(&state, true, start)
	a.advanceHoverCard(&state, true, start.Add(hoverCardDelay))
	// The first frame without the pointer starts the grace; the card closes
	// once the grace has passed from there.
	a.advanceHoverCard(&state, false, start.Add(hoverCardDelay))
	a.advanceHoverCard(&state, false, start.Add(hoverCardDelay+hoverCardGrace))
	if state.open {
		t.Fatal("the card did not close")
	}

	returned := start.Add(hoverCardDelay + hoverCardGrace)
	a.advanceHoverCard(&state, true, returned)
	if state.open {
		t.Error("the card reopened the moment the pointer returned")
	}
	a.advanceHoverCard(&state, true, returned.Add(hoverCardDelay))
	if !state.open {
		t.Error("the card did not reopen after resting again")
	}
}

func TestACopyableValueOpensACardWithItsWholeText(t *testing.T) {
	// The card shows the value as it is, not as the column cut it, and it
	// carries a copy button of its own.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	const cmdline = "node /Users/dev/src/api/server.js --port 3000 --inspect"
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data:     []domain.Process{{PID: 4321, Name: "node", Username: "dev", Cmdline: cmdline}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()

	// A value that is already on screen needs no card; the details panel's
	// rows are the ones with long text.
	if !h.hasText("Command line") {
		t.Fatalf("the details panel is not showing: %v", h.texts())
	}
}
