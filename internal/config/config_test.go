package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func storeIn(t *testing.T, dir string) Store {
	t.Helper()
	return Store{Path: filepath.Join(dir, "syskit", "config.yaml")}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	store := storeIn(t, t.TempDir())
	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if config != Default() {
		t.Errorf("config %+v, want the defaults %+v", config, Default())
	}
	if _, err := os.Stat(store.Path); !errors.Is(err, os.ErrNotExist) {
		t.Error("Load created the file; reading must not write")
	}
}

func TestLoadReadsEverySetting(t *testing.T) {
	dir := t.TempDir()
	store := storeIn(t, dir)
	writeFile(t, store.Path, strings.Join([]string{
		"auto_refresh: true",
		"refresh_interval: 1500ms",
		"tab: ports",
		"window:",
		"  width: 900",
		"  height: 600",
		"",
	}, "\n"))

	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !config.AutoRefresh {
		t.Error("auto_refresh not read")
	}
	if got, want := config.RefreshInterval.Duration(), 1500*time.Millisecond; got != want {
		t.Errorf("interval %v, want %v", got, want)
	}
	if config.Tab != "ports" {
		t.Errorf("tab %q, want ports", config.Tab)
	}
	if config.Window.Width != 900 || config.Window.Height != 600 {
		t.Errorf("window %dx%d, want 900x600", config.Window.Width, config.Window.Height)
	}
}

func TestLoadFillsMissingSettingsWithDefaults(t *testing.T) {
	store := storeIn(t, t.TempDir())
	writeFile(t, store.Path, "tab: processes\n")

	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	defaults := Default()
	if config.Tab != "processes" {
		t.Errorf("tab %q, want processes", config.Tab)
	}
	if config.RefreshInterval != defaults.RefreshInterval {
		t.Errorf("interval %v, want the default %v", config.RefreshInterval.Duration(), defaults.RefreshInterval.Duration())
	}
	if config.Window != defaults.Window {
		t.Errorf("window %+v, want the default %+v", config.Window, defaults.Window)
	}
}

func TestLoadTreatsAnEmptyFileAsDefaults(t *testing.T) {
	store := storeIn(t, t.TempDir())
	writeFile(t, store.Path, "")

	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if config != Default() {
		t.Errorf("config %+v, want the defaults", config)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	store := storeIn(t, t.TempDir())
	writeFile(t, store.Path, "auto_refresh: true\nrefersh_interval: 2s\n")

	_, err := store.Load()
	if err == nil {
		t.Fatal("an unknown key was accepted")
	}
	if !strings.Contains(err.Error(), "refersh_interval") {
		t.Errorf("error %q does not name the offending key", err)
	}
}

func TestLoadRejectsMalformedAndOutOfRangeValues(t *testing.T) {
	tests := map[string]string{
		"not yaml":              "auto_refresh: [true\n",
		"duration without unit": "refresh_interval: 2\n",
		"interval too short":    "refresh_interval: 10ms\n",
		"interval too long":     "refresh_interval: 10m\n",
		"window too narrow":     "window: {width: 100, height: 700}\n",
		"window too tall":       "window: {width: 900, height: 99999}\n",
		"blank tab":             "tab: \"  \"\n",
		"wrong type":            "auto_refresh: sure\n",
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			store := storeIn(t, t.TempDir())
			writeFile(t, store.Path, content)
			if _, err := store.Load(); err == nil {
				t.Fatalf("%q was accepted", content)
			}
		})
	}
}

