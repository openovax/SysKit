package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// Checking for updates, and what the answer looks like.
//
// It is a dialog rather than a banner for one reason: the answer is about
// the whole app, not about the page behind it, and it has to be dismissible
// without touching anything else. This build has no release source, so the
// dialog says that instead of pretending to check — a button that appears
// to work and quietly does nothing is the worst of the three options.

// updateState is what the update dialog is showing.
type updateState struct {
	// open is whether the dialog is up.
	open bool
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

// openUpdates shows the update dialog and asks the release source.
//
// The answer arrives later, so the dialog opens at once saying it is
// checking: the person sees their click was taken even when the network is
// slow.
func (a *App) OpenUpdates() { a.openUpdates() }

// openUpdates shows the update dialog and asks the release source.
func (a *App) openUpdates() {
	a.updates.open = true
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
		return
	}

	go func() {
		release, err := fetchRelease(a.ctx, source)
		window := a.Window
		apply := func() {
			a.updates.checking = false
			if err != nil {
				a.updates.checkErr = err
				return
			}
			a.updates.latest = release.Version
			if newerThan(release.Version, version) {
				a.updates.available = release.Version
			}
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

// closeUpdates dismisses it.
func (a *App) closeUpdates() {
	a.updates.open = false
	a.updates.checkErr = nil
	a.updates.available = ""
}

// updateSource is where a build asks about newer versions.
//
// A published build sets this at link time:
//
//	go build -ldflags "-X ...desktopui.updateSource=https://example.com/syskit/latest.json"
//
// Without one, the dialog says so. A simulate flag in the app would be
// worse than an honest absence: it would ship a button that claims to
// check and never does.
var updateSource = ""

// releaseInfo is what the source answers with.
type releaseInfo struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	Notes   string `json:"notes"`
}

// errNoUpdateSource is returned when this build was made without a release
// source to ask.
type noUpdateSourceError struct{}

func (noUpdateSourceError) Error() string { return "no update source is configured for this build" }

var errNoUpdateSource error = noUpdateSourceError{}

// updateModal shows the update answer as MyGo's own modal.
func (a *App) updateModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.updates.open
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(420).Gap(14).Children(func() {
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
					a.closeUpdates()
				}
			})
		})
	})
	// Escape and a click outside close it.
	if !open {
		a.closeUpdates()
	}
}

// updateRow is one labelled fact in the dialog.
func (a *App) updateRow(c *ui.Context, p palette, name, value string) {
	ui.Row(c).Gap(10).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(p.muted()).Width(110)
		ui.Text(c, value).FontSize(12).Grow(1).SingleLine()
	})
}
