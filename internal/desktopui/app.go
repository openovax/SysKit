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
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	// MyGo's own controls and dialogs say their words in the app's
	// languages; the translations are packages an app without catalogs
	// imports itself.
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
	"github.com/openovax/syskit/internal/service"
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
	// OnLanguageChange, when set, runs after the interface language
	// changes. The menu bar's tray has labels of its own outside the
	// window, which the redraw that follows a language change does not
	// reach; whoever built the tray rebuilds it here.
	OnLanguageChange func()
	// CheckUpdates, when set, asks the update window to check for a newer
	// version. The desktop app sets it to the updater plugin's check; a
	// build without the plugin, as in a test, draws the button and leaves
	// it silent.
	CheckUpdates func()

	// language is the interface language, and strings its text.
	language i18n.Language
	strings  *i18n.Strings
	// languageChosen is whether a person picked a language; without one the
	// interface follows the user's languages, and the file keeps that unset.
	languageChosen bool
	// theme is the appearance setting the user chose.
	theme string
	// settingsBase is the settings file as loaded: a page that saves one
	// change writes the rest back as it found them, the window size above
	// all.
	settingsBase config.Config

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
	// narrowWindow is where this frame's window sits below the breakpoint:
	// the sidebar folds on its own and pages drop to their compact form.
	narrowWindow bool
	// sidebarAutoOpen is a person's choice to keep the full sidebar in a
	// narrow window, where it would otherwise fold. Without it, resizing
	// the window would override a choice made by hand.
	sidebarAutoOpen bool
	processesTable  ui.ListState
	networkTable    ui.ListState
	filesTable      ui.ListState
	handlesTable    ui.ListState
	portsTree       ui.OutlineState[string]
	// portsGeneration changes when the port tree presents other rows, so
	// that the outline walks its open folders again instead of caching
	// stale children. Rows whose values alone changed keep it.
	portsGeneration uint64

	processesTree ui.OutlineState[string]
	// processTreeAutoOpen holds the folders a search opened, so that a later
	// search closes them again instead of leaving the tree spread out.
	processTreeAutoOpen map[string]struct{}
	// processesGeneration changes when the process tree presents other rows,
	// for the same reason as portsGeneration.
	processesGeneration uint64
	// viewAsTree draws the process page as a parent/child tree; the list
	// shows the same rows flat, for sorting and for finding one. The list
	// is the default: on Unix one process parents the whole machine, and a
	// tree folded to its roots hides every other row.
	viewAsTree bool
	// processTreeCache holds the process tree between frames, so that a
	// pointer moving across the window does not rebuild it.
	processTreeCache processTreeCache

	// pending is what the frame asks for after it is built, so that a
	// collection never starts in the middle of building widgets.
	pending []func()

	// windowShown and windowActive record the window's state as the last
	// frame saw it. The refresh runs between frames, with no Context to
	// ask, and a headless view - in a test, or before the window exists -
	// has no window to ask either.
	windowShown  bool
	windowActive bool

	// pendingGroupKill is a set of processes a confirmation is open for.
	pendingGroupKill *groupKill

	// pendingKill is the process a confirmation is open for, and killForce
	// whether the polite request has already failed.
	pendingKill *desktop.ProcessRow
	killForce   bool
	// pendingRelease is the file handle a release confirmation is open for.
	pendingRelease *domain.FileOwner
	// openCard is the key of the detail card that is open, if any: one at
	// a time, so that a second click replaces what the first opened.
	openCard string

	// hosts is the page's state: the document read from disk, the rows the
	// person is editing, and the two views it offers over them.
	hostsFile     domain.HostsFile
	hostsDrafts   []hostsRow
	hostsLoaded   bool
	hostsState    desktop.LoadState
	hostsErr      string
	hostsAt       time.Time
	hostsView     int
	hostsViewSeen int
	hostsRaw      string
	// hostsTouched is set by the page's own change events, and cleared by a
	// load: it is the page's answer to "would a save write anything new".
	hostsTouched bool
	// hostsRawEdited is set while the raw text is typed in, so that a switch
	// back to rows parses that text, and a plain switch does not.
	hostsRawEdited bool
	// hostsDiskRaw is the file as it was read, without its BOM: what the
	// page shows is compared against it, so an edit that survives a view
	// switch is still an edit.
	hostsDiskRaw string
	// hostsTried records that the first load was asked for, so a failed read
	// is not retried on every frame.
	hostsTried bool
	hostsBusy  bool
	// pendingHostsDiscard is an ask, open, to reload over unsaved rows.
	pendingHostsDiscard bool
	hostsTable          ui.ListState

	// ssh is the page's state: the keys found, and the dialog that
	// generates one.
	sshKeys       []domain.SSHKey
	sshState      desktop.LoadState
	sshErr        string
	sshAt         time.Time
	sshLoaded     bool
	sshTried      bool
	sshTable      ui.ListState
	sshGenOpen    bool
	sshGenName    string
	sshGenType    int
	sshGenComment string
	sshGenPass    string
	sshGenBusy    bool
	// sshGenerated is the key the result dialog shows after generation.
	sshGenerated    *domain.SSHKey
	sshGeneratedPub string
	// tunnels supervises the ssh processes the tunnels view starts, and
	// holds its presets in the configuration directory.
	tunnels *service.TunnelManager
	// sshView switches the page between its keys, its hosts and its
	// tunnels.
	sshView int
	// The hosts of the ssh config, read on demand like the keys.
	sshHosts       []domain.SSHHost
	sshHostsErr    string
	sshHostsLoaded bool
	sshHostsTried  bool
	// The edit dialog: the key it changes and the fields it is given.
	sshEditOpen    bool
	sshEditKey     *domain.SSHKey
	sshEditName    string
	sshEditComment string
	sshEditOld     string
	sshEditNew     string
	sshEditRemove  bool
	sshEditBusy    bool
	sshEditDelete  bool
	// sshBindHost is the host the bind dialog is choosing a key for, and
	// sshUnbindHost the bound host a confirmation is open for.
	sshBindHost   *domain.SSHHost
	sshUnbindHost *domain.SSHHost
	sshBindKey    string
	sshHostsTable ui.ListState
	// sshBindShowsInclude is whether the bind dialog has an Include line to
	// add, decided when it opens.
	sshBindShowsInclude bool
	// The remote dialogs: passwordless setup and a connection diagnosis for
	// one host. Passwords live in these fields only for the dialog's life;
	// closing it forgets them.
	sshRemoteHost        *domain.SSHHost
	sshRemoteMode        int
	sshRemoteUser        string
	sshRemotePort        string
	sshRemoteKey         string
	sshRemotePassword    string
	sshRemotePassphrase  string
	sshRemoteBusy        bool
	sshRemoteFingerprint string
	sshRemoteDiagnosis   *domain.SSHDiagnosis
	// The tunnels table and the dialog that edits one preset.
	sshTunnelTable      ui.ListState
	sshTunnelEdit       *domain.SSHTunnel
	sshTunnelName       string
	sshTunnelKind       int
	sshTunnelBindHost   string
	sshTunnelBindPort   string
	sshTunnelTargetHost string
	sshTunnelTargetPort string
	sshTunnelHost       string
	sshTunnelUser       string
	sshTunnelPort       string
	sshTunnelKey        string
	sshTunnelConfirm    *domain.SSHTunnel
	sshTunnelDelete     *domain.SSHTunnel
	sshTunnelLogID      string
	sshTunnelTestBusy   bool
	// sshTunnelRunning remembers which presets ran at the last look, so a
	// process that stops on its own is told apart from one stopped here.
	sshTunnelRunning  map[string]bool
	sshTunnelStopping map[string]bool
	// The common-commands dialog.
	sshCommandsOpen bool
	// The Host dialog: the managed block it edits, the pattern that block
	// had, and the delete confirmation.
	sshHostEdit    *domain.SSHHost
	sshHostEditOld string
	sshHostPattern string
	sshHostName    string
	sshHostUser    string
	sshHostPort    string
	sshHostKey     string
	sshHostDelete  *domain.SSHHost

	// portTreeCache holds the port tree between frames, so that a pointer
	// moving across the window does not rebuild it.
	portTreeCache portTreeCache

	// sectionCache is the frame's answer to "which section does this page
	// show": the heading, the status pill, the count and the empty states
	// all ask, and the rows behind it are filtered and sorted per call.
	// View clears it, so one frame sorts the rows once.
	sectionCache  sectionView
	sectionCached bool

	// notices are the messages the next frame shows, from actions that ran
	// after the frame that started them. lastMessage is the newest of them,
	// kept so a test or a later report can name it after the frame took it.
	notices     []ui.Toast
	lastMessage string
	// alert is a message that must be acknowledged, for a security event.
	alertOpen    bool
	alertTitle   string
	alertMessage string

	// viewMu guards the view state a background goroutine may touch, for
	// the headless case where there is no UI thread to marshal to. With a
	// window, everything goes through Window.Update and the lock is
	// uncontended.
	viewMu sync.Mutex

	// refreshOnce starts the live-refresh loop once, however often a
	// window is built: a reopened window would otherwise add a loop.
	refreshOnce sync.Once
}

