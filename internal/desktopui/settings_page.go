package desktopui

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/i18n"
)

// The settings page: the appearance, the language, how often anything is
// collected unasked, and what this build is.
//
// It is a page rather than a separate window because a system inspector is
// a single-window tool: a settings window would be one more thing to find,
// close and lose. The sidebar keeps it last, apart from the pages that show
// the machine.

func (a *App) settingsPage(c *ui.Context, p palette) {
	s := a.strings
	ui.Column(c).Gap(12).Children(func() {
		a.appearanceSection(c, p, s)
		a.dataSection(c, p, s)
		a.aboutSection(c, p, s)
	})
}

func (a *App) appearanceSection(c *ui.Context, p palette, s *i18n.Strings) {
	card(c, p, func() {
		sectionTitle(c, p, s.Settings.Appearance)

		field(c, p, s.Settings.Theme, "", func() {
			themes := []string{s.Settings.ThemeSystem, s.Settings.ThemeLight, s.Settings.ThemeDark}
			current := indexString(config.Themes, a.theme)
			if current < 0 {
				current = 0
			}
			chosen := current
			segmented(c, p, &chosen, s.Settings.Theme, themes...).OnChange(func() {
				// OnChange runs after the input changed `chosen` and
				// before the view rebuilds, which is exactly where a
				// choice is committed. The appearance changes at once: a
				// theme that needs Save asks a person to imagine it first.
				if chosen >= 0 && chosen < len(config.Themes) {
					a.SetTheme(config.Themes[chosen])
					a.persistSettings()
				}
			})
		})

		field(c, p, s.Settings.Language, s.Settings.LanguageHint, func() {
			labels := make([]string, len(i18n.Languages)+1)
			labels[0] = s.Settings.LanguageSystem
			current := 0
			for i, language := range i18n.Languages {
				labels[i+1] = language.Name()
				if a.languageChosen && language == a.language {
					current = i + 1
				}
			}
			chosen := current
			segmented(c, p, &chosen, s.Settings.Language, labels...).OnChange(func() {
				switch {
				case chosen == 0:
					a.FollowSystemLanguage()
				case chosen > 0 && chosen <= len(i18n.Languages):
					a.SetLanguage(i18n.Languages[chosen-1])
				default:
					return
				}
				a.persistSettings()
			})
		})
	})
}

func (a *App) dataSection(c *ui.Context, p palette, s *i18n.Strings) {
	card(c, p, func() {
		sectionTitle(c, p, s.Settings.Data)

		field(c, p, s.Settings.Refresh, s.Settings.RefreshHint, func() {
			// Off, then the periods a person plausibly wants. One second
			// is the default and is here because the cost was measured
			// rather than assumed: a full scan of this machine takes
			// about 60ms, and the window then idles around 1-2% of one
			// core, so the fastest period does not turn the tool into the
			// load it measures.
			options := []int{0, 1, 2, 5, 10, 30}
			labels := make([]string, len(options))
			on, interval := a.Model.AutoRefresh()
			current := 0
			for i, seconds := range options {
				if seconds == 0 {
					labels[i] = s.Settings.RefreshOff
					continue
				}
				labels[i] = fmt.Sprintf(s.Settings.Seconds, seconds)
				if on && int(interval.Seconds()) == seconds {
					current = i
				}
			}
			// A period that is not on the list - a hand-edited file, or a
			// fractional value - must not read as "off", because that is
			// the one label that says the opposite of what is happening.
			if on && current == 0 {
				current = nearestPeriod(options, interval)
			}
			chosen := current
			ui.Segmented(c, &chosen, labels...).Label(s.Settings.Refresh).
				FontSize(12).Radius(metrics.ControlRadius).OnChange(func() {
				if chosen < 0 || chosen >= len(options) {
					return
				}
				if options[chosen] == 0 {
					a.Model.SetAutoRefresh(false)
				} else {
					a.Model.SetRefreshInterval(secondsOf(options[chosen]))
					a.Model.SetAutoRefresh(true)
				}
				a.autoRefresh, _ = a.Model.AutoRefresh()
				a.persistSettings()
			})
		})
	})
}

func (a *App) aboutSection(c *ui.Context, p palette, s *i18n.Strings) {
	card(c, p, func() {
		sectionTitle(c, p, s.Settings.About)
		version := a.Version
		if version == "" {
			version = "dev"
		}
		rows := [][2]string{
			{s.Settings.Version, version},
			{s.Settings.Platform, runtime.GOOS + "/" + runtime.GOARCH},
			{s.Settings.Build, runtime.Version()},
			{s.Settings.ConfigPath, a.Store.Path},
		}
		for _, row := range rows {
			if row[1] == "" {
				continue
			}
			// The settings file's path is long and is what a person copies
			// to open it; it is shown whole and copyable.
			a.copyableField(c, p, row[0], row[1])
		}

		ui.Divider(c)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				ui.Text(c, s.Settings.Updates).FontSize(12).Bold()
				caption(c, p, s.Settings.UpdatesHint)
			})
			button(c, p, s.Settings.CheckUpdates, func() {
				// The answer belongs to the app, not the page: the update
				// window opens rather than a banner a person can scroll
				// past, and a build without it leaves the button silent.
				if a.CheckUpdates != nil {
					a.CheckUpdates()
				}
			})
		})
	})
}

// persistSettings writes the settings after a change made on this page, so
// that a choice survives the window closing without a Save button.
func (a *App) persistSettings() {
	if a.Store.Path == "" {
		return
	}
	// An app that never loaded a file has no base to keep; defaults carry
	// the window size the file will be validated against.
	base := a.settingsBase
	if base.Window.Width <= 0 {
		base = config.Default()
	}
	if err := a.Store.Save(a.Settings(base)); err != nil {
		a.notifyError(fmt.Sprintf(a.strings.Settings.SaveFailed, err))
	}
}

// indexString finds a value in a list, -1 for none.
func indexString(values []string, want string) int {
	for i, value := range values {
		if value == want {
			return i
		}
	}
	return -1
}

// secondsOf converts a period chosen in whole seconds.
func secondsOf(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

// nearestPeriod returns the index of the listed period closest to the one in
// force. It is only used when nothing matched exactly, so the segmented
// control highlights the period nearest the truth instead of "off".
func nearestPeriod(options []int, interval time.Duration) int {
	seconds := interval.Seconds()
	best, bestGap := 0, 0.0
	for i, option := range options {
		if option == 0 {
			continue
		}
		gap := math.Abs(float64(option) - seconds)
		if bestGap == 0 || gap < bestGap {
			best, bestGap = i, gap
		}
	}
	return best
}
