package desktopui

import (
	"reflect"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// A page's derived data is rebuilt only when what it derives from changes.
//
// The port tree is the expensive one: it reads every port and every process,
// groups them by application package and sorts the result. Doing that in
// every frame made a pointer moving across the window rebuild it dozens of
// times a second. This cache holds the last tree with a copy of the inputs
// it came from, and compares them by reference first and by value only when
// the references differ.

// portTreeCache holds the tree the port page last built.
type portTreeCache struct {
	tree      service.PortTree
	byKey     map[string]service.PortNode
	ports     []domain.Port
	processes []domain.Process
	search    string
	filled    bool
}

// stale reports whether the cached tree no longer matches the inputs.
//
// It decides from the inputs alone, before the tree is built: a cache that
// compared against a freshly built tree would have paid the cost it exists to
// avoid on every frame. The collection slices are compared by identity, which
// is sound because a refresh installs a new slice; the search text is
// compared by value, because it changes per keystroke while the rows stay
// put.
func (c *portTreeCache) stale(ports []domain.Port, processes []domain.Process, search string) bool {
	if !c.filled {
		return true
	}
	if c.search != search {
		return true
	}
	return !sameIdentity(c.ports, ports) || !sameIdentity(c.processes, processes)
}

// sameRows reports whether a tree presents the rows the cached one does, in
// the same order: the keys the outline holds, which is all its row cache
// depends on. Values may differ - a port's state, a process's label - and
// still draw over the same rows, so a refresh that changes only them need
// not make the outline walk its open folders again.
func (c *portTreeCache) sameRows(tree service.PortTree) bool {
	if !c.filled {
		return false
	}
	return sameNodeKeys(c.tree.Roots, tree.Roots)
}

func sameNodeKeys(a, b []service.PortNode) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || !sameNodeKeys(a[i].Children, b[i].Children) {
			return false
		}
	}
	return true
}

// store keeps a tree with the inputs it came from.
func (c *portTreeCache) store(tree service.PortTree, ports []domain.Port, processes []domain.Process, search string) {
	c.tree = tree
	c.byKey = indexNodes(tree)
	c.ports = ports
	c.processes = processes
	c.search = search
	c.filled = true
}

// processTreeCache holds the process tree the page last built, with the
// inputs it came from, so a frame that changes none of them does not walk the
// processes again.
type processTreeCache struct {
	tree   desktop.ProcessTree
	rows   []domain.Process
	search string
	order  desktop.SortOrder
	filled bool
}

func (c *processTreeCache) stale(rows []domain.Process, search string, order desktop.SortOrder) bool {
	if !c.filled || c.search != search || c.order != order {
		return true
	}
	return !sameIdentity(c.rows, rows)
}

// sameRoots reports whether the tree presents the rows the cached one does,
// in the same order: only then may the outline keep the rows it holds.
func (c *processTreeCache) sameRoots(tree desktop.ProcessTree) bool {
	if !c.filled {
		return false
	}
	return sameProcessNodeKeys(c.tree.Roots, tree.Roots)
}

func sameProcessNodeKeys(a, b []desktop.ProcessNode) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || !sameProcessNodeKeys(a[i].Children, b[i].Children) {
			return false
		}
	}
	return true
}

func (c *processTreeCache) store(tree desktop.ProcessTree, rows []domain.Process, search string, order desktop.SortOrder) {
	c.tree = tree
	c.rows = rows
	c.search = search
	c.order = order
	c.filled = true
}

// sameIdentity reports whether two slices are the same collection: same
// length and same first element's address, which is what a replaced
// collection changes. An empty slice is compared by length alone.
func sameIdentity[T any](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer()
}
