// Package desktopui draws SysKit's desktop window with MyGo's native UI.
//
// The view is a function of the state in package desktop: it reads what
// the model holds, builds the widgets for it, and reports what the user
// did back as model calls. Collections run in the controller, never here,
// so a click asks for data and a frame draws whatever has arrived.
package desktopui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syskit/internal/config"
	"syskit/internal/desktop"
	"syskit/internal/i18n"
)

// App is one window's view over one model.
type App struct {
	// Model is the state the view draws.
	Model *desktop.Model
	// Controller runs collections for the model.
	Controller *desktop.Controller
	// Store persists the settings; a zero Store keeps them in memory.
	Store config.Store
	// Window is the window this view draws in, set before the first frame.
	Window *mygo.Window
	// Version is this build's version, for the about section.
	Version string
	// Clipboard writes a value to the system pasteboard, set once when the
	// app is built. It is a field because MyGo's clipboard runs its write
	// on the main thread and waits for it, so a page pressed outside a
	// window - in a test, or after the loop stopped - would wait for a main
	// loop that is not there. A nil Clipboard keeps the copy buttons drawn
	// and silent.
	Clipboard func(value string)

	// language is the interface language, and strings its text.
	language i18n.Language
	strings  *i18n.Strings
	// theme is the appearance setting the user chose.
	theme string

	// ctx bounds every collection: closing the window stops the scans the
	// window asked for.
	ctx    context.Context
	cancel context.CancelFunc

	// Widget state. MyGo binds these by pointer, so the view copies the
	// model into them before a build and writes back what the user typed
	// after it.
	searchText  string
	autoRefresh bool
	tabID       string
	fileMode    int
	filePath    string
	filePID     string
	handlePID   string

	// portMode switches the port page between grouping by application and
	// by process tree.
	portMode int
	// detailsOpen is whether the inspector under a table shows.
	detailsOpen bool
	// sidebarCollapsed folds the navigation to a strip of icons.
	sidebarCollapsed bool
	// updates is the state of the update dialog.
	updates updateState

	processesTable ui.ListState
	networkTable   ui.ListState
	filesTable     ui.ListState
	handlesTable   ui.ListState
	portsTree      ui.OutlineState[string]
	// portsGeneration changes when the port rows do, so that the outline
	// walks its open folders again instead of caching stale children.
	portsGeneration uint64

	// pending is what the frame asks for after it is built, so that a
	// collection never starts in the middle of building widgets.
	pending []func()

	// refreshDue is when auto-refresh should collect next. A deadline
	// rather than a stored request: a request kept between frames is
	// cleared by the next frame before anything runs it, and a period
	// counted in frames drifts whenever anything else draws.
	refreshDue time.Time

	// pendingGroupKill is a set of processes a confirmation is open for.
	pendingGroupKill *groupKill

	// pendingKill is the process a confirmation is open for, and killForce
	// whether the polite request has already failed.
	pendingKill *desktop.ProcessRow
	killForce   bool
	// hoverCards holds the open state of the tips that can be hovered and
	// copied, keyed by the value they show.
	hoverCards map[string]*hoverCardState

	// portTreeCache holds the port tree between frames, so that a pointer
	// moving across the window does not rebuild it.
	portTreeCache portTreeCache

	// openedGroups remembers which port-tree groups have been opened once,
	// so that opening them does not fight the person closing them.
	openedGroups map[string]bool

	// toast is a message to show on the next frame, from an action that ran
	// after the last one.
	toast string

	// viewMu guards the view state a background goroutine may touch, for
	// the headless case where there is no UI thread to marshal to. With a
	// window, everything goes through Window.Update and the lock is
	// uncontended.
	viewMu sync.Mutex

	// notice is a transient message under the header, from an action that
	// has no other place to report itself.
	notice    string
	noticeErr bool
}

// New returns an app over a model and its controller, with the settings
// already applied to the model.
func New(model *desktop.Model, controller *desktop.Controller, store config.Store) *App {
	app := &App{
		Model:        model,
		Controller:   controller,
		Store:        store,
		theme:        config.ThemeSystem,
		detailsOpen:  true,
		openedGroups: make(map[string]bool),
		Clipboard:    func(value string) { mygo.Clipboard.WriteText(value) },
	}
	app.setLanguage(i18n.English)
	app.ctx, app.cancel = context.WithCancel(context.Background())
	return app
}