// New returns an app over a model and its controller, with the settings
// already applied to the model.
func New(model *desktop.Model, controller *desktop.Controller, store config.Store) *App {
	app := &App{
		Model:       model,
		Controller:  controller,
		Store:       store,
		theme:       config.ThemeSystem,
		detailsOpen: true,
		viewAsTree:  false,
		Clipboard:   func(value string) { mygo.Clipboard.WriteText(value) },
		// A headless frame is neither hidden nor inactive, as a test wants,
		// and so is the time before the window exists.
		windowShown:  true,
		windowActive: true,
	}
	app.setLanguage(i18n.English)
	app.ctx, app.cancel = context.WithCancel(context.Background())
	app.tunnels = service.NewTunnelManager(tunnelStatePath(store))
	app.tunnels.SetOnChange(func() {
		if window := app.Window; window != nil {
			window.Update(func() {})
		}
	})
	return app
}

// tunnelStatePath is where the tunnel presets live: beside the settings
// file, or nowhere in memory when there is no settings file.
func tunnelStatePath(store config.Store) string {
	if store.Path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(store.Path), "ssh.yaml")
}

// setLanguage switches the interface text.
func (a *App) setLanguage(language i18n.Language) {
	a.language = language
	a.strings = i18n.For(language)
}

// Language is the language the interface is shown in.
func (a *App) Language() i18n.Language { return a.language }

