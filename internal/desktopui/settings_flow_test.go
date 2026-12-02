package desktopui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/i18n"
)

// The settings page and the language switch, which are the parts a person
// uses to change the tool rather than to inspect the machine.

func TestSettingsPageIsReachableFromTheSidebar(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Settings")
	h.tester.Frame()

	if tab := h.app.Model.Tab(); tab != desktop.TabSettings {
		t.Fatalf("tab %v, want the settings page", tab)
	}
	// The page groups its settings under headings, so that a person looks
	// for "Appearance" rather than scanning a list of controls.
	for _, want := range []string{"Appearance", "Data", "About", "Theme", "Language"} {
		if !h.hasText(want) {
			t.Errorf("no %q on the settings page: %v", want, h.texts())
		}
	}
}

func TestSettingsPageDoesNotCollect(t *testing.T) {
	// Settings inspects nothing, so a refresh on it must not scan.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabSettings)
	h.app.Model.SetAutoRefresh(true)
	h.tick(t)
	h.tick(t)

	h.system.mu.Lock()
	calls := h.system.processCalls + h.system.fileCalls + h.system.handleCalls
	h.system.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d scans from the settings page, want none", calls)
	}
}

func TestSwitchingLanguageRedrawsEveryLabel(t *testing.T) {
	h := newHarness(t, nil)
	h.click(t, "Settings")
	h.tester.Frame()
	if !h.hasText("Appearance") {
		t.Fatalf("the English page is missing: %v", h.texts())
	}

	h.app.SetLanguage(i18n.Chinese)
	h.tester.Frame()

	for _, want := range []string{"外观", "语言", "关于", "设置"} {
		if !h.hasText(want) {
			t.Errorf("no %q after switching to Chinese: %v", want, h.texts())
		}
	}
	for _, unwanted := range []string{"Appearance", "Language", "About"} {
		if h.hasText(unwanted) {
			t.Errorf("the English label %q survived the switch", unwanted)
		}
	}
	// The sidebar follows too, since it is part of the same frame.
	if !h.hasText("进程") || !h.hasText("端口") {
		t.Errorf("the sidebar did not switch: %v", h.texts())
	}
}

func TestALanguageChangeTellsTheMenuBarToFollow(t *testing.T) {
	// The tray's labels sit outside the window, where the redraw that
	// follows a language change does not reach: the change has to announce
	// itself to whoever built the tray.
	app := New(desktop.NewModel(), nil, config.Store{})
	var notified int
	app.OnLanguageChange = func() { notified++ }

	app.SetLanguage(i18n.Chinese)

	if notified != 1 {
		t.Errorf("the language change notified the menu bar %d times, want 1", notified)
	}
	if got := app.Language(); got != i18n.Chinese {
		t.Errorf("language = %v, want Chinese", got)
	}
}

func TestLanguageAndThemeAreRememberedInTheSettings(t *testing.T) {
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "config.yaml")}
	h := newHarness(t, func(h *harness) { h.app.Store = store })

	h.app.SetLanguage(i18n.Chinese)
	h.app.theme = config.ThemeDark
	h.app.persistSettings()

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Language != "zh-Hans" {
		t.Errorf("language %q, want zh-Hans", loaded.Language)
	}
	if loaded.Theme != config.ThemeDark {
		t.Errorf("theme %q, want dark", loaded.Theme)
	}
}

// Following the system takes the first language this app has, in the
// user's order; English is the fallback when none matches.
func TestPreferredLanguagePicksTheFirstLanguageTheAppHas(t *testing.T) {
	tests := []struct {
		tags []string
		want i18n.Language
	}{
		{[]string{"de-DE", "zh-Hans-CN", "en-US"}, i18n.Chinese},
		{[]string{"de-DE", "en-GB"}, i18n.English},
		{[]string{"fr-FR"}, i18n.English},
		{nil, i18n.English},
	}
	for _, tt := range tests {
		if got := preferredLanguage(tt.tags); got != tt.want {
			t.Errorf("preferredLanguage(%q) = %v, want %v", tt.tags, got, tt.want)
		}
	}
}

// A language nobody chose is saved unset, so the next launch follows the
// user's languages again rather than pinning today's choice.
func TestAnUnchosenLanguageIsSavedAsUnset(t *testing.T) {
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "config.yaml")}
	h := newHarness(t, func(h *harness) { h.app.Store = store })

	h.app.ApplySettings(config.Default())
	h.app.persistSettings()

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Language != "" {
		t.Errorf("language %q, want it left unset", loaded.Language)
	}
}

func TestSettingsRoundTripThroughTheApp(t *testing.T) {
	h := newHarness(t, nil)
	settings := config.Default()
	settings.Theme = config.ThemeLight
	settings.Language = "zh-Hans"
	h.app.ApplySettings(settings)

	if got := h.app.Theme(); got != config.ThemeLight {
		t.Errorf("theme %q, want light", got)
	}
	if got := h.app.Language(); got != i18n.Chinese {
		t.Errorf("language %v, want Chinese", got)
	}
	// What the app reports is what gets saved, so a restart keeps it.
	saved := h.app.Settings(config.Default())
	if saved.Theme != config.ThemeLight || saved.Language != "zh-Hans" {
		t.Errorf("settings %+v, want the theme and language that were applied", saved)
	}
}

func TestAboutShowsTheBuildInformation(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Version = "1.2.3"
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()

	if !h.hasText("1.2.3") {
		t.Errorf("the version is not on the about section: %v", h.texts())
	}
}

// A preference that cannot be saved is reported: a choice that silently
// does not persist is worse than one that is refused.
func TestAFailedSettingsSaveIsReported(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.Store = config.Store{Path: filepath.Join(blocker, "config.yaml")}

	h.app.persistSettings()
	if lastNotice(h.app) == "" {
		t.Fatal("a settings save that failed was not reported")
	}
}