// setLanguage switches the interface text.
func (a *App) setLanguage(language i18n.Language) {
	a.language = language
	a.strings = i18n.For(language)
}

// Language is the language the interface is shown in.
func (a *App) Language() i18n.Language { return a.language }

// Theme is the appearance setting.
func (a *App) Theme() string { return a.theme }

// Close stops the collections this window started.
func (a *App) Close() {
	if a.cancel != nil {
		a.cancel()
	}
	if a.Controller != nil {
		a.Controller.CancelAll()
	}
}

// ApplySettings copies a settings file into the model and the view.
func (a *App) ApplySettings(settings config.Config) {
	a.Model.SetAutoRefresh(settings.AutoRefresh)
	a.Model.SetRefreshInterval(settings.RefreshInterval.Duration())
	if tab, ok := desktop.TabFromID(settings.Tab); ok {
		a.Model.SetTab(tab)
	}
	a.theme = settings.Theme
	if a.theme == "" {
		a.theme = config.ThemeSystem
	}
	if settings.Language != "" {
		a.setLanguage(i18n.FromTag(settings.Language))
	}
	// The appearance and the locale are recorded, not applied yet: MyGo's
	// app-level APIs wait for the main loop, and this runs before it
	// starts. ApplyToRuntime applies them once the window exists.
}

// ApplyToRuntime hands the recorded appearance and language to MyGo, which
// is safe only once the app's main loop runs.
//
// It is called as the window is created. Calling MyGo's theme or locale
// before that blocks: they marshal their work to a main thread that is not
// there yet, which hangs the launch rather than failing it.
func (a *App) ApplyToRuntime() {
	a.applyTheme()
	mygo.App.SetLocale(a.language.Tag())
}