// MenuLabels are the words the native menu bar shows, in the interface
// language. The menu lives in the app's main, outside the view, and was
// hardcoded in English there while the window around it was translated.
func (a *App) MenuLabels() (refresh, view string) {
	return a.strings.Chrome.Refresh, a.strings.Chrome.View
}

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
	if a.tunnels != nil {
		a.tunnels.StopAll()
	}
}

// ApplySettings copies a settings file into the model and the view.
func (a *App) ApplySettings(settings config.Config) {
	a.settingsBase = settings
	a.Model.SetAutoRefresh(settings.AutoRefresh)
	a.Model.SetRefreshInterval(settings.RefreshInterval.Duration())
	if tab, ok := desktop.TabFromID(settings.Tab); ok {
		a.Model.SetTab(tab)
	} else if strings.TrimSpace(settings.Tab) != "" {
		// The saved page is one this build does not have, as after a rename
		// or a hand edit. Saying so beats opening the overview and leaving
		// the person to wonder why the setting had no effect.
		a.notifyError(fmt.Sprintf(a.strings.Settings.UnknownTab, settings.Tab))
	}
	a.theme = settings.Theme
	if a.theme == "" {
		a.theme = config.ThemeSystem
	}
	a.languageChosen = settings.Language != ""
	if a.languageChosen {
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
	// MyGo's own controls - the update window, a search field's clear
	// button - choose their text from the app's languages; without a list
	// they stay English whatever this window says.
	mygo.App.SetLanguages(i18n.English.Tag(), i18n.Chinese.Tag())
	if a.languageChosen {
		mygo.App.SetLocale(a.language.Tag())
		return
	}
	// Following the user's languages: the window's texts take the best of
	// what this app is written in, and MyGo's own controls do the same.
	a.setLanguage(preferredLanguage(mygo.App.PreferredLanguages()))
	mygo.App.SetLocale("")
}

// preferredLanguage picks the language this app is written in that the user
// reads best, in their order of preference; English when none matches.
func preferredLanguage(tags []string) i18n.Language {
	for _, tag := range tags {
		lower := strings.ToLower(tag)
		switch {
		case strings.HasPrefix(lower, "zh"):
			return i18n.Chinese
		case strings.HasPrefix(lower, "en"):
			return i18n.English
		}
	}
	return i18n.English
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
	base.Language = ""
	if a.languageChosen {
		base.Language = a.language.Tag()
	}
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
	a.languageChosen = true
	a.setLanguage(language)
	if a.Window == nil {
		if a.OnLanguageChange != nil {
			a.OnLanguageChange()
		}
		return
	}
	// The locale is set before the change is reported: what runs there
	// rebuilds the menu bar, and MyGo's own texts come from the locale.
	mygo.App.SetLocale(language.Tag())
	if a.OnLanguageChange != nil {
		a.OnLanguageChange()
	}
	a.Window.Invalidate()
}

// FollowSystemLanguage makes the interface follow the user's languages
// again: the best of the languages this app is written in is shown now,
// and the file keeps the choice unset.
func (a *App) FollowSystemLanguage() {
	a.languageChosen = false
	if a.Window == nil {
		return
	}
	a.setLanguage(preferredLanguage(mygo.App.PreferredLanguages()))
	mygo.App.SetLocale("")
	if a.OnLanguageChange != nil {
		a.OnLanguageChange()
	}
	a.Window.Invalidate()
}

// pageHasRows reports whether a page already holds something to show, so
// that arriving on it does not scan the machine again.
func (a *App) pageHasRows(tab desktop.Tab) bool {
	switch tab {
	case desktop.TabOverview:
		return a.Model.Overview().Loaded
	case desktop.TabProcesses:
		// A summary list is not rows for this page: its columns read fields
		// only the full collection carries, so arriving must collect again.
		return a.Model.Processes().Loaded && !a.Model.ProcessesSummary()
	case desktop.TabPorts:
		return a.Model.Ports().Loaded
	case desktop.TabNetwork:
		return a.Model.Connections().Loaded
	case desktop.TabFiles:
		return a.Model.Files().Loaded
	case desktop.TabSSH:
		return a.sshLoaded
	default:
		return true
	}
}

// windowWatched reports whether a person can see the page: the window is on
// screen and is the one they are working in.
//
// With a window the window is asked, as the refresh runs between frames.
// Without one - in a test, or before the window exists - what the last
// frame saw stands: a headless frame is neither hidden nor inactive, and
// so counts as watched, which is what a test wants.
func (a *App) windowWatched() bool {
	if w := a.Window; w != nil {
		if w.IsDestroyed() {
			return false
		}
		return w.IsVisible() && w.IsFocused()
	}
	// The last frame's answer is written under the view lock, and this runs
	// from the refresh goroutine: read both flags under the same lock the
	// frame wrote them with.
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	return a.windowShown && a.windowActive
}

// StartRefresh collects live data on the model's period until the app is
// closed. It belongs to the app, not to the view: MyGo's own guide keeps
// polling out of the view, since a frame only comes when something asks
// for one - a pointer move, a click, a card opening - and a period
// counted in frames would follow those instead of the clock. See
// docs/ui/motion.md there: "Run such work from the app (a goroutine or a
// time.Ticker) and show what it does with Window.Update."
func (a *App) StartRefresh() {
	a.refreshOnce.Do(func() { go a.runRefresh() })
}

func (a *App) runRefresh() {
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(a.refreshPeriod()):
		}
		a.refreshTick()
	}
}

