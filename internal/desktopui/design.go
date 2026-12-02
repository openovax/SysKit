package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// The look of the window: one place for the sizes, radii and colours every
// page uses, so that "modern" means a consistent set of decisions rather
// than each page inventing its own.
//
// The direction is roomy and card-based: generous padding, soft corners, a
// quiet background with content on raised surfaces, and one accent used
// sparingly. Density is deliberately lower than a dense table like
// Activity Monitor's, because this tool is read for a minute at a time
// rather than stared at for an hour.
type design struct {
	// Spacing steps. A page pads 24, a card 16, a row 12 by 8.
	PagePadding float32
	CardPadding float32
	Gap         float32
	RowPadding  float32
	// Radii.
	CardRadius    float32
	ControlRadius float32
	// RowHeight is the height of a table row: roomy enough for a comfortable
	// click target, and for two lines of small text.
	RowHeight float32
	// SidebarWidth of the navigation column.
	SidebarWidth float32
}

// metrics is the one set of sizes the app uses.
var metrics = design{
	PagePadding:   24,
	CardPadding:   16,
	Gap:           12,
	RowPadding:    10,
	CardRadius:    12,
	ControlRadius: 8,
	RowHeight:     34,
	SidebarWidth:  184,
}

// palette is the colours derived from a theme, so that a page asks for "a
// card" or "muted text" rather than choosing hex values.
type palette struct {
	theme *ui.Theme
}

func newPalette(theme *ui.Theme) palette { return palette{theme: theme} }

// surface is the face of a card: raised from the window background, with a
// hairline border that keeps it readable in both appearances.
func (p palette) surface() ui.Color {
	if p.theme.Dark {
		return p.theme.Surface
	}
	return p.theme.Background
}

// sunken is the face of a search field: recessed rather than raised, so
// that an input reads as something to type in.
func (p palette) sunken() ui.Color {
	if p.theme.Dark {
		return p.theme.Surface
	}
	return p.theme.Surface
}

// hairline is the border of a card. It is a low-contrast version of the
// text colour rather than a fixed gray, so that it stays visible on a dark
// background and quiet on a light one.
func (p palette) hairline() ui.Color {
	return p.theme.Border
}

// muted is secondary text.
func (p palette) muted() ui.Color { return p.theme.TextMuted }

// text is primary text.
func (p palette) text() ui.Color { return p.theme.Text }

// accent is the one colour that marks the current choice.
func (p palette) accent() ui.Color { return p.theme.Accent }

// danger marks a destructive action.
func (p palette) danger() ui.Color { return p.theme.Danger }

// warning marks partial data.
func (p palette) warning() ui.Color { return p.theme.Warning }

// success marks what went well, as a toast that reports a finished action.
func (p palette) success() ui.Color { return p.theme.Success }

// Frame draws a card: a raised surface with a soft border and the roomy
// padding the rest of the app assumes.
func card(c *ui.Context, p palette, fn func()) ui.Element {
	return ui.Column(c).
		Padding(metrics.CardPadding).
		Gap(metrics.Gap).
		Radius(metrics.CardRadius).
		Background(p.surface()).
		Border(1, p.hairline()).
		Children(fn)
}

// sectionTitle is the heading of a group inside a card.
func sectionTitle(c *ui.Context, p palette, text string) {
	ui.Text(c, text).FontSize(13).Bold().TextColor(p.text())
}

// label is a small field name.
func label(c *ui.Context, p palette, text string) {
	ui.Text(c, text).FontSize(12).TextColor(p.muted())
}

// caption is the smallest supporting text, for a hint under a control.
func caption(c *ui.Context, p palette, text string) {
	ui.Text(c, text).FontSize(11).TextColor(p.muted())
}

// field draws a labelled control: the name above, the control below, and
// an optional hint under it. Stacking rather than putting the label beside
// the control is what gives a form its roomy feel and keeps long labels
// readable.
func field(c *ui.Context, p palette, name string, hint string, control func()) {
	ui.Column(c).Gap(6).Children(func() {
		label(c, p, name)
		control()
		if hint != "" {
			caption(c, p, hint)
		}
	})
}
