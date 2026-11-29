package service

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

// PortNode is one row of the port tree.
//
// The tree has three levels because that is how a person reads a machine:
// a program, the processes it runs, and the ports each holds. Grouping by
// program alone hid which of five helpers owned a socket; grouping by
// process alone repeated the program's name on every row. Three levels say
// both, once.
type PortNode struct {
	// Key is unique among the whole tree and stable across a refresh, so
	// that a table's selection and its open folders follow their items.
	Key string
	// Label is the program's or process's name, empty for a leaf, whose
	// address the view names.
	Label string
	// Kind says what the row is, which decides how it is drawn.
	Kind NodeKind
	// Ports is how many ports the row holds, its children included.
	Ports int
	// PID is the process a process row stands for, 0 for an application.
	PID int32
	// PIDs are the processes an application row stands for, in order: a
	// program is a set of processes, and the row says which.
	PIDs []int32
	// Address is a leaf's binding, as a kind the view translates.
	Address AddressKind
	// Interface is the raw address of a leaf bound to a specific one.
	Interface string
	// Port is set for a leaf.
	Port *domain.Port
	// Children are the rows below this one.
	Children []PortNode
}

// NodeKind is what a row of the port tree is.
type NodeKind int

const (
	// NodeApplication groups the processes of one program.
	NodeApplication NodeKind = iota
	// NodeProcess is one process holding ports.
	NodeProcess
	// NodePort is one bound port.
	NodePort
)

// IsLeaf reports whether the row is a port rather than a group.
func (n PortNode) IsLeaf() bool { return n.Kind == NodePort }

// AddressKind is how a port is bound, in the few shapes a person cares
// about. The labels are the view's to translate; the service only decides
// which shape a port is.
type AddressKind int

const (
	// AddressInterface is a specific address, in Interface.
	AddressInterface AddressKind = iota
	// AddressAll is every interface, which the kernel writes as "*" or
	// "0.0.0.0".
	AddressAll
	// AddressLocal is the loopback interface.
	AddressLocal
)

// PortTree is the whole port page as a tree.
type PortTree struct {
	Roots []PortNode
	// Total is how many ports the tree holds, groups aside: what the
	// header counts, so that opening and closing folders does not change
	// the number a person compares between refreshes.
	Total int
	// Applications is how many programs the ports belong to.
	Applications int
}

// BuildPortTree arranges ports into programs, their processes, and the
// ports each process holds.
//
// A port whose owner could not be read still appears, under a program row
// of its own: a socket is worth showing even when the process behind it is
// out of reach, which is common on a machine where the system protects its
// own processes.
func BuildPortTree(ports []domain.Port, processes []domain.Process) PortTree {
	tree := PortTree{Total: len(ports)}
	if len(ports) == 0 {
		return tree
	}

	byPID := make(map[int32]domain.Process, len(processes))
	for _, process := range processes {
		byPID[process.PID] = process
	}

	// The program a port belongs to is its executable's path: two processes
	// called "node" may be different projects, but they are one program.
	type program struct {
		label string
		// ports are the ports each process of the application holds. A
		// process with none is still part of the application: an editor or a
		// browser runs a dozen helpers that hold no socket, and a page about
		// what the application occupies should say so rather than hide them.
		ports map[int32][]domain.Port
		// order is the application's processes, the port holders first, then
		// the rest from the process list, so that a program with many
		// helpers reads as a group with a few busy members.
		order []int32
	}
	programs := make(map[string]*program)
	labels := make(map[int32]string)

	// The applications that hold at least one port are the page's subject: a
	// list of every process on the machine is the processes page.
	held := make(map[string]bool, len(ports))
	for _, port := range ports {
		key, _ := programOf(port, byPID)
		held[key] = true
	}

	for _, port := range ports {
		key, label := programOf(port, byPID)
		entry, ok := programs[key]
		if !ok {
			entry = &program{label: label, ports: make(map[int32][]domain.Port)}
			programs[key] = entry
		}
		if _, seen := entry.ports[port.PID]; !seen {
			entry.ports[port.PID] = nil
			entry.order = append(entry.order, port.PID)
		}
		entry.ports[port.PID] = append(entry.ports[port.PID], port)
		labels[port.PID] = processLabel(port, byPID)
	}

	// Then the rest of each application's processes, from the process list.
	for _, process := range processes {
		if process.PID <= 0 {
			continue
		}
		executable := strings.TrimSpace(process.Executable)
		if executable == "" {
			continue
		}
		application := applicationOf(executable)
		entry, ok := programs[application]
		if !ok {
			// The application holds no port: not this page's subject.
			continue
		}
		if _, already := entry.ports[process.PID]; already {
			continue
		}
		if !held[application] {
			continue
		}
		entry.ports[process.PID] = nil
		entry.order = append(entry.order, process.PID)
		labels[process.PID] = process.Name + " (PID " +
			strconv.FormatInt(int64(process.PID), 10) + ")"
	}
	tree.Applications = len(programs)

	keys := make([]string, 0, len(programs))
	for key := range programs {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		entry := programs[key]
		app := PortNode{
			Key:   "app:" + key,
			Label: entry.label,
			Kind:  NodeApplication,
		}
		// An application that runs one process has no second level worth a
		// click: its process row carries the same name, the same count and
		// the same ports one indent deeper. The ports hang directly under
		// the application, and the process's PID moves to the application's
		// label so nothing is lost.
		single := len(entry.order) == 1
		// The order the grouping built: the port holders first, then the
		// application's other processes, each in PID order among its group.
		pids := entry.order
		for _, pid := range pids {
			group := entry.ports[pid]
			process := PortNode{
				Key:      "proc:" + key + ":" + strconv.FormatInt(int64(pid), 10),
				Label:    labels[pid],
				Kind:     NodeProcess,
				PID:      pid,
				Ports:    len(group),
				Children: portLeaves(group),
			}
			app.Ports += process.Ports
			app.PIDs = append(app.PIDs, process.PID)
			if single && process.Ports > 0 {
				// The PID moves to the application row so that nothing is
				// lost when the process level goes.
				app.PID = process.PID
				app.Children = append(app.Children, process.Children...)
				continue
			}
			app.Children = append(app.Children, process)
		}
		tree.Roots = append(tree.Roots, app)
	}
	return tree
}