// refreshPeriod is how long to wait before the next tick: the interval the
// settings chose, or the default while live refresh is off, so that
// switching it on in the settings takes effect within a period.
func (a *App) refreshPeriod() time.Duration {
	on, interval := a.Model.AutoRefresh()
	if !on || interval <= 0 {
		return desktop.DefaultRefreshInterval
	}
	return interval
}

// refreshTick decides and collects on the main thread, where the widgets
// it reads are built, and redraws nothing by itself: what it collects
// arrives as events, and applying them redraws.
func (a *App) refreshTick() {
	window := a.Window
	if window == nil {
		a.collect()
		return
	}
	if window.IsDestroyed() {
		return
	}
	mygo.RunOnMain(a.collect)
}

// collect starts one collection when a person is watching a page with
// something to collect, and nothing already runs. A collection still in
// flight is skipped rather than queued: a scan that outlasts the period
// would otherwise stack, and a pile of scans is the load the tool measures.
func (a *App) collect() {
	if on, _ := a.Model.AutoRefresh(); !on {
		return
	}
	if !a.canRefresh() || !a.windowWatched() || a.collecting() {
		return
	}
	a.Refresh()
}

// collecting reports whether the page's own collection is in flight.
//
// A refresh over rows already shown keeps the section ready and marks it
// refreshing instead of loading, so the state alone cannot say whether a
// collection runs. Both marks mean in flight: reading only the state would
// let the ticker start a second scan and cancel the one still running,
// which on a platform whose scan outlasts the period (Windows reads a
// process in several calls) is a scan that never finishes.
func (a *App) collecting() bool {
	const loading = desktop.StateLoading
	switch a.Model.Tab() {
	case desktop.TabOverview:
		section := a.Model.Overview()
		return section.State == loading || section.Refreshing
	case desktop.TabProcesses:
		section := a.Model.Processes()
		return section.State == loading || section.Refreshing
	case desktop.TabPorts:
		section := a.Model.Ports()
		return section.State == loading || section.Refreshing
	case desktop.TabNetwork:
		section := a.Model.Connections()
		return section.State == loading || section.Refreshing
	case desktop.TabFiles:
		if a.fileMode == fileModeHandle {
			section := a.Model.Handles()
			return section.State == loading || section.Refreshing
		}
		section := a.Model.Files()
		return section.State == loading || section.Refreshing
	default:
		return false
	}
}

