package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// Copying what a page shows.
//
// A system inspector is read to be acted on elsewhere: the PID pasted into
// a terminal, the path into an editor, the address into a browser. Selecting
// text and copying it by hand is possible but fiddly, so every identifier a
// person would copy carries a button that copies it.

// copyButton copies value to the clipboard and reports it.
//
// It is an icon with a tooltip rather than a labelled button: it sits beside
// text that is already dense, and a row of "Copy" labels would be louder
// than the values it serves.
func (a *App) copyButton(c *ui.Context, p palette, value, name string) {
	if value == "" {
		return
	}
	icon := ui.Button(c, "").
		Label(a.strings.Chrome.Copy+" "+name).
		Tooltip(a.strings.Chrome.Copy+" "+name).
		Padding(2, 4).Radius(5).Shrink(0)
	if icon.Clicked() {
		a.copyValue(value, name)
	}
	icon.Children(func() {
		ui.Icon(c, iconCopy).Size(12, 12).TextColor(p.muted())
	})
}

// copyValue puts a value on the clipboard and says so.
func (a *App) copyValue(value, name string) {
	if a.Clipboard != nil {
		a.Clipboard(value)
	}
	a.showToast(a.strings.Chrome.Copied + ": " + value)
}

// copyableText draws a value with a copy button after it, for the rows where
// a person reads one thing and copies another.
//
// A value too long for its column is cut with an ellipsis, and its hover card
// shows it whole, selectable: a path or a command line is read and copied,
// not guessed at.
func (a *App) copyableText(c *ui.Context, p palette, value, name string) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		text := ui.Text(c, value).SingleLine()
		a.copyButton(c, p, value, name)
		a.hoverCard(c, p, text, "value:"+name+":"+value, name, value)
	})
}

// copyableField draws a labelled field whose value can be read whole, selected
// and copied: the details panel's rows, which hold the long strings.
func (a *App) copyableField(c *ui.Context, p palette, name, value string) {
	if value == "" {
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(p.muted()).Width(104)
		row := ui.Row(c).Gap(4).AlignItems(ui.Center).Grow(1).Children(func() {
			ui.Text(c, value).FontSize(12).SingleLine()
			a.copyButton(c, p, value, name)
		})
		a.hoverCard(c, p, row, "field:"+name+":"+value, name, value)
	})
}