// programOf names the application a port belongs to, and a label to show.
//
// The identity is the application package rather than the executable: a
// bundle ships its helpers as separate executables in the same .app, and a
// person thinks of them as one program. Chrome's renderer, its GPU process
// and its main process are one application with one name.
func programOf(port domain.Port, byPID map[int32]domain.Process) (key, label string) {
	if process, ok := byPID[port.PID]; ok {
		executable := strings.TrimSpace(process.Executable)
		if application := applicationOf(executable); application != "" {
			return application, applicationLabel(application, process.Name)
		}
		if name := strings.TrimSpace(process.Name); name != "" {
			return "name:" + name, name
		}
	}
	// The port carries its owner's executable when the listing could read
	// it, which is what groups a bundle's helpers under one application
	// whether or not the process list was loaded.
	if executable := strings.TrimSpace(port.Executable); executable != "" {
		if application := applicationOf(executable); application != "" {
			return application, applicationLabel(application, port.Process)
		}
	}
	if name := strings.TrimSpace(port.Process); name != "" {
		return "name:" + name, name
	}
	if port.PID != 0 {
		return "pid:" + strconv.FormatInt(int64(port.PID), 10), ""
	}
	return "owner:unknown", ""
}

// applicationOf finds the application an executable belongs to.
//
// A bundle is the unit a person names: "/Applications/Google
// Chrome.app/Contents/MacOS/Google Chrome Helper" is Google Chrome. Outside
// a bundle, the executable's path is the unit, because a machine commonly
// runs several unrelated programs with one name.
func applicationOf(executable string) string {
	if executable == "" {
		return ""
	}
	// macOS: the .app bundle above the executable.
	if index := strings.Index(executable, ".app/Contents/"); index >= 0 {
		return executable[:index+len(".app")]
	}
	// The bundle's own executable, as "…/Foo.app/Contents/MacOS/Foo" is
	// covered above; a bare "…/Foo.app" is its directory.
	if strings.HasSuffix(executable, ".app") {
		return executable
	}
	return executable
}

// applicationLabel is the name a bundle shows: its own name, which is what
// a person calls it, or the process name when it is not a bundle.
func applicationLabel(application, processName string) string {
	if strings.HasSuffix(application, ".app") {
		base := filepath.Base(application)
		return strings.TrimSuffix(base, ".app")
	}
	if base := filepath.Base(application); base != "" {
		return base
	}
	return strings.TrimSpace(processName)
}

// processLabel names a process row: its name and its PID, so that two
// helpers of one program can be told apart.
func processLabel(port domain.Port, byPID map[int32]domain.Process) string {
	name := strings.TrimSpace(port.Process)
	if process, ok := byPID[port.PID]; ok {
		if reported := strings.TrimSpace(process.Name); reported != "" {
			name = reported
		}
	}
	if name == "" {
		return ""
	}
	return name + " (PID " + strconv.FormatInt(int64(port.PID), 10) + ")"
}

// portLeaves turns ports into leaf rows, in the order a person looks for
// one: by port number, then by protocol.
func portLeaves(ports []domain.Port) []PortNode {
	sorted := append([]domain.Port(nil), ports...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].LocalPort != sorted[j].LocalPort {
			return sorted[i].LocalPort < sorted[j].LocalPort
		}
		return sorted[i].Protocol < sorted[j].Protocol
	})

	nodes := make([]PortNode, len(sorted))
	seen := make(map[string]int, len(sorted))
	for i, port := range sorted {
		base := "port:" + port.Protocol + "|" + port.LocalAddr + "|" +
			strconv.FormatUint(uint64(port.LocalPort), 10) + "|" +
			strconv.FormatInt(int64(port.PID), 10)
		seen[base]++
		key := base
		if n := seen[base]; n > 1 {
			key = base + "#" + strconv.Itoa(n)
		}
		kind, address := addressOf(port)
		nodes[i] = PortNode{
			Key:       key,
			Kind:      NodePort,
			Ports:     1,
			Port:      &sorted[i],
			PID:       port.PID,
			Address:   kind,
			Interface: address,
		}
	}
	return nodes
}

// addressOf says how a port is bound. A wildcard address is every
// interface, which is what "*" means and what a reader needs to be told.
func addressOf(port domain.Port) (AddressKind, string) {
	address := strings.TrimSpace(port.LocalAddr)
	switch address {
	case "", "*", "0.0.0.0", "::", "[::]":
		return AddressAll, ""
	case "127.0.0.1", "::1", "[::1]":
		return AddressLocal, ""
	default:
		return AddressInterface, address
	}
}

func sortPIDs(pids []int32) {
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
}
