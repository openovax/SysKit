package desktop

import (
	"strconv"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func loadTree(t *testing.T, rows []domain.Process) *Model {
	t.Helper()
	model := NewModel()
	model.Apply(ProcessesLoadedEvent{
		Gen:    1,
		Result: domain.Result[[]domain.Process]{Data: rows, Complete: true},
	})
	return model
}

func treeNames(nodes []ProcessNode) []string {
	names := make([]string, len(nodes))
	for i, node := range nodes {
		names[i] = node.Row.Process.Name
	}
	return names
}

// Siblings follow the table's order, and an orphan of a missing parent is a
// root rather than a lost row. The init root is lifted even beside the
// orphan: another root does not put it back above everything.
func TestProcessTreeLinksChildrenInTableOrder(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 10, PPID: 1, Name: "a", CPUPercent: 5},
		{PID: 20, PPID: 1, Name: "b", CPUPercent: 9},
		{PID: 11, PPID: 10, Name: "a1", CPUPercent: 1},
		{PID: 30, PPID: 999, Name: "orphan", CPUPercent: 2},
	})
	tree := model.ProcessTree()
	if tree.Total != 5 {
		t.Errorf("Total = %d, want 5", tree.Total)
	}
	// The default order is CPU, heaviest first: of the roots, the orphan
	// outranks init, and init's children follow it in their own order.
	if got, want := treeNames(tree.Roots), []string{"orphan", "b", "a"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
	if _, ok := tree.ByKey["1"]; ok {
		t.Error("the lifted root is still a row")
	}
	if got, want := treeNames(tree.ByKey["10"].Children), []string{"a1"}; !equalStrings(got, want) {
		t.Errorf("a children = %q, want %q", got, want)
	}
}

// Processes equal on the sort key keep one order: a tree that reshuffled
// its siblings every refresh would be unreadable.
func TestProcessTreeBreaksTiesByPID(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 30, PPID: 1, Name: "c", CPUPercent: 2},
		{PID: 10, PPID: 1, Name: "a", CPUPercent: 2},
		{PID: 20, PPID: 1, Name: "b", CPUPercent: 2},
	})
	tree := model.ProcessTree()
	if got, want := treeNames(tree.Roots), []string{"a", "b", "c"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
}

// The one init root is lifted: its children are the rows, so the tree does
// not open with launchd or init alone above everything.
func TestProcessTreeLiftsTheSingleInitRoot(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 10, PPID: 1, Name: "shell"},
		{PID: 40, PPID: 1, Name: "unrelated"},
		{PID: 11, PPID: 10, Name: "builder"},
	})
	tree := model.ProcessTree()
	if tree.Total != 4 {
		t.Errorf("Total = %d, want every process counted", tree.Total)
	}
	if got, want := treeNames(tree.Roots), []string{"shell", "unrelated"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want init's children %q", got, want)
	}
	if _, ok := tree.ByKey["1"]; ok {
		t.Error("the lifted root is still a row")
	}
	if got, want := treeNames(tree.ByKey["10"].Children), []string{"builder"}; !equalStrings(got, want) {
		t.Errorf("shell children = %q, want %q", got, want)
	}
}

// A root with nothing under it is what there is to show: it stays a row.
func TestProcessTreeKeepsALoneRoot(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
	})
	tree := model.ProcessTree()
	if got, want := treeNames(tree.Roots), []string{"init"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
}

// A parent chain that loops back, as a reused PID makes it look, must not
// hang the page: the processes of the loop become roots.
func TestProcessTreeBreaksALoop(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 2, PPID: 3, Name: "two"},
		{PID: 3, PPID: 2, Name: "three"},
	})
	tree := model.ProcessTree()
	if tree.Total != 3 {
		t.Errorf("Total = %d, want 3", tree.Total)
	}
	if len(tree.Roots) != 3 {
		t.Errorf("%d roots, want every process of the loop at the top", len(tree.Roots))
	}
}

// A chain that runs into a loop repeats a PID as surely as the loop does, so
// everything above the loop is a root too: attaching any of them would nest
// the cycle inside itself.
func TestProcessTreeBreaksTheChainsAboveALoop(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 2, PPID: 3, Name: "two"},
		{PID: 3, PPID: 2, Name: "three"},
		{PID: 4, PPID: 3, Name: "four"},
		{PID: 5, PPID: 4, Name: "five"},
	})
	tree := model.ProcessTree()
	if len(tree.Roots) != 5 {
		t.Errorf("%d roots, want every chain above the loop at the top: %q", len(tree.Roots), treeNames(tree.Roots))
	}
	for _, pid := range []int32{2, 3, 4, 5} {
		if node, ok := tree.ByKey[strconv.FormatInt(int64(pid), 10)]; !ok || len(node.Children) != 0 {
			t.Errorf("PID %d is not a childless root: %+v", pid, node)
		}
	}
}

// A search keeps the ancestors of a match, and names them so the page can
// open the path to it. The lifted init root is no longer a row, so it is
// not named.
func TestProcessTreeKeepsTheAncestorsOfAMatch(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 10, PPID: 1, Name: "shell"},
		{PID: 11, PPID: 10, Name: "builder"},
		{PID: 40, PPID: 1, Name: "unrelated"},
	})
	model.SetSearch("builder")
	tree := model.ProcessTree()
	if tree.Total != 3 {
		t.Errorf("Total = %d, want the match and its two ancestors", tree.Total)
	}
	if got, want := treeNames(tree.Roots), []string{"shell"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
	if got, want := treeNames(tree.ByKey["10"].Children), []string{"builder"}; !equalStrings(got, want) {
		t.Errorf("shell children = %q, want %q", got, want)
	}
	opened := make(map[string]bool, len(tree.Open))
	for _, key := range tree.Open {
		opened[key] = true
	}
	if opened["1"] || !opened["10"] {
		t.Errorf("Open = %v, want only the ancestors the tree still has", tree.Open)
	}
}

// Searching for the init root itself still answers: there is no child to
// lift, so the root is the row.
func TestProcessTreeShowsTheInitRootWhenItMatches(t *testing.T) {
	model := loadTree(t, []domain.Process{
		{PID: 1, PPID: 0, Name: "init"},
		{PID: 10, PPID: 1, Name: "shell"},
	})
	model.SetSearch("init")
	tree := model.ProcessTree()
	if got, want := treeNames(tree.Roots), []string{"init"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
}