func TestLoadRejectsAnOversizedFileWithoutReadingIt(t *testing.T) {
	store := storeIn(t, t.TempDir())
	if err := os.MkdirAll(filepath.Dir(store.Path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file, err := os.Create(store.Path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := file.Truncate(MaxFileSize + 1); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	file.Close()

	_, err = store.Load()
	if err == nil {
		t.Fatal("an oversized file was read")
	}
	if !strings.Contains(err.Error(), "limit") {
		t.Errorf("error %q does not mention the limit", err)
	}
}

func TestLoadRejectsADirectory(t *testing.T) {
	store := storeIn(t, t.TempDir())
	if err := os.MkdirAll(store.Path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("a directory was read as a settings file")
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	store := storeIn(t, t.TempDir())
	want := Config{
		AutoRefresh:     true,
		RefreshInterval: Duration(3 * time.Second),
		Tab:             "handles",
		Theme:           ThemeDark,
		Language:        "zh-Hans",
		Window:          Window{Width: 1000, Height: 700},
	}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != want {
		t.Errorf("round trip %+v, want %+v", got, want)
	}
}

func TestSaveWritesADurationPeopleCanRead(t *testing.T) {
	store := storeIn(t, t.TempDir())
	if err := store.Save(Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(data), "refresh_interval: 2s") {
		t.Errorf("file does not say \"2s\":\n%s", data)
	}
}

func TestSaveRefusesInvalidSettingsAndKeepsTheOldFile(t *testing.T) {
	store := storeIn(t, t.TempDir())
	if err := store.Save(Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	before, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	broken := Default()
	broken.Window.Width = 1
	if err := store.Save(broken); err == nil {
		t.Fatal("Save accepted a window below the minimum")
	}
	after, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("file changed by a refused save:\n%s", after)
	}
}

func TestSaveIsAtomicAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	store := storeIn(t, dir)
	if err := store.Save(Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	updated := Default()
	updated.Tab = "files"
	if err := store.Save(updated); err != nil {
		t.Fatalf("Save: %v", err)
	}

	entries, err := os.ReadDir(filepath.Dir(store.Path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "config.yaml" {
			t.Errorf("left %q behind", entry.Name())
		}
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" {
		// Windows reports synthesized permissions, not the mode given to
		// os.WriteFile, so only Unix can assert the private mode.
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("mode %o, want 600", mode)
		}
	}
}

func TestSaveReplacesTheFileRatherThanAppending(t *testing.T) {
	store := storeIn(t, t.TempDir())
	if err := store.Save(Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	short := Default()
	if err := store.Save(short); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if strings.Count(string(data), "tab:") != 1 {
		t.Errorf("file has repeated keys:\n%s", data)
	}
}

func TestStoreWithoutPathFails(t *testing.T) {
	store := Store{}
	if _, err := store.Load(); err == nil {
		t.Error("Load without a path accepted")
	}
	if err := store.Save(Default()); err == nil {
		t.Error("Save without a path accepted")
	}
}

func TestDefaultStoreIsUnderTheUserConfigurationDirectory(t *testing.T) {
	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatalf("UserConfigDir: %v", err)
	}
	if !strings.HasPrefix(store.Path, dir) {
		t.Errorf("path %q is not under %q", store.Path, dir)
	}
	if !strings.HasSuffix(store.Path, filepath.Join("syskit", "config.yaml")) {
		t.Errorf("path %q does not end with syskit/config.yaml", store.Path)
	}
}

func TestThemeAndLanguageRoundTrip(t *testing.T) {
	for _, theme := range Themes {
		store := storeIn(t, t.TempDir())
		config := Default()
		config.Theme = theme
		config.Language = "zh-Hans"
		if err := store.Save(config); err != nil {
			t.Fatalf("Save %s: %v", theme, err)
		}
		got, err := store.Load()
		if err != nil {
			t.Fatalf("Load %s: %v", theme, err)
		}
		if got.Theme != theme || got.Language != "zh-Hans" {
			t.Errorf("theme %q language %q, want %q and zh-Hans", got.Theme, got.Language, theme)
		}
	}
}

func TestAnOlderFileWithoutThemeFollowsTheSystem(t *testing.T) {
	// A file written before themes existed must keep working, and must not
	// be read as "no theme at all".
	store := storeIn(t, t.TempDir())
	writeFile(t, store.Path, "auto_refresh: false\ntab: ports\n")

	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if config.Theme != ThemeSystem {
		t.Errorf("theme %q, want %q for a file without one", config.Theme, ThemeSystem)
	}
}

func TestAnUnknownThemeOrLanguageIsRefused(t *testing.T) {
	tests := map[string]string{
		"theme":    "theme: neon\n",
		"language": "language: klingon\n",
	}
	for what, content := range tests {
		t.Run(what, func(t *testing.T) {
			store := storeIn(t, t.TempDir())
			writeFile(t, store.Path, content)
			if _, err := store.Load(); err == nil {
				t.Fatalf("%q was accepted", content)
			}
		})
	}
}

func TestAnEmptyLanguageMeansFollowTheSystem(t *testing.T) {
	store := storeIn(t, t.TempDir())
	writeFile(t, store.Path, "language: \"\"\n")
	config, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if config.Language != "" {
		t.Errorf("language %q, want empty for the system's own", config.Language)
	}
}