// applyTheme makes MyGo draw in the chosen appearance. It is the app's
// rather than the window's: every window follows it, and "system" follows
// the desktop, which is what most people want and what changes at night
// without them touching a setting.
func (a *App) applyTheme() {
	switch a.theme {
	case config.ThemeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case config.ThemeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// Settings returns the settings the app is in, for saving.
func (a *App) Settings(base config.Config) config.Config {
	on, interval := a.Model.AutoRefresh()
	base.AutoRefresh = on
	base.RefreshInterval = config.Duration(interval)
	base.Tab = a.Model.Tab().ID()
	base.Theme = a.theme
	base.Language = a.language.Tag()
	return base
}

// SetTheme changes the appearance now and draws it.
func (a *App) SetTheme(theme string) {
	a.theme = theme
	if a.Window == nil {
		return
	}
	a.applyTheme()
	a.Window.Invalidate()
}

// SetLanguage changes the interface language now and draws it.
//
// MyGo's own controls (a search field's clear button, a dialog's buttons)
// follow the app's locale, so the two stay in step. Setting it needs the
// main loop, so a language chosen before the window exists is applied
// later by ApplyToRuntime.
func (a *App) SetLanguage(language i18n.Language) {
	a.setLanguage(language)
	if a.Window == nil {
		return
	}
	mygo.App.SetLocale(language.Tag())
	a.Window.Invalidate()
}

// pageHasRows reports whether a page already holds something to show, so
// that arriving on it does not scan the machine again.
func (a *App) pageHasRows(tab desktop.Tab) bool {
	switch tab {
	case desktop.TabOverview:
		return a.Model.Overview().Loaded
	case desktop.TabProcesses:
		return a.Model.Processes().Loaded
	case desktop.TabPorts:
		return a.Model.Ports().Loaded
	case desktop.TabNetwork:
		return a.Model.Connections().Loaded
	case desktop.TabFiles:
		return a.Model.Files().Loaded
	default:
		return true
	}
}

// windowWatched reports whether a person can see the page: the window is on
// screen and is the one they are working in.
//
// A headless frame, as in a test, is neither hidden nor inactive and so counts
// as watched, which is what a test wants.
func (a *App) windowWatched(c *ui.Context) bool {
	if c == nil {
		return true
	}
	return !c.WindowHidden() && c.WindowActive()
}

// canRefresh reports whether the current page has anything to collect. The
// Files and Handles pages ask a question first, and settings collects
// nothing at all.
func (a *App) canRefresh() bool {
	switch a.Model.Tab() {
	case desktop.TabFiles:
		if a.fileMode == fileModeHandle {
			return a.Model.HandlePID() != ""
		}
		query := a.Model.FileQuery()
		if query.Mode == desktop.FileQueryProcess {
			return query.PID != ""
		}
		return query.Path != ""
	case desktop.TabSettings:
		return false
	default:
		return true
	}
}

// Refresh asks for what the current page shows.
func (a *App) Refresh() {
	if a.Controller == nil {
		return
	}
	switch a.Model.Tab() {
	case desktop.TabOverview:
		a.Controller.Refresh(a.ctx, desktop.KindOverview)
	case desktop.TabProcesses:
		a.Controller.Refresh(a.ctx, desktop.KindProcesses)
	case desktop.TabPorts:
		// The tree groups ports by the application that owns them, and the
		// name of each row is the owner's, so the process list is part of
		// this page's data rather than another page's. Without it the
		// grouping falls back to the process name the port carries, which
		// merges two unrelated programs called "node".
		a.Controller.Refresh(a.ctx, desktop.KindPorts)
		if a.Model.Processes().State != desktop.StateLoading {
			a.Controller.Refresh(a.ctx, desktop.KindProcesses)
		}
	case desktop.TabNetwork:
		a.Controller.Refresh(a.ctx, desktop.KindConnections)
	case desktop.TabFiles:
		// The merged page asks two kinds of question; which one to collect
		// follows the switch, not the page.
		if a.fileMode == fileModeHandle {
			a.refreshHandles()
			return
		}
		a.refreshFiles()
	}
}

func (a *App) refreshFiles() {
	query := a.Model.FileQuery()
	if query.Mode == desktop.FileQueryProcess {
		if query.PID == "" {
			return
		}
	} else if query.Path == "" {
		return
	}
	a.Controller.RefreshFiles(a.ctx, query)
}

func (a *App) refreshHandles() {
	pid := a.Model.HandlePID()
	if pid == "" {
		return
	}
	a.Controller.RefreshHandles(a.ctx, pid)
}

// Publish is the controller's event sink: it applies an event on the UI
// thread and redraws, so a worker goroutine never touches widget state.
func (a *App) Publish(event desktop.Event) {
	window := a.Window
	if window == nil {
		// Before the window exists, as when a frame's request lands
		// during startup, apply without drawing.
		a.Model.Apply(event)
		return
	}
	window.Update(func() { a.Model.Apply(event) })
}

// View draws a frame. It is the function handed to ui.View.
func (a *App) View(c *ui.Context) {
	// The frame reads state a background action may write when there is no
	// window to marshal through; the lock keeps the two apart. With a
	// window this is uncontended, since the window serialises its own
	// updates.
	a.viewMu.Lock()
	defer a.viewMu.Unlock()

	a.syncFromModel()
	a.pending = a.pending[:0]

	theme := c.Theme()
	p := newPalette(theme)
	icons()

	// The window's two columns run the full height: a Row centers its
	// children vertically, which would otherwise leave the sidebar under
	// the page heading and a band of empty window above both.
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		a.sidebar(c, p)
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			a.page(c, p)
		})
	})

	a.syncToModel()

	// Live data: the page collects on its own while a person is looking at
	// it. Three things decide whether that is now —
	//
	//   - the switch, which is on by default;
	//   - the page, which must have something to collect;
	//   - the window, which must be visible and active. A tool that scans
	//     while hidden in the tray or behind another window is the load it
	//     measures, and nobody is reading the numbers it produces.
	//
	// The period is armed on the frame's own clock, and an update keeps the
	// rows it had until the new ones land, so a live table does not blink.
	autoRefresh, interval := a.Model.AutoRefresh()
	live := autoRefresh && a.canRefresh() && a.windowWatched(c)
	if live {
		// The frame's clock, not the wall clock: it is the time the
		// window draws by, and it is what a test can move.
		now := c.Now()
		if a.refreshDue.IsZero() || !now.Before(a.refreshDue) {
			a.refreshDue = now.Add(interval)
			a.pending = append(a.pending, a.Refresh)
			c.After(interval)
		} else {
			// A frame arrived before the period was up - a click, a
			// pointer move, a hover card opening - and this frame still
			// has to schedule the one that will collect. Arming only on
			// the frame that collects ended the chain at the first early
			// frame: nothing else asks for a frame, so the table kept the
			// rows it had and the timestamp froze, which reads as a page
			// that stopped updating for no reason.
			c.After(a.refreshDue.Sub(now))
		}
	} else {
		a.refreshDue = time.Time{}
	}

	// Dialogs use MyGo's own modal layer: it dims the page, draws above
	// everything and owns the keyboard. Building them as ordinary columns
	// put them at the end of the page, which is why they appeared below.
	a.killModal(c, p)
	a.groupKillModal(c, p)
	a.updateModal(c, p)

	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}

	// Requests run after the frame: starting a collection inside a build
	// would publish into a window that is still drawing.
	requests := a.pending
	a.pending = nil
	if len(requests) > 0 {
		for _, request := range requests {
			request()
		}
		// These ran after the frame was built, so what they changed is not
		// on screen yet. Without this the window kept showing the state
		// before the click, which reads as a click that did nothing.
		c.Invalidate()
	}
}

