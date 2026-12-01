package desktopui

import (
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/desktop"
)

// A page that has never collected shows what to do, or the shape of what is
// coming. It must never look like a machine with nothing on it.

func TestAFreshOverviewExplainsItself(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	if !h.hasText("Refresh to summarize this machine.") {
		t.Errorf("a fresh overview does not say what to do: %v", h.texts())
	}
}

func TestALoadingOverviewDrawsTheShapeOfTheSummary(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabOverview)
	// A collection that has started and not finished: the skeleton, not an
	// empty window and not a spinner with nothing behind it.
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindOverview, Gen: 1})
	h.tester.Frame()

	// The skeleton is drawn as placeholder bars, which carry no text: what
	// matters is that the page does not claim there is nothing.
	for _, text := range h.texts() {
		if strings.Contains(text, "Refresh to summarize") {
			t.Errorf("a loading overview asks to be refreshed: %v", h.texts())
		}
	}
}

func TestAFreshPageWithNoRowsSaysNothingWasCollected(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()

	if !h.hasText("Nothing collected yet") {
		t.Errorf("an uncollected page does not say so: %v", h.texts())
	}
	if !h.hasText("Refresh to load.") {
		t.Errorf("an uncollected page does not say what to do: %v", h.texts())
	}
}

func TestTheFilesPageAsksBeforeItCollects(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()

	h.system.mu.Lock()
	calls := h.system.fileCalls
	h.system.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d file scans before a question, want none", calls)
	}
	if !h.hasText("Ask a question") {
		t.Errorf("the Files page does not explain itself: %v", h.texts())
	}
}

func TestTheFilesPageOffersAChooserAsWellAsATypedPath(t *testing.T) {
	// Typing a path is the exception; pointing at a file is what people do.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()

	if !h.hasText("Choose…") {
		t.Errorf("the Files page has no way to pick a file: %v", h.texts())
	}
}

func TestTheMergedFilesPageOffersTheHandleQuestion(t *testing.T) {
	// Handles were their own page; they are the third question of the
	// merged one, which asks for a PID and loads that process's handles.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()
	// Choosing the third question is what a person does; the view copies
	// the switch into its own state on the frame after.
	if err := h.tester.Click("What a process holds as handles"); err != nil {
		t.Fatalf("click the handle question: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()
	if !h.hasText("Process ID") {
		t.Errorf("the handle question does not ask for a PID: %v", h.texts())
	}
}

func TestAnEmptySearchExplainsItselfInTheReadersWords(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen:    1,
		Result: processesResult(),
	})
	h.app.Model.SetSearch("nothing-matches-this")
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Nothing matches") {
		t.Errorf("an empty search does not say so: %v", h.texts())
	}
	if !strings.Contains(texts, "nothing-matches-this") {
		t.Errorf("the empty search does not name what was searched for: %v", h.texts())
	}
}

func TestALoadingTableShowsPlaceholderRowsNotAnEmptyState(t *testing.T) {
	// A page says one thing at a time: while it loads it shows placeholder
	// rows, not "nothing collected yet", which would read as a
	// contradiction.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabPorts)
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindPorts, Gen: 1})
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if strings.Contains(texts, "Nothing collected yet") {
		t.Errorf("a loading table says nothing was collected: %v", h.texts())
	}
	if strings.Contains(texts, "点击刷新") || strings.Contains(texts, "Refresh to load") {
		t.Errorf("a loading table asks to be refreshed: %v", h.texts())
	}
	if !strings.Contains(texts, "Loading") && !strings.Contains(texts, "加载中") {
		t.Errorf("a loading table does not say it is loading: %v", h.texts())
	}
}