// cancelPageCollections stops whatever the page that was just left had in
// flight. The Files page owns two questions's collections, and the process
// page's detail read belongs to it as much as its table does; cancelling a
// kind that is not running is a no-op.
func (a *App) cancelPageCollections(tab desktop.Tab) {
	if a.Controller == nil {
		return
	}
	var kinds []desktop.Kind
	switch tab {
	case desktop.TabOverview:
		kinds = []desktop.Kind{desktop.KindOverview}
	case desktop.TabProcesses:
		kinds = []desktop.Kind{desktop.KindProcesses, desktop.KindProcessDetail}
	case desktop.TabPorts:
		kinds = []desktop.Kind{desktop.KindPorts}
	case desktop.TabNetwork:
		kinds = []desktop.Kind{desktop.KindConnections}
	case desktop.TabFiles:
		kinds = []desktop.Kind{desktop.KindFiles, desktop.KindHandles}
	}
	for _, kind := range kinds {
		a.Controller.Cancel(kind)
	}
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
	case desktop.TabHosts:
		// The hosts page reads on demand and saves by hand: a clock that
		// re-read the file would fight the rows being edited.
		return false
	case desktop.TabSSH:
		// The keys are read on demand.
		return false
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
		// The table's columns read names, parents, owners and counters, not
		// command lines; a search reads those, so the refresh asks for the
		// whole list when the box has text.
		a.Controller.RefreshProcesses(a.ctx, a.Model.Search())
	case desktop.TabPorts:
		// The tree groups ports by the application that owns them and names
		// each row after its owner, so the ports collection answers both
		// questions: the process summary it reads to name the owners travels
		// with the ports instead of being a scan of its own.
		a.Controller.Refresh(a.ctx, desktop.KindPorts)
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
	case desktop.TabHosts:
		a.requestHostsReload()
	case desktop.TabSSH:
		a.loadSSHKeys()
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
	// A collection starting on a page that already shows rows changes only
	// the status pill, which the frames drawn meanwhile - interaction, and
	// the collection's own result - carry anyway. Drawing one for it rebuilt
	// and drew the whole page, twice per tick, for a spinner that lived a
	// few hundred milliseconds at most.
	if started, ok := event.(desktop.StartedEvent); ok && a.sectionLoaded(started.What) {
		mygo.RunOnMain(func() { a.Model.Apply(event) })
		return
	}
	window.Update(func() { a.Model.Apply(event) })
}

