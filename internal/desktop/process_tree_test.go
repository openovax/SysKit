package desktop

import (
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
// root rather than a lost row.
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
	// outranks init, and init's children put b before a.
	if got, want := treeNames(tree.Roots), []string{"orphan", "init"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
	init := tree.ByKey["1"]
	if got, want := treeNames(init.Children), []string{"b", "a"}; !equalStrings(got, want) {
		t.Errorf("init children = %q, want %q", got, want)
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
	if got, want := treeNames(tree.ByKey["1"].Children), []string{"a", "b", "c"}; !equalStrings(got, want) {
		t.Errorf("init children = %q, want %q", got, want)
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

// A search keeps the ancestors of a match, and names them so the page can
// open the path to it.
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
	if got, want := treeNames(tree.Roots), []string{"init"}; !equalStrings(got, want) {
		t.Errorf("roots = %q, want %q", got, want)
	}
	if got, want := treeNames(tree.ByKey["1"].Children), []string{"shell"}; !equalStrings(got, want) {
		t.Errorf("init children = %q, want %q", got, want)
	}
	if got, want := treeNames(tree.ByKey["10"].Children), []string{"builder"}; !equalStrings(got, want) {
		t.Errorf("shell children = %q, want %q", got, want)
	}
	opened := make(map[string]bool, len(tree.Open))
	for _, key := range tree.Open {
		opened[key] = true
	}
	if !opened["1"] || !opened["10"] {
		t.Errorf("Open = %v, want the ancestors of the match", tree.Open)
	}
}