// syncFromModel copies what the widgets bind to, before a build.
func (a *App) syncFromModel() {
	a.searchText = a.Model.Search()
	a.autoRefresh, _ = a.Model.AutoRefresh()
	a.tabID = a.Model.Tab().ID()
	query := a.Model.FileQuery()
	// The question switch belongs to the person, not to the model: the model
	// has no notion of "the handle question", and its file query defaults to
	// the owners question, so following it reset the switch to the first
	// question on every frame. A launch sets the switch directly; a click
	// sets it through the widget; nothing else may move it.
	// The fields keep what the person typed. Their values reach the model
	// through syncToModel after every frame, so a model value that is empty
	// means "not asked yet", not "erase the field": copying it back cleared
	// a path or PID the moment it was typed, because the model is only told
	// once a question is asked.
	if query.Path != "" {
		a.filePath = query.Path
	}
	if query.PID != "" {
		a.filePID = query.PID
	}
	// The handle field follows the model, which a launch has already set;
	// the person's typing reaches the model through syncToModel.
	if fromModel := a.Model.HandlePID(); fromModel != "" || a.handlePID == "" {
		a.handlePID = fromModel
	}
}

// syncToModel writes back what the user changed in this frame.
func (a *App) syncToModel() {
	if a.searchText != a.Model.Search() {
		a.Model.SetSearch(a.searchText)
	}
	if a.autoRefresh != mustAutoRefresh(a.Model) {
		a.Model.SetAutoRefresh(a.autoRefresh)
		if a.autoRefresh {
			a.pending = append(a.pending, a.Refresh)
		}
	}
	if a.tabID != a.Model.Tab().ID() {
		if tab, ok := desktop.TabFromID(a.tabID); ok {
			a.Model.SetTab(tab)
			a.Model.SetSearch("")
			a.searchText = ""
			// A page that already holds rows shows them at once: collecting
			// again on every visit made a click feel like a reload. A page
			// with nothing yet, or one the search emptied, collects.
			if !a.pageHasRows(tab) {
				a.pending = append(a.pending, a.Refresh)
			}
		}
	}
	// The merged page holds two questions about files and one about
	// handles. Only the first two live in the file query; the third is the
	// handle PID, which has its own field. Mapping the handle question onto
	// the file query would overwrite it with a file question.
	if a.fileMode != fileModeHandle {
		mode := desktop.FileQueryOwners
		if a.fileMode == fileModeProcess {
			mode = desktop.FileQueryProcess
		}
		if query := a.Model.FileQuery(); query.Mode != mode || query.Path != a.filePath || query.PID != a.filePID {
			a.Model.SetFileQuery(desktop.FileQuery{Mode: mode, Path: a.filePath, PID: a.filePID})
		}
	}
	if a.handlePID != a.Model.HandlePID() {
		a.Model.SetHandlePID(a.handlePID)
	}
}

func mustAutoRefresh(model *desktop.Model) bool {
	on, _ := model.AutoRefresh()
	return on
}

// sidebar draws the navigation: the app's name, the pages with their
// icons, and the control that folds it away.
//
// It folds to a strip of icons, which is what a person wants on a small
// screen or while reading a wide port tree: the navigation stays one click
// away without taking a quarter of the window.
func (a *App) sidebar(c *ui.Context, p palette) {
	s := a.strings
	width := float32(metrics.SidebarWidth)
	if a.sidebarCollapsed {
		width = collapsedSidebarWidth
	}
	ui.Column(c).Width(width).FillHeight().
		PaddingY(16).PaddingX(10).Gap(4).
		Background(p.theme.Surface).Children(func() {
		a.sidebarHeader(c, p, s)
		ui.Sidebar(c, &a.tabID, func() {
			for _, tab := range []desktop.Tab{
				desktop.TabOverview, desktop.TabProcesses, desktop.TabPorts,
				desktop.TabNetwork, desktop.TabFiles,
				desktop.TabSettings,
			} {
				a.sidebarItem(c, p, tab)
			}
		}).Grow(1).Label(s.App.Name)
	})
}

