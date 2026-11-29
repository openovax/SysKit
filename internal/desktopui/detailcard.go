package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// The one card that opens on a click: the collection warnings behind the
// "partial" status.
//
// Text values do not open cards. A value in a table is plain text, so that
// a click selects its row and opens the details panel, which is where a
// long command line or path is read whole; a value longer than its column
// shows itself as the framework's tooltip while the pointer rests on it.
// The warnings stay a card because they are several lines that a person
// reads and copies as a report, which a tooltip would squeeze.
const (
	// detailCardWidth bounds a card, which wraps its text rather than
	// growing to the width of a long command line.
	detailCardWidth = 380
)

// hoverLook paints a tint as the trigger is hovered, and by doing so makes
// the hover repaint the last frame instead of building the view anew: an
// element that reads its hover while painting is repainted for it, as a
// built-in button is, while one that only carries the hover flag would be
// built again - the whole view, for every row the pointer crosses.
func hoverLook(trigger ui.Element, p palette) ui.Element {
	trigger.Draw(func(painter *ui.Painter, r ui.Rect) {
		if trigger.Hovered() {
			painter.Fill(r, p.theme.SurfaceHover, metrics.ControlRadius)
		}
	})
	return trigger
}

// detailCard opens value in a selectable card beside trigger when the trigger
// is clicked, and shows it until dismissed.
//
// key identifies the card between frames - the value and the field it came
// from - so that only the card the person opened is drawn, and a table that
// reorders does not carry an open card to another row.
func (a *App) detailCard(c *ui.Context, p palette, trigger ui.Element, key, title, value string) {
	if value == "" {
		return
	}
	open := a.openCard == key
	if trigger.Clicked() {
		if open {
			// A second click on the value closes its card.
			a.openCard = ""
			open = false
		} else {
			// One card at a time: opening this one closes another.
			a.openCard = key
			open = true
		}
	}

	var panel ui.Element
	popover := ui.Popover(c, trigger, &open, func() {
		panel = ui.Column(c).Width(detailCardWidth).Padding(12).Gap(8).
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
		if a.openCard == key {
			a.openCard = ""
		}
	}
}