// sectionLoaded reports whether a page's section already holds rows.
func (a *App) sectionLoaded(kind desktop.Kind) bool {
	switch kind {
	case desktop.KindOverview:
		return a.Model.Overview().Loaded
	case desktop.KindProcesses:
		return a.Model.Processes().Loaded
	case desktop.KindPorts:
		return a.Model.Ports().Loaded
	case desktop.KindConnections:
		return a.Model.Connections().Loaded
	case desktop.KindFiles:
		return a.Model.Files().Loaded
	case desktop.KindHandles:
		return a.Model.Handles().Loaded
	}
	return false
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
	a.sectionCached = false

	theme := c.Theme()
	p := newPalette(theme)
	icons()

	// The width decides this frame's layout, once, so that the sidebar and
	// the pages cannot disagree about which form they are drawing.
	width, _ := c.Size()
	a.narrowWindow = width < narrowWidth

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
	// it. The ticker that decides that runs beside the frames, so its
	// period follows the clock rather than the pointer; the frame only
	// records the window's state for the headless case to read.
	a.windowShown = !c.WindowHidden()
	a.windowActive = c.WindowActive()

	// Dialogs use MyGo's own modal layer: it dims the page, draws above
	// everything and owns the keyboard. An ordinary column would take its
	// place in the page's flow, below the content it is asking about.
	a.killModal(c, p)
	a.groupKillModal(c, p)
	a.releaseModal(c, p)
	a.hostsDiscardModal(c, p)
	a.sshModals(c, p)
	a.securityAlert(c)
	// A tunnel process can end while another page is open: look every
	// frame, not only while the tunnels view draws.
	if a.tunnels != nil {
		a.trackTunnelExitNotices()
	}

	for _, notice := range a.notices {
		c.AddToast(notice)
	}
	a.notices = nil
	a.toastViewport(c, p)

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
	// The fields hold what the person typed; only the question's own
	// button tells the model. A model value that is empty therefore means
	// "not asked yet", not "erase the field", and typing never writes a
	// half-finished path or PID into the question.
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
		wasEmpty := strings.TrimSpace(a.Model.Search()) == ""
		a.Model.SetSearch(a.searchText)
		// The process table's periodic list carries no command line, which
		// a search matches, so the first text typed asks for the whole list
		// at once instead of waiting for the next tick. The keys after it
		// filter the rows that arrive.
		if a.Model.Tab() == desktop.TabProcesses && wasEmpty && strings.TrimSpace(a.searchText) != "" &&
			!a.collecting() {
			a.pending = append(a.pending, a.Refresh)
		}
	}
	if a.autoRefresh != mustAutoRefresh(a.Model) {
		a.Model.SetAutoRefresh(a.autoRefresh)
		if a.autoRefresh {
			a.pending = append(a.pending, a.Refresh)
		}
	}
	if a.tabID != a.Model.Tab().ID() {
		if tab, ok := desktop.TabFromID(a.tabID); ok {
			previous := a.Model.Tab()
			a.Model.SetTab(tab)
			// A scan for a page nobody is looking at any more is load without
			// an answer: the page would never draw it. Withdraw it here, on
			// the same click, rather than letting it run to completion.
			a.cancelPageCollections(previous)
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
	// handle PID, which has its own field. The switch follows into the
	// query so that a periodic refresh re-asks the question the page is
	// on, but the typed fields do not: a question is asked by its button,
	// and a page that collected each half-typed path would be the whole-
	// machine scan this page exists to avoid doing unasked.
	if a.fileMode != fileModeHandle {
		mode := desktop.FileQueryOwners
		if a.fileMode == fileModeProcess {
			mode = desktop.FileQueryProcess
		}
		if query := a.Model.FileQuery(); query.Mode != mode {
			query.Mode = mode
			a.Model.SetFileQuery(query)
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
	if a.sidebarFolded() {
		width = collapsedSidebarWidth
	}
	ui.Column(c).Width(width).FillHeight().
		PaddingY(10).PaddingX(10).
		Background(p.theme.Surface).Children(func() {
		a.sidebarHeader(c, p, s)
		ui.Sidebar(c, &a.tabID, func() {
			// The order is the model's: a page added to the tabs shows up
			// here without a second list to keep in step.
			for i := range desktop.TabIDs {
				a.sidebarItem(c, p, desktop.Tab(i))
			}
		}).Grow(1).Label(s.App.Name)
	})
}

// collapsedSidebarWidth is the strip an icon-only sidebar takes.
const collapsedSidebarWidth = 60

// narrowWidth is where a window leaves the roomy layout: the sidebar folds
// to its strip and pages drop to their compact form.
const narrowWidth = 900

// modalWidthPercent caps a dialog at the window's width, so that a dialog
// sized for a roomy window still fits one that is only just wide enough.
const modalWidthPercent = 88

// sidebarFolded reports whether the sidebar draws as a strip in this frame:
// folded by hand, or folded on its own in a narrow window unless the person
// opened it there.
func (a *App) sidebarFolded() bool {
	return a.sidebarCollapsed || (a.narrowWindow && !a.sidebarAutoOpen)
}

// narrow reports whether the frame is drawn in a small window, which the
// pages use to drop to their compact form.
func (a *App) narrow() bool { return a.narrowWindow }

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

// sidebarHeader is the app's mark, its name and the button that folds the
// sidebar.
//
// Open, the mark sits in front of the name; folded, the strip is too narrow
// for the mark and the button side by side, so the mark goes above and the
// button below it.
func (a *App) sidebarHeader(c *ui.Context, p palette, s *i18n.Strings) {
	// Compact, so the header is as tall as the mark and its name rather
	// than as tall as a full row: a 34-unit button around a 20-unit mark
	// left a band of empty space above and below both.
	toggle := func() {
		if ui.Button(c, "").Label(s.Chrome.ToggleSidebar).Tooltip(s.Chrome.ToggleSidebar).
			Height(26).Width(26).Padding(0).Radius(metrics.ControlRadius).
			Center().Children(func() {
			ui.Icon(c, iconSidebar).Size(14, 14)
		}).Clicked() {
			if a.sidebarFolded() {
				a.sidebarCollapsed = false
				a.sidebarAutoOpen = a.narrowWindow
				return
			}
			a.sidebarCollapsed = true
			a.sidebarAutoOpen = false
		}
	}
	if a.sidebarFolded() {
		ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
			// Image, not Icon: the mark carries its own colors, and Icon
			// would paint the whole plate and its line in the text color.
			ui.Image(c, iconLogo).Size(22, 22)
			toggle()
		})
		return
	}
	ui.Column(c).PaddingX(4).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Image(c, iconLogo).Size(20, 20)
			ui.Text(c, s.App.Name).FontSize(16).Bold().Grow(1)
			toggle()
		})
	})
}

