package desktopui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// A tip a person can read, keep and copy.
//
// MyGo's own Tooltip draws its text with the pointer passing through it: as
// soon as the pointer moves toward the tip to select a word, the tip is no
// longer under the pointer and goes. That is right for a one-line label and
// wrong for these values, which are what a person copies out of the app: a
// command line, a path, a list of warnings.
//
// A hover card is a popover instead. It takes the pointer, so it stays while
// the pointer is over the value or over the card, its text can be selected,
// and it carries a copy button of its own.
const (
	// hoverCardDelay is how long the pointer rests on a value before its
	// card opens: long enough that moving across a table opens nothing.
	hoverCardDelay = 350 * time.Millisecond
	// hoverCardGrace keeps a card up while the pointer crosses the space
	// between the value and the card. Without it the card closed in the gap
	// and could never be reached.
	hoverCardGrace = 260 * time.Millisecond
	// hoverCardWidth bounds a card, which wraps its text rather than
	// growing to the width of a long command line.
	hoverCardWidth = 380
)

// hoverCardState is one card's state between frames.
type hoverCardState struct {
	open bool
	// arrived is when the pointer reached the value, for the delay.
	arrived time.Time
	// leftAt is when the pointer left both the value and the card, for the
	// grace.
	leftAt time.Time
	// overCard is whether the pointer was over the card in the last frame.
	overCard bool
}

// hoverCard shows value as a selectable card beside anchor.
//
// key identifies the card between frames: the value itself, so that a card
// follows the row it belongs to as the table reorders.
func (a *App) hoverCard(c *ui.Context, p palette, anchor ui.Element, key, title, value string) {
	if value == "" {
		return
	}
	if a.hoverCards == nil {
		a.hoverCards = make(map[string]*hoverCardState)
	}
	state, ok := a.hoverCards[key]
	if !ok {
		// A map that only grows would keep a card's state after its row is
		// gone; dropping the closed ones when it gets large is enough.
		if len(a.hoverCards) > 256 {
			a.hoverCards = make(map[string]*hoverCardState)
		}
		state = &hoverCardState{}
		a.hoverCards[key] = state
	}

	now := c.Now()
	a.advanceHoverCard(state, anchor.Hovered(), now)

	if !state.open {
		return
	}

	var panel ui.Element
	open := true
	popover := ui.Popover(c, anchor, &open, func() {
		panel = ui.Column(c).Width(hoverCardWidth).Padding(12).Gap(8).
			Radius(metrics.ControlRadius+2).
			Background(p.theme.Background).
			Border(1, p.hairline()).
			Shadow(0, 6, 18, 0, p.text().Alpha(0.16)).
			Selectable()
		panel.Children(func() {
			ui.Text(c, value).FontSize(12).TextColor(p.text())
			ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
				a.copyButton(c, p, value, title)
			})
		})
	})

	// A press outside or Escape closes the popover, which it reports by
	// clearing the flag this frame read.
	if popover.Dismissed() || !open {
		state.open = false
		state.arrived = time.Time{}
		state.leftAt = time.Time{}
	}
	// The grace is counted in frames, and a frame comes only when something
	// asks for one: with the pointer still, nothing did, so a card left open
	// stayed painted until the next input. Browsers behave the same way, and
	// the fix is the same: arm the frame that closes it.
	if state.open && !state.overCard && !state.leftAt.IsZero() {
		c.After(hoverCardGrace)
	}
	// Recorded for the next frame: the pointer over the card is what keeps
	// it up once the value is left.
	state.overCard = panel.Valid() && panel.Hovered()
	if state.overCard {
		state.leftAt = time.Time{}
	}
}

// advanceHoverCard decides whether a card is open, from where the pointer is.
//
// Opening waits for the delay; closing waits for the grace, and happens only
// when the pointer is over neither the value nor the card.
func (a *App) advanceHoverCard(state *hoverCardState, overAnchor bool, now time.Time) {
	switch {
	case overAnchor:
		if state.arrived.IsZero() {
			state.arrived = now
		}
		state.leftAt = time.Time{}
		if state.open || now.Sub(state.arrived) >= hoverCardDelay {
			state.open = true
		}
	case state.overCard:
		// On the way into the card: it stays.
		state.leftAt = time.Time{}
	case state.open:
		if state.leftAt.IsZero() {
			state.leftAt = now
			return
		}
		if now.Sub(state.leftAt) >= hoverCardGrace {
			state.open = false
			state.arrived = time.Time{}
			state.leftAt = time.Time{}
		}
	default:
		state.arrived = time.Time{}
	}
}
