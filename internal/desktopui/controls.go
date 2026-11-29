package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// The controls a page reuses: a search field that reads as a field, a text
// field for a path or a PID, and a segmented switch for a view.
//
// MyGo's own widgets already carry the right parts — a magnifier, a clear
// button, a caret, a placeholder, a focus ring — so these wrap them and
// change one thing: the face. The stock field sat on a white page as a
// white box with a hairline nobody saw, which is the report "the input
// boxes are not clear enough". Giving the face a slight fill, a visible
// border and a roomier height is what makes an empty box read as something
// to type in.

// searchField draws the page's search box.
//
// The placeholder says what it filters, because "Search" alone leaves a
// person guessing whether it takes a PID, a name or a port number.
func searchField(c *ui.Context, p palette, query *string, placeholder string) ui.Element {
	return ui.SearchField(c, query).
		Placeholder(placeholder).
		Label(placeholder).
		FontSize(13).
		Height(metrics.RowHeight).
		Radius(metrics.ControlRadius).
		Background(p.sunken()).
		BorderWidth(1).
		BorderColor(p.hairline()).
		PaddingX(10)
}

// textField draws a single-line field for a path or a number, with the same
// face as the search box so that every input in the app looks like one.
func textField(c *ui.Context, p palette, value *string, placeholder string) ui.Element {
	return ui.TextInput(c, value).
		Placeholder(placeholder).
		Label(placeholder).
		FontSize(13).
		Height(metrics.RowHeight).
		Radius(metrics.ControlRadius).
		Background(p.sunken()).
		BorderWidth(1).
		BorderColor(p.hairline()).
		PaddingX(10)
}

// segmented draws a two-or-more choice as a row of options, the chosen one
// on the accent: the view switch of the port page, and the question switch
// of the files page.
func segmented(c *ui.Context, p palette, selected *int, label string, labels ...string) ui.Element {
	return ui.Segmented(c, selected, labels...).
		Label(label).
		FontSize(12).
		Radius(metrics.ControlRadius)
}

// pill is the status of a collection: a short phrase on a tinted face, so
// that partial data and a failure are visible without reading a sentence.
func pill(c *ui.Context, text string, fg, bg ui.Color) {
	ui.Row(c).Padding(3, 9).Radius(999).Background(bg).Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(fg)
	})
}

// tint returns a translucent version of a colour, for a pill's background.
func tint(color ui.Color) ui.Color { return color.Alpha(0.14) }

// button draws a secondary action: bordered rather than filled, so that the
// one primary action on a page keeps its weight.
func button(c *ui.Context, p palette, text string, fn func()) {
	if ui.Button(c, text).FontSize(12).Radius(metrics.ControlRadius).Clicked() {
		fn()
	}
}

// primaryButton draws the page's main action.
func primaryButton(c *ui.Context, p palette, text string, fn func()) {
	if ui.PrimaryButton(c, text).FontSize(12).Radius(metrics.ControlRadius).Clicked() {
		fn()
	}
}

// iconButton is a compact action with an icon and a tooltip, for a toolbar
// where a labelled button would crowd the heading.
func iconButton(c *ui.Context, p palette, icon *ui.SVG, labelText, tooltip string, fn func()) {
	if ui.Button(c, "").Label(labelText).Tooltip(tooltip).
		Height(metrics.RowHeight).PaddingX(10).
		Radius(metrics.ControlRadius).Children(func() {
		ui.Icon(c, icon).Size(15, 15)
	}).Clicked() {
		fn()
	}
}
