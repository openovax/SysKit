package desktopui

import (
	"unicode/utf8"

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
// It is an icon rather than a labelled button: it sits beside text that is
// already dense, and a row of "Copy" labels would be louder than the values
// it serves. Its name for assistive technology says what it copies; it
// carries no tooltip, since a tooltip that opens on hover rebuilds the view
// under a moving pointer.
func (a *App) copyButton(c *ui.Context, p palette, value, name string) {
	if value == "" {
		return
	}
	icon := ui.Button(c, "").
		Label(a.strings.Chrome.Copy+" "+name).
		Padding(2, 4).Radius(5).Shrink(0)
	if icon.Clicked() {
		a.copyValue(value, name)
	}
	icon.Children(func() {
		ui.Icon(c, iconCopy).Size(12, 12).TextColor(p.muted())
	})
}

// copyValue puts a value on the clipboard and says so. Without a clipboard
// the button does nothing: claiming a copy that did not happen is worse
// than a button that stays quiet.
func (a *App) copyValue(value, name string) {
	if a.Clipboard == nil {
		return
	}
	a.Clipboard(value)
	// The copied value itself can be a whole key; naming what was copied
	// keeps the message readable.
	if name == "" {
		a.notifySuccess(a.strings.Chrome.Copied)
		return
	}
	a.notifySuccess(a.strings.Chrome.Copied + ": " + name)
}

// tipAt is the length past which a cell's value can be cut by its column,
// so that the whole of it is worth showing on hover. Short values - a PID,
// a port, a state - carry no tip: one repeating what is already on screen
// is noise.
const tipAt = 24

// copyableText draws a value with a copy button after it, for the rows where
// a person reads one thing and copies another.
//
// The value is plain text, so clicking it selects the row it sits on: the
// table's selection opens the details panel, which is where the whole of a
// long command line or path is read. A value long enough for its column to
// cut it shows itself whole as the framework's tooltip while the pointer
// rests on it.
func (a *App) copyableText(c *ui.Context, p palette, value, name string) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		text := ui.Text(c, value).FontSize(12).SingleLine()
		if utf8.RuneCountInString(value) > tipAt {
			text.Tooltip(value)
		}
		a.copyButton(c, p, value, name)
	})
}

// copyableField draws a labelled field whose value is read whole: the details
// panel's rows, which hold the long strings. The value wraps rather than
// being cut, and stays selectable, so a command line is readable where it
// sits, without opening anything.
func (a *App) copyableField(c *ui.Context, p palette, name, value string) {
	if value == "" {
		return
	}
	ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(p.muted()).Width(104)
		ui.Row(c).Gap(4).AlignItems(ui.Start).Grow(1).Children(func() {
			ui.Text(c, value).FontSize(12).Selectable()
			a.copyButton(c, p, value, name)
		})
	})
}
