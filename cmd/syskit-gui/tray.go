package main

import (
	"log"

	"github.com/egoist/mygo"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/desktopui"
	"github.com/openovax/syskit/internal/i18n"
)

// trayIcon is a black-and-transparent mark, which the system tints.
func trayIcon() []byte { return mark(32, false, imageBlack) }

// newTray puts SysKit in the menu bar with a menu of its own.
//
// The icon is a template, so the system tints it for the light or dark menu
// bar; the menu is a menu rather than a flyout window, because the actions
// are few and a click on one should not have to open a window first.
func newTray(window *structWindow, view *desktopui.App, settings config.Config) *mygo.Tray {
	// The card is made before the tray, because the menu holds its click.
	card := &updateCardWindow{view: view}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "SysKit",
		Menu:           trayMenu(window, view, settings, card),
	})
	if err != nil {
		// A missing tray is not a reason to refuse to run: the window
		// still works, and the close button then quits as it did before.
		log.Printf("syskit: tray unavailable: %v", err)
		return nil
	}
	card.tray = tray
	view.OnUpdatesChanged = card.repaint
	view.OnUpdateCardClose = card.close
	tray.OnClick(func() {
		window.show(view, settings)
	})
	// The settings page applies a language at once, and the tray's labels
	// sit outside the window, where the redraw that follows does not reach.
	// The card, when it is open, sits outside it too.
	view.OnLanguageChange = func() {
		tray.SetMenu(trayMenu(window, view, settings, card))
		card.repaint()
	}
	return tray
}

// trayMenu is the tray's menu in the language the interface is shown in.
func trayMenu(window *structWindow, view *desktopui.App, settings config.Config, card *updateCardWindow) *mygo.Menu {
	text := i18n.For(view.Language()).Tray
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: text.Open, Click: func(*mygo.MenuItem, *mygo.Window) {
			window.show(view, settings)
		}},
		mygo.Separator(),
		// The settings and the update check are here as well as in the
		// window: from the tray a person is one click from the two
		// things they change, without navigating a page first.
		// A menu item runs on the main thread, and opening a dialog
		// before the window it belongs to exists asks AppKit to make a
		// view of no window the first responder, which it warns about
		// and later crashes on. The work is queued behind the window's
		// own update instead.
		{Label: text.Settings, Click: func(*mygo.MenuItem, *mygo.Window) {
			window.onMainThread(view, settings, func() {
				window.showPage(view, settings, desktop.TabSettings)
			})
		}},
		{Label: text.CheckUpdates, Click: func(*mygo.MenuItem, *mygo.Window) {
			// The answer shows on a card in the middle of the screen, not in the
			// window: checking from the tray should not bring the window
			// forward or take the focus from whatever the person is doing, and with the window open it must not draw a dialog on top.
			// The card is made after the menu's tracking ends, through the
			// window's update: a window made inside it is the shape AppKit
			// warns about and later crashes on.
			window.onMainThread(view, settings, func() {
				// The state is set before the card is made, so that the
				// card's first frame is this check rather than the last one's.
				view.OpenUpdatesCard()
				card.show()
			})
		}},
		mygo.Separator(),
		{Label: text.Quit, Accelerator: "CmdOrCtrl+Q", Click: func(*mygo.MenuItem, *mygo.Window) {
			mygo.App.Quit()
		}},
	})
}
