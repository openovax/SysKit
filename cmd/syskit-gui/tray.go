package main

import (
	"log"

	"github.com/egoist/mygo"

	"syskit/internal/config"
	"syskit/internal/desktop"
	"syskit/internal/desktopui"
)

// trayIcon is a black-and-transparent mark, which the system tints.
func trayIcon() []byte { return mark(32, false, imageBlack) }

// newTray puts SysKit in the menu bar with a menu of its own.
//
// The icon is a template, so the system tints it for the light or dark menu
// bar; the menu is a menu rather than a flyout window, because the actions
// are few and a click on one should not have to open a window first.
func newTray(window *structWindow, view *desktopui.App, settings config.Config) *mygo.Tray {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "SysKit",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "Open SysKit", Click: func(*mygo.MenuItem, *mygo.Window) {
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
			{Label: "Settings…", Click: func(*mygo.MenuItem, *mygo.Window) {
				window.onMainThread(view, settings, func() {
					window.showPage(view, settings, desktop.TabSettings)
				})
			}},
			{Label: "Check for Updates…", Click: func(*mygo.MenuItem, *mygo.Window) {
				window.onMainThread(view, settings, func() {
					window.showPage(view, settings, desktop.TabSettings)
					view.OpenUpdates()
				})
			}},
			mygo.Separator(),
			{Label: "Quit SysKit", Accelerator: "CmdOrCtrl+Q", Click: func(*mygo.MenuItem, *mygo.Window) {
				mygo.App.Quit()
			}},
		}),
	})
	if err != nil {
		// A missing tray is not a reason to refuse to run: the window
		// still works, and the close button then quits as it did before.
		log.Printf("syskit: tray unavailable: %v", err)
		return nil
	}
	tray.OnClick(func() {
		window.show(view, settings)
	})
	return tray
}
