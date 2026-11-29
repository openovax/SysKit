package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// Checking for updates, and what the answer looks like.
//
// The answer is about the whole app, not about the page behind it, and it
// has to be dismissible without touching anything else. From the settings
// page it is a dialog over the window, which is already in front; from the
// tray it is a card of its own, because bringing the window forward to show
// a dialog would take the focus the person did not ask to give. This build
// has no release source, so both say that instead of pretending to check — a
// button that appears to work and quietly does nothing is the worst of the
// options.

// updateState is what the update dialog is showing.
type updateState struct {
	// open is whether the dialog is up.
	open bool
	// inCard is whether the tray's card is the surface showing the answer.
	// The window's dialog then stays shut: the card is outside the window,
	// and drawing the answer in both would show it twice while the window is
	// open.
	inCard bool
	// checking is true while the release source is being asked.
	checking bool
	// checkErr is set when the check itself could not run: no source
	// configured, or the source unreachable.
	checkErr error
	// latest is the version the source reports.
	latest string
	// available is a newer version, when one was found.
	available string
}

// OpenUpdates shows the answer in the window's dialog.
func (a *App) OpenUpdates() { a.openUpdates(false) }

// OpenUpdatesCard shows the answer on the tray's card instead. The window's
// dialog stays shut whether or not the window is open, so checking from the
// tray never puts the same answer on screen twice.
func (a *App) OpenUpdatesCard() { a.openUpdates(true) }

// openUpdates asks the release source and records the answer.
func (a *App) openUpdates(card bool) {
	a.updates.open = true
	a.updates.inCard = card
	if !card && a.OnUpdateCardClose != nil {
		// A card left open from an earlier check would be a second answer
		// beside this one.
		a.OnUpdateCardClose()
	}
	a.updates.available = ""
	a.updates.latest = ""
	a.updates.checkErr = nil
	a.updates.checking = true

	source := updateSource
	version := a.Version
	if source == "" {
		a.updates.checking = false
		// A build with no release source says so rather than reporting "up
		// to date", which would be a claim it cannot make.
		a.updates.checkErr = errNoUpdateSource
		a.updatesChanged()
		return
	}
	// The state says "checking" before the ask, so a card opened for this
	// check shows it from its first frame.
	a.updatesChanged()

	go func() {
		release, err := fetchRelease(a.ctx, source)
		window := a.Window
		apply := func() {
			a.updates.checking = false
			if err != nil {
				a.updates.checkErr = err
				a.updatesChanged()
				return
			}
			a.updates.latest = release.Version
			if newerThan(release.Version, version) {
				a.updates.available = release.Version
			}
			a.updatesChanged()
		}
		if window == nil {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			apply()
			return
		}
		window.Update(apply)
	}()
}

// updatesChanged tells a window outside this one that the answer changed.
// Both callers run on the UI thread or hold viewMu.
func (a *App) updatesChanged() {
	if a.OnUpdatesChanged != nil {
		a.OnUpdatesChanged()
	}
}

// closeUpdates dismisses it.
func (a *App) closeUpdates() {
	a.updates.open = false
	a.updates.inCard = false
	a.updates.checkErr = nil
	a.updates.available = ""
}

// updateSource is where a build asks about newer versions.
//
// A published build sets this at link time:
//
//	go build -ldflags "-X ...desktopui.updateSource=https://example.com/syskit/latest.json"
//
// Without one, the answer says so. A simulate flag in the app would be
// worse than an honest absence: it would ship a button that claims to
// check and never does.
var updateSource = ""

// releaseInfo is what the source answers with. A source of the app's own
// says version, url and notes; GitHub's latest-release endpoint says
// tag_name, html_url and body instead, which normalized folds into those.
type releaseInfo struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	Notes   string `json:"notes"`

	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Body    string `json:"body"`
}

// errNoUpdateSource is returned when this build was made without a release
// source to ask.
type noUpdateSourceError struct{}

func (noUpdateSourceError) Error() string { return "no update source is configured for this build" }

var errNoUpdateSource error = noUpdateSourceError{}

// updateModal shows the update answer as MyGo's own modal.
func (a *App) updateModal(c *ui.Context, p palette) {
	if a.updates.inCard {
		// The answer belongs to the tray's card this time; the window stays
		// clear even when it is open behind it.
		return
	}
	open := a.updates.open
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(420).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			a.updateAnswer(c, p, a.closeUpdates)
		})
	})
	// Escape and a click outside close it.
	if !open {
		a.closeUpdates()
	}
}

// UpdateCard draws the update answer as the tray's card, a window of its own
// in the middle of the screen: the window the rest of the app draws in stays
// hidden, so that checking from the tray does not bring it forward.
//
// The card fills the window, which is transparent: the corners and the
// shadow belong to the card, on platforms where the window itself is not cut
// to them.
func (a *App) UpdateCard(c *ui.Context) {
	// The card reads the answer a background check may write when there is
	// no window to marshal through, as View does.
	a.viewMu.Lock()
	defer a.viewMu.Unlock()

	p := newPalette(c.Theme())
	ui.Column(c).Fill().
		Padding(metrics.CardPadding).
		Gap(metrics.Gap).
		Radius(metrics.CardRadius).
		Background(p.surface()).
		Border(1, p.hairline()).
		Children(func() {
			a.updateAnswer(c, p, func() {
				a.closeUpdates()
				if a.OnUpdateCardClose != nil {
					a.OnUpdateCardClose()
				}
			})
		})
}

// updateAnswer is the state of the check and the button that dismisses it,
// drawn either in the window's dialog or on the tray's card.
func (a *App) updateAnswer(c *ui.Context, p palette, close func()) {
	s := a.strings
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconInfo).Size(16, 16).TextColor(p.muted())
		ui.Text(c, s.Settings.UpdateTitle).FontSize(16).Bold()
	})

	version := a.Version
	if version == "" {
		version = "dev"
	}
	a.updateRow(c, p, s.Settings.UpdateCurrent, version)

	switch {
	case a.updates.checking:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, s.Chrome.Loading).FontSize(12).TextColor(p.muted())
		})
	case a.updates.checkErr != nil:
		if a.updates.checkErr == errNoUpdateSource {
			ui.Text(c, s.Settings.NoUpdateSource).FontSize(12).TextColor(p.warning())
		} else {
			ui.Text(c, a.updates.checkErr.Error()).FontSize(12).TextColor(p.warning())
		}
		caption(c, p, s.Settings.UpdateCheckHint)
	case a.updates.available != "":
		a.updateRow(c, p, s.Settings.UpdateLatest, a.updates.available)
		ui.Text(c, s.Settings.UpdateAvailable).FontSize(12).TextColor(p.accent())
	default:
		ui.Text(c, s.Settings.UpdateNone).FontSize(12).TextColor(p.muted())
	}

	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
			Radius(metrics.ControlRadius).Clicked() {
			close()
		}
	})
}

// updateRow is one labelled fact in the dialog.
func (a *App) updateRow(c *ui.Context, p palette, name, value string) {
	ui.Row(c).Gap(10).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(p.muted()).Width(110)
		ui.Text(c, value).FontSize(12).Grow(1).SingleLine()
	})
}
