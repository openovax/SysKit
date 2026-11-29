package main

import (
	"testing"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/desktopui"
	"github.com/openovax/syskit/internal/i18n"
)

// trayLabels is the tray menu's labels, separators left out, as a person
// reads them.
func trayLabels(t *testing.T, language i18n.Language) []string {
	t.Helper()
	view := desktopui.New(desktop.NewModel(), nil, config.Store{})
	view.ApplySettings(config.Config{Language: language.Tag(), Theme: config.ThemeSystem})

	menu := trayMenu(&structWindow{}, view, config.Config{}, &updateCardWindow{view: view})
	var labels []string
	for _, item := range menu.Items() {
		if item.Label != "" {
			labels = append(labels, item.Label)
		}
	}
	return labels
}

func TestTheTrayMenuSpeaksTheChosenLanguage(t *testing.T) {
	// The tray is built in the language the app starts in, and rebuilt by
	// the language change, so it must read the view rather than a constant.
	for _, language := range i18n.Languages {
		t.Run(language.Name(), func(t *testing.T) {
			text := i18n.For(language).Tray
			want := []string{text.Open, text.Settings, text.CheckUpdates, text.Quit}
			got := trayLabels(t, language)
			if len(got) != len(want) {
				t.Fatalf("tray labels = %v, want %v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("tray label %d = %q, want %q", i, got[i], want[i])
				}
			}
			// A menu of the same words in every language would pass the
			// check above, because both sides would be English.
			if language == i18n.Chinese && got[0] == i18n.For(i18n.English).Tray.Open {
				t.Errorf("the Chinese tray still says %q", got[0])
			}
		})
	}
}
