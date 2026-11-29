package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktopui"
)

// updateCardWindow is the tray's update card: a panel in the middle of the
// screen, so that checking from the tray neither brings the window forward
// nor activates the app.
//
// It is a flyout of the tray icon, without the keyboard (Focusable false):
// MyGo shows one of those with orderFront, which leaves the active app
// alone. A dialog would not do: it is drawn inside the window, and showing
// it would have to raise the window. The card is moved to the middle of the
// screen as it is built, so that it is readable wherever the person is
// working rather than under the menu bar icon.
//
// macOS defers the activation of an app that starts with no window to the
// first window it orders front, which would then be this card. The main
// window shows at launch and takes that activation, as it did before the
// card existed.
type updateCardWindow struct {
	view   *desktopui.App
	tray   *mygo.Tray
	window *mygo.Window
}

// show opens the card, building it the first time and after the system
// closed the one before.
func (u *updateCardWindow) show() {
	if u.window == nil || u.window.IsDestroyed() {
		// Hidden until it is moved: created at the tray, it must not flash
		// there before the first frame it draws is in the middle.
		content := ui.View(u.view.UpdateCard)
		u.window = mygo.NewFlyout(mygo.FlyoutOptions{
			Tray:         u.tray,
			Width:        updateCardWidth,
			Height:       updateCardHeight,
			Focusable:    false,
			Hidden:       true,
			Shadow:       true,
			CornerRadius: 12,
			Content:      content,
		})
		x, y := updateCardOrigin()
		u.window.SetPosition(x, y)
	}
	// ShowInactive shows it without taking the keyboard: showing a card that
	// takes it activates SysKit, which is the thing checking from the tray
	// must not do. It closes from its own button, and a card left open is
	// refreshed, not stacked, by the next check.
	u.window.ShowInactive()
}

// updateCardOrigin is the top-left corner of the card: the middle of the
// primary display's work area, so that it is centered on screen while the
// menu bar and the Dock stay clear.
//
// Centering on the display, with zero X and Y, does not put it in the
// middle: AppKit places a borderless panel well above the center line.
func updateCardOrigin() (x, y int) {
	d := mygo.Screen.PrimaryDisplay()
	return d.WorkArea.X + (d.WorkArea.Width-updateCardWidth)/2,
		d.WorkArea.Y + (d.WorkArea.Height-updateCardHeight)/2
}

// repaint redraws the card after the check answered, without showing it
// again: a card the user closed stays closed.
func (u *updateCardWindow) repaint() {
	if u.window == nil || u.window.IsDestroyed() {
		return
	}
	u.window.Update(func() {})
}

// close dismisses the card as its Close button does.
func (u *updateCardWindow) close() {
	if u.window == nil || u.window.IsDestroyed() {
		return
	}
	u.window.Close()
}

// updateCardWidth is wide enough for a version and a sentence of hint
// without wrapping, and updateCardHeight is the card of the longest answer:
// this build, the error and its hint, and the button.
const (
	updateCardWidth  = 360
	updateCardHeight = 176
)