// collapsedSidebarWidth is the strip an icon-only sidebar takes.
const collapsedSidebarWidth = 60

// collapsedIconSize is the size a folded item draws its icon at, as
// MyGo's SidebarItem does.
const collapsedIconSize = 16

// foldedItemWidth is the pill around a folded item's icon: the icon and
// the padding the item keeps on each side of it. A pill this wide is what
// keeps the icon centered: left to fill the strip, the item's own padding
// and the sidebar's leave too little room, so the icon spills out of its
// highlight and out of the area that shows its tip.
func foldedItemWidth(theme *ui.Theme) float32 {
	return collapsedIconSize + 2*theme.Space(2)
}

// sidebarHeader is the app's name and the button that folds the sidebar.
func (a *App) sidebarHeader(c *ui.Context, p palette, s *i18n.Strings) {
	ui.Row(c).PaddingX(4).Padding(0, 0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		if !a.sidebarCollapsed {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, s.App.Name).FontSize(16).Bold()
				ui.Text(c, s.App.Tagline).FontSize(11).TextColor(p.muted()).SingleLine()
			})
		} else {
			ui.Spacer(c)
		}
		iconButton(c, p, iconSidebar, s.Chrome.ToggleSidebar, s.Chrome.ToggleSidebar, func() {
			a.sidebarCollapsed = !a.sidebarCollapsed
		})
	})
}

// label is what the sidebar shows for a page: its name, or nothing while
// the sidebar is a strip of icons, where the tooltip carries the name.
func (a *App) label(tab desktop.Tab) string {
	if a.sidebarCollapsed {
		return ""
	}
	return a.pageTitle(tab)
}

// sidebarItem draws one page in the navigation.
//
// Folded, the item is a centered icon that names its page on hover: a strip
// of icons whose labels vanished with no way to read them again would make
// the folded sidebar a memory test.
func (a *App) sidebarItem(c *ui.Context, p palette, tab desktop.Tab) {
	item := ui.SidebarItem(c, tab.ID(), pageIcon(tab.ID()), a.label(tab)).Height(32)
	if a.sidebarCollapsed {
		// Folded, the item is a pill around its icon, centered in the
		// strip: the icon is centered in the pill and the pill in the
		// sidebar. The tooltip makes the strip readable, and the pill's
		// width is what gives the icon its whole hover area.
		item.Width(foldedItemWidth(p.theme)).AlignSelf(ui.Center).Center().
			Tooltip(a.pageTitle(tab))
	}
}

// pageTitle is the localized name of a page.
func (a *App) pageTitle(tab desktop.Tab) string {
	s := a.strings
	switch tab {
	case desktop.TabProcesses:
		return s.Pages.Processes
	case desktop.TabPorts:
		return s.Pages.Ports
	case desktop.TabNetwork:
		return s.Pages.Network
	case desktop.TabFiles:
		return s.Pages.Files
	case desktop.TabSettings:
		return s.Pages.Settings
	default:
		return s.Pages.Overview
	}
}

// page draws one page: its heading, its body, and a transient notice.
func (a *App) page(c *ui.Context, p palette) {
	ui.Column(c).Grow(1).FillHeight().
		Padding(metrics.PagePadding).Gap(14).Children(func() {
		a.heading(c, p)
		a.body(c, p)
	})
}

// heading is the page's title row: what it is, how much it holds, and the
// actions that apply to the whole page.
func (a *App) heading(c *ui.Context, p palette) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, a.pageTitle(a.Model.Tab())).FontSize(22).Bold()
		a.statusPill(c, p)
		ui.Spacer(c)
		a.headingActions(c, p)
	})
}

