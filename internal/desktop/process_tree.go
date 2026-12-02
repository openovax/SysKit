package desktop

import (
	"slices"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// ProcessNode is one row of the process tree: a process and the processes it
// started. Key is the process's identity, stable across a refresh, so that a
// table's selection and its open folders follow their rows.
type ProcessNode struct {
	Key      string
	Row      ProcessRow
	Children []ProcessNode
}

// ProcessTree is the process page as a parent/child tree.
type ProcessTree struct {
	Roots []ProcessNode
	// ByKey indexes every node, for the cells a row draws.
	ByKey map[string]ProcessNode
	// Total is how many processes the tree holds: what a search narrowed it
	// to, groups aside.
	Total int
	// Open lists the branches a search should show because a match sits
	// under them. It is empty without a search.
	Open []string
}

// ProcessTree arranges the processes into a tree by parent, filtered and
// ordered like the table. A search keeps the ancestors of every match, and
// names them in Open, so a matched process is not lost inside a folder the
// search itself would have hidden.
func (m *Model) ProcessTree() ProcessTree {
	m.mu.Lock()
	rows := m.processes.Rows
	query := m.query()
	order := m.processOrder()
	connections := m.processConnections
	m.mu.Unlock()

	matched := service.FilterProcesses(rows, query)
	keep := matched
	var open []string
	if len(matched) != len(rows) {
		keep, open = withProcessAncestors(rows, matched)
	}
	ordered := append([]domain.Process(nil), keep...)
	if order.Column != "" && len(ordered) > 1 {
		slices.SortStableFunc(ordered, func(a, b domain.Process) int {
			if compared := processCompare(a, b, order, connections); compared != 0 {
				return compared
			}
			// Equal keys keep one order across frames: the platform's list
			// order need not be stable, and a tree that reshuffles its
			// siblings on every refresh is one nobody can read.
			switch {
			case a.PID < b.PID:
				return -1
			case a.PID > b.PID:
				return 1
			}
			return 0
		})
	}
	return linkProcessTree(ordered, connections, open)
}

func processCompare(a, b domain.Process, order SortOrder, connections map[int32]int) int {
	less, known := processLess(a, b, order.Column, connections)
	if !known {
		return 0
	}
	if less {
		if order.Descending {
			return 1
		}
		return -1
	}
	greater, _ := processLess(b, a, order.Column, connections)
	if greater {
		if order.Descending {
			return -1
		}
		return 1
	}
	return 0
}

// withProcessAncestors keeps the matched processes and their parents, all the
// way to a root, and names the ancestors so a search can open them.
func withProcessAncestors(rows []domain.Process, matched []domain.Process) ([]domain.Process, []string) {
	byPID := make(map[int32]domain.Process, len(rows))
	for _, process := range rows {
		byPID[process.PID] = process
	}
	kept := make(map[int32]domain.Process, len(matched))
	for _, process := range matched {
		kept[process.PID] = process
	}
	open := make(map[string]struct{}, len(matched))
	for _, process := range matched {
		walked := make(map[int32]bool)
		pid := process.PPID
		for steps := 0; steps <= len(rows) && !walked[pid]; steps++ {
			walked[pid] = true
			parent, ok := byPID[pid]
			if !ok {
				break
			}
			kept[parent.PID] = parent
			open[processIdentity(parent)] = struct{}{}
			pid = parent.PPID
		}
	}
	// Keep the list's own order: a map walk would shuffle the rows, and
	// the tree's siblings would follow it.
	out := make([]domain.Process, 0, len(kept))
	for _, process := range rows {
		if _, ok := kept[process.PID]; ok {
			out = append(out, process)
		}
	}
	keys := make([]string, 0, len(open))
	for key := range open {
		keys = append(keys, key)
	}
	return out, keys
}

// linkProcessTree attaches each process to its parent. The rows arrive
// already ordered, so appending children in that order keeps siblings in the
// table's order, and the roots too. A parent that is missing from the set, or
// a chain that loops back, makes the process a root: a tree must not lose a
// process or loop forever.
func linkProcessTree(rows []domain.Process, connections map[int32]int, open []string) ProcessTree {
	parent := make(map[int32]int32, len(rows))
	for _, process := range rows {
		parent[process.PID] = process.PPID
	}
	type linkNode struct {
		key      string
		row      ProcessRow
		children []*linkNode
	}
	nodes := make(map[int32]*linkNode, len(rows))
	for _, process := range rows {
		identity := processIdentity(process)
		nodes[process.PID] = &linkNode{
			key: identity,
			row: ProcessRow{
				Key:              identity,
				Identity:         identity,
				Process:          process,
				Connections:      connections[process.PID],
				ConnectionsKnown: connections != nil,
			},
		}
	}
	roots := make([]*linkNode, 0, len(rows))
	for _, process := range rows {
		node := nodes[process.PID]
		up, ok := nodes[process.PPID]
		if !ok || up == node || processChainLoops(parent, process.PID) {
			roots = append(roots, node)
			continue
		}
		up.children = append(up.children, node)
	}

	tree := ProcessTree{
		Total: len(rows),
		ByKey: make(map[string]ProcessNode, len(rows)),
		Open:  open,
	}
	var build func(node *linkNode) ProcessNode
	build = func(node *linkNode) ProcessNode {
		out := ProcessNode{Key: node.key, Row: node.row}
		for _, child := range node.children {
			out.Children = append(out.Children, build(child))
		}
		return out
	}
	for _, root := range roots {
		tree.Roots = append(tree.Roots, build(root))
	}
	var index func(node ProcessNode)
	index = func(node ProcessNode) {
		tree.ByKey[node.Key] = node
		for _, child := range node.Children {
			index(child)
		}
	}
	for _, root := range tree.Roots {
		index(root)
	}
	return tree
}

// processChainLoops reports whether walking up from pid meets the same
// process twice, which is what a PID reused as another's parent looks like.
func processChainLoops(parent map[int32]int32, pid int32) bool {
	walked := make(map[int32]bool, 8)
	at := pid
	for steps := 0; steps <= len(parent); steps++ {
		if walked[at] {
			return true
		}
		walked[at] = true
		up, ok := parent[at]
		if !ok {
			return false
		}
		at = up
	}
	return true
}
