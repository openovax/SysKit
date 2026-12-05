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
	// A search that kept every row narrowed nothing, so the init root still
	// lifts; one that narrowed the rows says which matched, and a root among
	// them stays a row.
	var matchedPIDs map[int32]bool
	if len(matched) != len(rows) {
		matchedPIDs = make(map[int32]bool, len(matched))
		for _, process := range matched {
			matchedPIDs[process.PID] = true
		}
	}
	return linkProcessTree(ordered, connections, open, matchedPIDs)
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
func linkProcessTree(rows []domain.Process, connections map[int32]int, open []string, matched map[int32]bool) ProcessTree {
	parent := make(map[int32]int32, len(rows))
	for _, process := range rows {
		parent[process.PID] = process.PPID
	}
	looping := processChainsLooping(parent)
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
		if !ok || looping[process.PID] {
			roots = append(roots, node)
			continue
		}
		up.children = append(up.children, node)
	}
	// On Unix one process — launchd or init, always PID 1 — parents
	// everything, so a tree rooted at it has a single row to show. Its
	// children become the roots instead, and each program and service is a
	// top-level row. A root the search matched stays a row, and a root with
	// nothing under it has no children to lift, so a search for launchd or
	// init still answers. Another process that is a root of its own, as a
	// missing parent makes one, does not put launchd back above everything.
	for i, root := range roots {
		if root.row.Process.PID != 1 || matched[1] || len(root.children) == 0 {
			continue
		}
		lifted := make([]*linkNode, 0, len(roots)-1+len(root.children))
		lifted = append(lifted, roots[:i]...)
		lifted = append(lifted, root.children...)
		lifted = append(lifted, roots[i+1:]...)
		roots = lifted
		break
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
	// A lifted root is no longer a row, so opening it would be an order for
	// a folder the outline does not have.
	if len(tree.Open) > 0 {
		kept := tree.Open[:0]
		for _, key := range tree.Open {
			if _, ok := tree.ByKey[key]; ok {
				kept = append(kept, key)
			}
		}
		tree.Open = kept
	}
	return tree
}

// processChainsLooping names the processes whose upward chain repeats a PID
// before it leaves the set, which is what a PID reused as another's parent
// looks like, and what a chain running into such a loop looks like too. One
// pass answers every row: a chain already judged is reused instead of walked
// again.
func processChainsLooping(parent map[int32]int32) map[int32]bool {
	const (
		onPath int8 = iota + 1
		clean
		loops
	)
	state := make(map[int32]int8, len(parent))
	path := make([]int32, 0, 8)
	for start := range parent {
		if state[start] != 0 {
			continue
		}
		path = path[:0]
		verdict := int8(0)
		for at := start; ; {
			switch state[at] {
			case onPath, loops:
				verdict = loops
			case clean:
				verdict = clean
			}
			if verdict != 0 {
				break
			}
			state[at] = onPath
			path = append(path, at)
			up, ok := parent[at]
			if !ok {
				verdict = clean
				break
			}
			at = up
		}
		for _, pid := range path {
			state[pid] = verdict
		}
	}
	looping := make(map[int32]bool)
	for pid, marked := range state {
		if marked == loops {
			looping[pid] = true
		}
	}
	return looping
}