// label is what the sidebar shows for a page: its name, or nothing while
// the sidebar is a strip of icons, where the tooltip carries the name.
func (a *App) label(tab desktop.Tab) string {
	if a.sidebarFolded() {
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
	item := ui.SidebarItem(c, tab.ID(), pageIcon(tab.ID()), a.label(tab)).Height(30)
	if a.sidebarFolded() {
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
	case desktop.TabHosts:
		return s.Pages.Hosts
	case desktop.TabSSH:
		return s.Pages.SSH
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
	live, interval := false, ""
	if on, every := a.Model.AutoRefresh(); on && a.canRefresh() {
		live, interval = true, shortInterval(every)
	}
	stateText, stateColor := "", p.muted()
	detail, detailSize := "", float32(12)
	switch state {
	case desktop.StateLoading:
		stateText = s.Status.Loading
	case desktop.StateFailed:
		stateText, stateColor = s.Status.Failed, p.danger()
		detail, detailSize = shorten(err, maxStatusReason), 11
	case desktop.StateCancelled:
		stateText = s.Status.Cancelled
	case desktop.StateReady:
		if !complete {
			stateText, stateColor = s.Status.Partial, p.warning()
		}
		// CollectedAt is UTC, which scripts want and a clock in a window
		// does not: a person reading "08:34" at half past four in the
		// afternoon will not trust the rest of the page.
		detail = fmt.Sprintf("%d %s · %s", a.pageCount(), s.Status.Rows, localClock(at))
	default:
		stateText = s.Status.NotLoaded
	}
	warningText := explainWarnings(warnings)
	if warningText == "" && strings.HasPrefix(a.openCard, "warnings:") {
		a.openCard = ""
	}

	// The row keeps its slots in every state — the live pill, the spinner,
	// the state's pill and the detail line — and a state shows through
	// their words and colours alone. Assistive technology reads elements
	// by the place they hold, so a line that comes and goes is one a
	// reader may still name after it left.
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		pill(c, fmt.Sprintf("%s · %s", s.Chrome.Live, interval),
			p.accent(), tint(p.accent())).Hidden(!live)
		ui.Spinner(c).Size(13, 13).Hidden(state != desktop.StateLoading)
		pill(c, stateText, stateColor, tint(stateColor)).Hidden(stateText == "")
		// The detail line is a press only when it opens the warnings:
		// otherwise it reads as the text it is, and nothing takes the
		// focus for it.
		meta := ui.ButtonBase(c).Shrink(0).Hidden(detail == "")
		if warningText != "" {
			meta.Cursor(ui.CursorPointer)
		} else {
			meta.Role(ui.RoleText).IgnoreInput(true)
		}
		meta.Children(func() {
			ui.Text(c, detail).FontSize(detailSize).TextColor(p.muted())
		})
		if warningText != "" {
			// Warnings name what could not be read and are worth copying
			// into a report; the card keeps its text selectable.
			hoverLook(meta, p)
			a.detailCard(c, p, meta, "warnings:"+warningText, s.Status.Partial, warningText)
		}
	})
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
	// A narrow window keeps the refresh button: exporting is a second
	// action on the whole page, and the room is the table's. The hosts page
	// holds a document rather than rows, so it has no export: its saving is
	// the page's own button.
	if !a.narrow() {
		if a.Model.Tab() == desktop.TabProcesses {
			chosen := 0
			if !a.viewAsTree {
				chosen = 1
			}
			segmented(c, p, &chosen, s.Chrome.View, s.Chrome.Tree, s.Chrome.List).OnChange(func() {
				a.viewAsTree = chosen == 0
			})
		}
		if a.Model.Tab() != desktop.TabHosts {
			if ui.Button(c, s.Chrome.ExportCSV).FontSize(12).Radius(metrics.ControlRadius).Clicked() {
				a.pending = append(a.pending, func() { a.exportCurrentNow() })
			}
		}
	}
	iconButton(c, p, iconRefresh, s.Chrome.Refresh, s.Chrome.Refresh, func() {
		a.pending = append(a.pending, a.Refresh)
	})
}

