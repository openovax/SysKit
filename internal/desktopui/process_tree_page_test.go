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

// The single init root is lifted: its children are the rows, and the root
// itself — launchd or init — is not a row above them.
func TestProcessTreeLiftsTheSingleInitRoot(t *testing.T) {
	h := loadProcessTree(t)
	if !h.hasText("shell") {
		t.Errorf("init's child is not shown: %v", h.texts())
	}
	if h.hasText("init") {
		t.Errorf("the lifted root is still a row: %v", h.texts())
	}
	if h.hasText("builder") {
		t.Errorf("a grandchild shows while its folder is folded: %v", h.texts())
	}
}

// Another root does not put the init root back at the top: its child stays a
// row of its own, and no branch is opened for the person.
func TestProcessTreeLeavesSeveralRootsFolded(t *testing.T) {
	h := newHarness(t, nil)
	h.app.viewAsTree = true
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{
				{PID: 1, Name: "init"},
				{PID: 2, Name: "orphan", PPID: 999},
				{PID: 3, PPID: 1, Name: "child"},
			},
		},
	})
	h.tester.Frame()
	for _, name := range []string{"orphan", "child"} {
		if !h.hasText(name) {
			t.Errorf("%s is not shown: %v", name, h.texts())
		}
	}
	if h.hasText("init") {
		t.Errorf("the lifted root is a row beside another root: %v", h.texts())
	}
}

// Opening a top-level program shows its children, and folding it hides them
// again.
func TestProcessTreeOpensAndFoldsAProgram(t *testing.T) {
	h := loadProcessTree(t)
	if h.hasText("builder") {
		t.Fatalf("a folded program shows its child: %v", h.texts())
	}

	h.app.processesTree.Open.Add("10")
	h.tester.Frame()
	if !h.hasText("builder") {
		t.Errorf("opening the program did not show its child: %v", h.texts())
	}

	h.app.processesTree.Open.Remove("10")
	h.tester.Frame()
	if h.hasText("builder") {
		t.Errorf("folding the program left its child shown: %v", h.texts())
	}
}

// A cleared search folds what it opened: the tree returns to the root the
// person had open, not to every branch the last search passed through.
func TestClearingASearchFoldsWhatItOpened(t *testing.T) {
	h := loadProcessTree(t)
	h.app.Model.SetSearch("builder")
	h.tester.Frame()
	if !h.hasText("builder") {
		t.Fatalf("the searched tree does not show the match: %v", h.texts())
	}

	h.app.Model.SetSearch("")
	h.tester.Frame()
	if !h.hasText("shell") {
		t.Errorf("the program is missing after the search cleared: %v", h.texts())
	}
	if h.hasText("init") {
		t.Errorf("the lifted root came back as a row: %v", h.texts())
	}
	if h.hasText("builder") {
		t.Errorf("the cleared search left its folders open: %v", h.texts())
	}
}

// The Tree button opens on the programs behind the one root, not that root.
func TestTheTreeButtonShowsTheProgramsBehindOneRoot(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{
				{PID: 1, Name: "init"},
				{PID: 10, PPID: 1, Name: "shell"},
			},
		},
	})
	h.tester.Frame()
	if err := h.tester.Click("Tree"); err != nil {
		t.Fatalf("clicking Tree: %v", err)
	}
	h.tester.Frame()
	if !h.hasText("shell") {
		t.Errorf("the program is missing from the tree: %v", h.texts())
	}
	if h.hasText("init") {
		t.Errorf("the lifted root is still a row: %v", h.texts())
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
	for _, name := range []string{"shell", "builder"} {
		if !h.hasText(name) {
			t.Errorf("%s is missing from the searched tree: %v", name, h.texts())
		}
	}
	if h.hasText("init") {
		t.Errorf("the lifted root is a row in the searched tree: %v", h.texts())
	}
}

// The heading counts what the tree holds: the lifted root is not one of its
// rows, and the list still counts every process.
func TestTheTreeCountLeavesOutTheLiftedRoot(t *testing.T) {
	h := loadProcessTree(t)
	if got := h.app.pageCount(); got != 2 {
		t.Errorf("%d processes counted in the tree, want init's two children", got)
	}
	h.app.viewAsTree = false
	h.tester.Frame()
	if got := h.app.pageCount(); got != 3 {
		t.Errorf("%d processes counted in the list, want all three", got)
	}
}
