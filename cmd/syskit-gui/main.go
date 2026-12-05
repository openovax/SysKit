// Command syskit-gui is SysKit's desktop window: the same services as the
// CLI, drawn natively with MyGo, with no web view and no local server.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/desktopui"
	"github.com/openovax/syskit/internal/hostsfile"
	"github.com/openovax/syskit/internal/platform/common"
)

// version is set at build time with -ldflags "-X main.version=...". A
// desktop package built by `mygo build` links mygo.json's version instead,
// which App.Version reports; neither leaves a development build.
var version = ""

func main() {
	// A panic in a view or a worker would end the process with nothing
	// written anywhere a person can find. It is logged to the user's log
	// directory before the process goes, so that a crash can be reported
	// rather than guessed at.
	defer crashGuard()

	// The elevated copy of this executable writes the hosts file and exits:
	// it has no window, and the request says what to write. It is checked
	// before any window or argument parsing, so that copy does one thing.
	if requestPath, ok := hostsApplyArg(os.Args[1:]); ok {
		os.Exit(hostsfile.RunApply(common.HostsPath(), requestPath))
	}

	mygo.App.SetName("SysKit")
	version = buildVersion(version, mygo.App.Version())
	mygo.App.SetVersion(version)

	// Updates are signed release archives, installed by the updater plugin
	// in its own window: a build made by scripts/package.sh carries the
	// public key and the feed, and a development build says it cannot
	// update itself.
	mygo.Use(native.Plugin)

	// The command line says what to open on. A launcher that wants the
	// Files page on one path asks for it here rather than driving the
	// pointer, and gets an error instead of a silent fallback when what it
	// asked for is not a page.
	launch, err := desktopui.ParseLaunch(os.Args[1:], os.Stderr)
	if err != nil {
		code := launchExitCode(err)
		if code != 0 {
			fmt.Fprintln(os.Stderr, "syskit-gui:", err)
		}
		os.Exit(code)
	}

	services := app.NewContainer()
	model := desktop.NewModel()

	store, storeErr := config.DefaultStore()
	if storeErr != nil {
		// A missing configuration directory is not a reason to refuse to
		// run: the app keeps its settings in memory for this session.
		log.Printf("syskit: settings unavailable: %v", storeErr)
		store = config.Store{}
	}
	settings, loadErr := store.Load()
	if loadErr != nil {
		// A broken file is reported rather than silently replaced: the
		// user may have edited it by hand, and a startup that rewrote it
		// would destroy what they were fixing.
		log.Printf("syskit: %v", loadErr)
		settings = config.Default()
	}

	window := &structWindow{}
	view := desktopui.New(model, nil, store)
	view.Version = version
	view.CheckUpdates = updater.CheckForUpdates
	view.ApplySettings(settings)
	view.Apply(launch)
	view.Controller = desktop.NewController(services, func(event desktop.Event) {
		view.Publish(event)
	})

	// A quit has to be told apart from the close button, which hides the
	// window to the tray instead. Both arrive as a window close, and a quit
	// that the close handler prevented is a quit that never happened: the
	// app kept running with no window, from the tray's Quit, Cmd-Q and a
	// signal alike. MyGo runs the quit sequence itself, for Cmd-Q and for
	// SIGINT or SIGTERM, so the flag is what its own close goes through.
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { quitting.Store(true) })
	mygo.App.OnQuitCanceled(func() { quitting.Store(false) })

	mygo.App.WhenReady(func() {
		width, height := settings.Window.Width, settings.Window.Height
		if width == 0 || height == 0 {
			width, height = 1180, 760
		}
		window.win = mygo.NewWindow(mygo.WindowOptions{
			Title:     "SysKit",
			Width:     width,
			Height:    height,
			MinWidth:  config.MinWindowWidth,
			MinHeight: config.MinWindowHeight,
			Content:   makeContent(view),
		})
		view.Window = window.win
		// The appearance and the language go to MyGo only now: their APIs
		// wait for the main loop, and calling them before it starts hangs
		// the launch.
		view.ApplyToRuntime()

		// The first page has nothing to draw until it is asked for.
		view.Refresh()
		// Live refresh runs beside the frames from here on, on the period
		// the settings chose, so that it follows the clock rather than the
		// pointer.
		view.StartRefresh()

		// The tray keeps the tool one click away after the window is
		// closed: a system inspector is something a person returns to all
		// day, and hunting for the app again each time is the cost a
		// menu-bar residence removes.
		window.tray = newTray(window, view, settings)

		// The close button hides the window rather than closing it.
		//
		// A closed MyGo window is destroyed, and AppKit tears it down while
		// its content view is still referenced: the system logs "setting
		// ... as the first responder ... it is in a different window
		// ((null))! This would eventually crash when the view is freed" on
		// every window MyGo builds, so a window that is closed and rebuilt
		// from the tray is the shape that crashes. Keeping one window for
		// the life of the process, hidden while it is not needed, removes
		// the rebuild and so the teardown that follows it.
		window.guardClose()

		mygo.App.SetMenu(appMenu(window, view))

		// A language change rebuilds what sits outside the window: the
		// menu bar, whose update item is named by MyGo's locale, and the
		// tray, whose labels the window's redraw does not reach.
		view.OnLanguageChange = func() {
			mygo.App.SetMenu(appMenu(window, view))
			if window.tray != nil {
				window.tray.SetMenu(trayMenu(window, view, settings))
			}
		}

		// A desktop check of the window lifecycle, when one was asked for.
		if cycles := lifecycleCycles(); cycles > 0 {
			runLifecycle(window, view, settings, cycles)
		}
	})

	// A closed window hides to the tray instead of quitting: the app keeps
	// collecting nothing in the background, and reopens at once.
	mygo.App.OnWindowAllClosed(func() {
		if window.tray != nil {
			return
		}
		view.Close()
	})
	mygo.App.OnActivate(func(hasVisible bool) {
		if !hasVisible {
			// A Dock click brings back the window, whether it was hidden or,
			// with no tray to hide it behind, closed.
			window.show(view, settings)
		}
	})

	// Settings are written when the app quits, once, with the size the
	// window ended at: saving on every change would write the file while
	// the person drags a window edge.
	saved := settings
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		view.Close()
		if win := window.current(); win != nil && !win.IsDestroyed() {
			if bounds := win.Bounds(); bounds.Width > 0 && bounds.Height > 0 {
				saved.Window.Width = bounds.Width
				saved.Window.Height = bounds.Height
			}
		}
		view.SaveSettings(saved)
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "syskit-gui:", err)
		os.Exit(1)
	}
}