// notify raises a message about what an action just did. It is held until
// a frame can show it, because a toast is a window overlay: MyGo shows it
// while the view builds, and an action runs after that.
func (a *App) notify(kind, message string) {
	if message == "" {
		return
	}
	timeout := 4 * time.Second
	if kind == "error" {
		timeout = 8 * time.Second
	}
	a.lastMessage = message
	// One toast per kind: a burst of copies replaces its own message rather
	// than stacking a wall of them over the page.
	a.notices = append(a.notices, ui.Toast{
		ID:      "notice-" + kind,
		Title:   message,
		Type:    kind,
		Timeout: timeout,
	})
}

func (a *App) notifySuccess(message string) { a.notify("success", message) }
func (a *App) notifyInfo(message string)    { a.notify("info", message) }
func (a *App) notifyError(message string)   { a.notify("error", message) }

// showAlert raises a message that must be acknowledged, for a security
// event a toast could pass by.
func (a *App) showAlert(title, message string) {
	a.alertOpen = true
	a.alertTitle = title
	a.alertMessage = message
}

// securityAlert draws the alert the page raised, above its dialogs.
func (a *App) securityAlert(c *ui.Context) {
	if !a.alertOpen {
		return
	}
	open := true
	ui.AlertDialog(c, &open, a.alertTitle, a.alertMessage, a.strings.Common.Close)
	if !open {
		a.alertOpen = false
	}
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
	case desktop.TabHosts:
		a.hostsPage(c, p)
	case desktop.TabSSH:
		a.sshPage(c, p)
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