// statusPill reports the last collection in one short phrase, with the
// count and the time beside it as muted text: the eye finds the state
// first and the detail only when it needs it.
func (a *App) statusPill(c *ui.Context, p palette) {
	s := a.strings
	// Settings inspects nothing, so it has no collection to report: a
	// pill counting rows there would describe a scan that never happens.
	if a.Model.Tab() == desktop.TabSettings {
		return
	}
	state, err, at, complete, warnings := a.pageStatus()
	// A section that already holds rows is collecting again: a spinner
	// beside the count says so, where flipping the whole page to "loading"
	// looked like the table clearing itself every few seconds.
	if a.pageRefreshing() && state == desktop.StateReady {
		ui.Spinner(c).Size(13, 13)
	}
	// Live data announces itself: a number that changes on its own has to be
	// known to be live, or a still figure cannot be told from a stopped one.
	if on, interval := a.Model.AutoRefresh(); on && a.canRefresh() {
		pill(c, fmt.Sprintf("%s · %s", s.Chrome.Live, shortInterval(interval)),
			p.accent(), tint(p.accent()))
	}
	switch state {
	case desktop.StateLoading:
		ui.Spinner(c).Size(13, 13)
		pill(c, s.Status.Loading, p.muted(), tint(p.muted()))
	case desktop.StateFailed:
		pill(c, s.Status.Failed, p.danger(), tint(p.danger()))
		if err != "" {
			caption(c, p, shorten(err, maxStatusReason))
		}
	case desktop.StateCancelled:
		pill(c, s.Status.Cancelled, p.muted(), tint(p.muted()))
	case desktop.StateReady:
		if !complete {
			pill(c, s.Status.Partial, p.warning(), tint(p.warning()))
		}
		// CollectedAt is UTC, which scripts want and a clock in a window
		// does not: a person reading "08:34" at half past four in the
		// afternoon will not trust the rest of the page.
		meta := ui.Text(c, fmt.Sprintf("%d %s · %s", a.pageCount(), s.Status.Rows, localClock(at))).
			FontSize(12).TextColor(p.muted())
		if text := explainWarnings(warnings); text != "" {
			// Warnings name what could not be read and are worth copying
			// into a report; the card keeps its text selectable.
			a.hoverCard(c, p, meta, "warnings:"+text, s.Status.Partial, text)
		}
	default:
		pill(c, s.Status.NotLoaded, p.muted(), tint(p.muted()))
	}
}

// headingActions are the page's own buttons, which differ by page.
func (a *App) headingActions(c *ui.Context, p palette) {
	s := a.strings
	switch a.Model.Tab() {
	case desktop.TabSettings:
		return
	case desktop.TabOverview:
		iconButton(c, p, iconRefresh, s.Chrome.Refresh, s.Chrome.Refresh, func() {
			a.pending = append(a.pending, a.Refresh)
		})
		return
	}
	if ui.Button(c, s.Chrome.ExportCSV).FontSize(12).Radius(metrics.ControlRadius).Clicked() {
		a.pending = append(a.pending, func() { a.exportCurrentNow() })
	}
	iconButton(c, p, iconRefresh, s.Chrome.Refresh, s.Chrome.Refresh, func() {
		a.pending = append(a.pending, a.Refresh)
	})
}

// showToast raises a message about what an action just did.
//
// It is held until a frame can show it, because a toast is a window
// overlay: MyGo shows it while the view builds, and an action runs after
// that.
func (a *App) showToast(message string) {
	if message == "" {
		return
	}
	a.toast = message
}

func (a *App) body(c *ui.Context, p palette) {
	switch a.Model.Tab() {
	case desktop.TabOverview:
		a.overviewPage(c, p)
	case desktop.TabProcesses:
		a.processesPage(c, p)
	case desktop.TabPorts:
		a.portsPage(c, p)
	case desktop.TabNetwork:
		a.networkPage(c, p)
	case desktop.TabFiles:
		a.filesPage(c, p)
	case desktop.TabSettings:
		a.settingsPage(c, p)
	}
}

// localClock renders a collected-at time in the reader's time zone, and
// nothing for a page that has not been collected.
func localClock(at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	return at.Local().Format("15:04:05")
}

// shortInterval renders a period as a person reads it: "1s", "500ms".
func shortInterval(d time.Duration) string {
	if d >= time.Second && d%time.Second == 0 {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return d.String()
}

// maxStatusReason is how much of a failure's message the header shows: a
// phrase, enough to say whether it is permission, a timeout or a bug.
const maxStatusReason = 52

// shorten cuts text to at most limit runes, marking the cut.
func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

// explainWarnings joins a collection's warnings for a tooltip, dropping the
// words the status pill already said.
func explainWarnings(warnings []string) string {
	cleaned := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		warning = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(warning), "partial result:"))
		if warning == "" {
			continue
		}
		cleaned = append(cleaned, warning)
	}
	return strings.Join(cleaned, "\n")
}
