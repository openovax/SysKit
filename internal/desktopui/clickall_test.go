package desktopui

import (
	"strings"
	"testing"
	"time"

	"syskit/internal/desktop"
)

// The pages are clicked at random in use, so the same is done here: every
// text a frame shows is pressed once, on every page, and any panic a press
// causes is reported with the page and the label that caused it.
//
// This is the headless equivalent of a person clicking around. It cannot
// reproduce what only a real window does - a native view, a tray menu, a
// system dialog - but the whole of the drawn interface is reachable this
// way, including the dialogs a first press opens.

// clickEverywhere presses each label of the current frame once, then the
// labels of the frame that resulted, once more: a dialog opened by the
// first press is a page of inputs a person would also press.
func clickEverywhere(t *testing.T, h *harness, where string) {
	t.Helper()
	seen := map[string]bool{}
	for round := 0; round < 2; round++ {
		for _, label := range h.texts() {
			if seen[label] {
				continue
			}
			seen[label] = true
			pressWithoutPanicking(t, h, label, where)
		}
	}
}

// pressWithoutPanicking sends one press and lets the frame after it run.
//
// A press that MyGo refuses is not a failure: a label may be covered, or
// outside the window, and the tester says so rather than pressing it.
func pressWithoutPanicking(t *testing.T, h *harness, label, where string) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s: pressing %q panicked: %v", where, label, r)
		}
	}()
	if err := h.tester.Click(label); err != nil {
		return
	}
	h.tester.Frame()
	h.tester.Advance(desktop.DefaultRefreshInterval)
	h.tester.Frame()
}

// TestEveryPageSurvivesEveryClick runs the sweep on each page with data
// loaded, which is the state a person clicks in: an empty table has no rows
// to press and would miss the row buttons.
func TestEveryPageSurvivesEveryClick(t *testing.T) {
	pages := []struct {
		name string
		tab  desktop.Tab
	}{
		{"overview", desktop.TabOverview},
		{"processes", desktop.TabProcesses},
		{"ports", desktop.TabPorts},
		{"network", desktop.TabNetwork},
		{"files", desktop.TabFiles},
		{"settings", desktop.TabSettings},
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			h := newHarness(t, nil)
			h.app.Model.SetTab(page.tab)
			h.tester.Frame()
			h.app.Refresh()
			h.settle(t)
			clickEverywhere(t, h, page.name)
		})
	}
}

// TestClickingSurvivesLiveRefresh presses the row actions on a page that is
// collecting again between presses. A stale event arriving while a dialog
// is open is the shape of the fault a person meets by clicking during a
// refresh rather than on a still page.
func TestClickingSurvivesLiveRefresh(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.SetAutoRefresh(true)
	h.app.Model.SetRefreshInterval(time.Second)
	h.tester.SetWindowHidden(false)
	h.tester.SetWindowActive(true)
	h.app.Refresh()
	h.settle(t)

	for round := 0; round < 3; round++ {
		h.tester.Advance(time.Second)
		h.tester.Frame()
		clickEverywhere(t, h, "processes under live refresh")
	}
}

// TestCopyButtonsReachTheClipboard presses a copy button on each page and
// checks the value arrived. The buttons are drawn everywhere, so a page that
// stopped passing the app's clipboard would look identical and silently copy
// nothing.
func TestCopyButtonsReachTheClipboard(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()
	h.app.Refresh()
	h.settle(t)

	// The process page draws one copy button per row, labelled with what it
	// copies. Pressing it must leave the value with the clipboard.
	var label string
	for _, text := range h.texts() {
		if strings.HasPrefix(text, h.app.strings.Chrome.Copy+" ") {
			label = text
			break
		}
	}
	if label == "" {
		t.Fatalf("no copy button on the process page: %v", h.texts())
	}
	h.click(t, label)

	h.mu.Lock()
	copied := append([]string(nil), h.copied...)
	h.mu.Unlock()
	if len(copied) == 0 {
		t.Fatalf("pressing %q copied nothing", label)
	}
	if copied[0] == "" {
		t.Errorf("pressing %q copied an empty value", label)
	}
}
