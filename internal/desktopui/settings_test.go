package desktopui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"syskit/internal/config"
	"syskit/internal/desktop"
	"syskit/internal/export"
)

func TestApplySettingsSetsModelAndSaves(t *testing.T) {
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "syskit", "config.yaml")}

	h := newHarness(t, func(h *harness) { h.app.Store = store })
	settings := config.Default()
	settings.AutoRefresh = true
	settings.RefreshInterval = config.Duration(1500 * time.Millisecond)
	settings.Tab = "ports"
	h.app.ApplySettings(settings)

	if on, interval := h.app.Model.AutoRefresh(); !on || interval != 1500*time.Millisecond {
		t.Errorf("auto-refresh %v every %v, want on every 1.5s", on, interval)
	}
	if tab := h.app.Model.Tab(); tab != desktop.TabPorts {
		t.Errorf("tab %v, want ports", tab)
	}

	// What the app is in round-trips through the file.
	h.app.saveSettings(settings)
	data, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("settings were not saved: %v", err)
	}
	for _, want := range []string{"auto_refresh: true", "refresh_interval: 1.5s", "tab: ports"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved file has no %q:\n%s", want, data)
		}
	}
}

func TestSettingsWithNoStoreAreKeptInMemory(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetAutoRefresh(true)
	settings := h.app.Settings(config.Default())
	if !settings.AutoRefresh {
		t.Error("Settings did not report the model's auto-refresh")
	}
	// Saving with no path must not panic or write anywhere.
	h.app.saveSettings(config.Default())
}

func TestAnUnknownSavedTabOpensTheDefaultPage(t *testing.T) {
	h := newHarness(t, nil)
	settings := config.Default()
	settings.Tab = "nonsense"
	h.app.ApplySettings(settings)
	if tab := h.app.Model.Tab(); tab != desktop.TabOverview {
		t.Errorf("tab %v, want the default overview", tab)
	}
}

func TestExportSpecsCarryTheFieldsTheTablesShow(t *testing.T) {
	// A CSV is what a script consumes. These are the columns the desktop
	// tables and the CLI tables are built from, so a field a person can
	// read on screen is one a script can read from the file.
	tests := map[string][]string{
		"processes":   {"PID", "NAME", "USERNAME", "MEMORY_RSS", "CMDLINE"},
		"ports":       {"PROTOCOL", "LOCAL_PORT", "STATE", "PID", "PROCESS"},
		"connections": {"PROTOCOL", "LOCAL_PORT", "REMOTE_PORT", "STATE", "PID"},
		"files":       {"PID", "PROCESS", "PATH", "FD", "LOCK_STATE"},
		"handles":     {"PID", "PROCESS", "TYPE", "HANDLE_ID", "NAME"},
	}
	got := map[string][]string{
		"processes":   export.Processes().Headers(),
		"ports":       export.Ports().Headers(),
		"connections": export.Connections().Headers(),
		"files":       export.Files().Headers(),
		"handles":     export.Handles().Headers(),
	}
	for name, want := range tests {
		for _, header := range want {
			if !slices.Contains(got[name], header) {
				t.Errorf("%s export has no %s column: %v", name, header, got[name])
			}
		}
	}
}

func TestExportButtonIsNotBuiltOnTheOverview(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Refresh()
	h.settle(t)
	// The overview summarizes; there are no rows to export.
	if err := h.tester.Click("Export CSV"); err == nil {
		t.Error("the overview offered an export")
	}

	h.click(t, "Processes")
	h.tester.Frame()
	if err := h.tester.Click("Export CSV"); err != nil {
		t.Errorf("the process table has no export: %v", err)
	}
}

func TestSettingsPersistAcrossAFreshModel(t *testing.T) {
	dir := t.TempDir()
	store := config.Store{Path: filepath.Join(dir, "config.yaml")}

	first := newHarness(t, func(h *harness) { h.app.Store = store })
	first.app.Model.SetAutoRefresh(true)
	first.app.Model.SetTab(desktop.TabFiles)
	first.app.saveSettings(config.Default())

	// A second run reads what the first wrote.
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	second := newHarness(t, nil)
	second.app.ApplySettings(loaded)
	if on, _ := second.app.Model.AutoRefresh(); !on {
		t.Error("auto-refresh did not survive a restart")
	}
	if tab := second.app.Model.Tab(); tab != desktop.TabFiles {
		t.Errorf("tab %v, want the saved files page", tab)
	}
}
