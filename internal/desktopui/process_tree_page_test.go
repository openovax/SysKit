package desktopui

import (
	"testing"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

func loadProcessTree(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.app.viewAsTree = true
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{
				{PID: 1, Name: "init"},
				{PID: 10, PPID: 1, Name: "shell"},
				{PID: 11, PPID: 10, Name: "builder"},
			},
		},
	})
	h.tester.Frame()
	return h
}

// The page opens folded to its roots, and a person opens the folder they
// want: every process at once is a wall of rows.
func TestProcessTreeOpensFolded(t *testing.T) {
	h := loadProcessTree(t)
	if !h.hasText("init") {
		t.Fatalf("the root is not shown: %v", h.texts())
	}
	if h.hasText("shell") || h.hasText("builder") {
		t.Errorf("a child shows while its folder is folded: %v", h.texts())
	}

	h.app.processesTree.Open.Add("1")
	h.tester.Frame()
	if !h.hasText("shell") {
		t.Errorf("opening the root did not show its child: %v", h.texts())
	}
	if h.hasText("builder") {
		t.Errorf("a grandchild shows while its folder is folded: %v", h.texts())
	}
}

// A cleared search folds what it opened: the tree returns to the roots the
// person left open, not to every branch the last search passed through.
func TestClearingASearchFoldsWhatItOpened(t *testing.T) {
	h := loadProcessTree(t)
	h.app.Model.SetSearch("builder")
	h.tester.Frame()
	if !h.hasText("builder") {
		t.Fatalf("the searched tree does not show the match: %v", h.texts())
	}

	h.app.Model.SetSearch("")
	h.tester.Frame()
	if !h.hasText("init") {
		t.Fatalf("the root is missing after the search cleared: %v", h.texts())
	}
	if h.hasText("shell") || h.hasText("builder") {
		t.Errorf("the cleared search left its folders open: %v", h.texts())
	}
}

// The page opens as the list: a tree folded to its roots shows nothing on a
// Unix where one process parents the rest.
func TestProcessPageOpensAsList(t *testing.T) {
	h := newHarness(t, nil)
	if h.app.viewAsTree {
		t.Fatal("the processes page opens as a tree")
	}
}

// The list shows the same rows flat, for finding one by eye.
func TestProcessListShowsEveryRow(t *testing.T) {
	h := loadProcessTree(t)
	h.app.viewAsTree = false
	h.tester.Frame()
	for _, name := range []string{"init", "shell", "builder"} {
		if !h.hasText(name) {
			t.Errorf("%s is missing from the list: %v", name, h.texts())
		}
	}
}

// A search keeps the ancestors of a match and opens the path to it, so the
// match is not folded away by the search's own grouping.
func TestProcessSearchOpensThePathToAMatch(t *testing.T) {
	h := loadProcessTree(t)
	h.app.Model.SetSearch("builder")
	h.tester.Frame()
	for _, name := range []string{"init", "shell", "builder"} {
		if !h.hasText(name) {
			t.Errorf("%s is missing from the searched tree: %v", name, h.texts())
		}
	}
}