// makeContent is the view MyGo draws in the window. It is a function
// rather than a value so that a reopened window draws the same state.
func makeContent(view *desktopui.App) *ui.Content {
	return ui.View(view.View)
}

// buildVersion is the version the window reports: the one linked at build
// time, else the packaged one MyGo linked from mygo.json, else "dev".
func buildVersion(linked, packaged string) string {
	if linked != "" {
		return linked
	}
	if packaged != "" {
		return packaged
	}
	return "dev"
}

// launchExitCode is what the window exits with when its flags could not be
// read. Help is a question answered, not a failure: the flag set has
// already written the usage, and exiting non-zero would make a script
// treat an answered question as an error.
func launchExitCode(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

// quitting records that MyGo's quit sequence is running, so that the window
// close it performs is not taken for the close button and prevented.
var quitting atomic.Bool

// hidesOnClose reports whether a close means "hide to the tray" rather than
// "the app is ending". The close button hides, because the tray can bring
// the window back; the close a quit performs must go through, because a
// prevented one cancels the quit. Without a tray there is nothing to hide
// to, so the close quits the app.
func hidesOnClose(hasTray, quitting bool) bool { return hasTray && !quitting }

// guardClose makes a window's close button hide it while a tray can bring it
// back, the same way whether the window was built at launch or rebuilt from
// the tray.
func (w *structWindow) guardClose() {
	w.win.OnClose(func(e *mygo.CloseEvent) {
		// With no tray there is nothing to reopen the window from: the
		// close then goes ahead and the app ends with its window, which is
		// what the close button means when there is nowhere to hide to.
		if !hidesOnClose(w.tray != nil, quitting.Load()) {
			return
		}
		e.PreventDefault()
		w.win.Hide()
	})
}

// appMenu is the menu bar: the standard application, edit and window menus,
// and the view's refresh item. On macOS the update item sits after About in
// the application menu, as Mac apps offer it; elsewhere it joins the view
// menu, since the application menu exists only on macOS.
func appMenu(window *structWindow, view *desktopui.App) *mygo.Menu {
	refreshLabel, viewLabel := view.MenuLabels()
	viewItems := []*mygo.MenuItem{
		{Label: refreshLabel, Accelerator: "CmdOrCtrl+R", Click: func(*mygo.MenuItem, *mygo.Window) {
			window.win.Update(view.Refresh)
		}},
		mygo.Separator(),
	}
	appItems := []*mygo.MenuItem{{Role: mygo.RoleAbout}}
	if runtime.GOOS == "darwin" {
		appItems = append(appItems, updater.MenuItem(), mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleServices}, mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleHide},
			&mygo.MenuItem{Role: mygo.RoleHideOthers},
			&mygo.MenuItem{Role: mygo.RoleUnhide},
			mygo.Separator(),
			&mygo.MenuItem{Role: mygo.RoleQuit})
	} else {
		viewItems = append(viewItems, updater.MenuItem(), mygo.Separator())
	}
	viewItems = append(viewItems, &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: appItems},
		{Label: viewLabel, Submenu: viewItems},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

// structWindow keeps the window and the tray, so that either can bring the
// window back.
type structWindow struct {
	win  *mygo.Window
	tray *mygo.Tray
}

// onMainThread runs fn once the window exists, on the UI thread.
//
// A tray menu item may fire before a window exists, and a dialog or a page
// switch has to wait for one: AppKit answers a focus request for a window
// that is not there with a warning now and a crash later.
func (w *structWindow) onMainThread(view *desktopui.App, settings config.Config, fn func()) {
	win := w.current()
	if win == nil {
		w.reopen(view, settings)
		win = w.current()
	}
	if win == nil {
		return
	}
	win.Update(fn)
}

// showPage brings the window to the front on a page.
func (w *structWindow) showPage(view *desktopui.App, settings config.Config, tab desktop.Tab) {
	w.show(view, settings)
	view.Model.SetTab(tab)
	if win := w.current(); win != nil {
		win.Update(view.Refresh)
	}
}

// show brings the window to the front, building one if it was closed.
func (w *structWindow) show(view *desktopui.App, settings config.Config) {
	if win := w.current(); win != nil {
		win.Show()
		win.Focus()
		return
	}
	w.reopen(view, settings)
}

// current returns the window, or nil after it was closed.
func (w *structWindow) current() *mygo.Window {
	if w.win == nil || w.win.IsDestroyed() {
		return nil
	}
	return w.win
}

func (w *structWindow) reopen(view *desktopui.App, settings config.Config) {
	w.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "SysKit",
		Width:     settings.Window.Width,
		Height:    settings.Window.Height,
		MinWidth:  config.MinWindowWidth,
		MinHeight: config.MinWindowHeight,
		Content:   makeContent(view),
	})
	w.guardClose()
	view.Window = w.win
	view.Refresh()
}
