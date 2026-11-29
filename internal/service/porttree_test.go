package service

import (
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

// The port tree answers "what is this program using, and which of its
// processes holds what": a program, its processes, and their ports.

func testPortTreeData() ([]domain.Port, []domain.Process) {
	processes := []domain.Process{
		{PID: 100, PPID: 1, Name: "Google Chrome", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 101, PPID: 100, Name: "Google Chrome Helper", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 102, PPID: 100, Name: "Google Chrome Helper (GPU)", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 200, PPID: 1, Name: "zsh", Username: "dev", Executable: "/bin/zsh"},
		{PID: 201, PPID: 200, Name: "node", Username: "dev", Executable: "/opt/homebrew/bin/node"},
	}
	ports := []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9222, State: "LISTEN", PID: 100, Process: "Google Chrome"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9223, State: "LISTEN", PID: 101, Process: "Google Chrome Helper"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9224, State: "LISTEN", PID: 102, Process: "Google Chrome Helper (GPU)"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 3000, State: "LISTEN", PID: 201, Process: "node"},
	}
	return ports, processes
}

func TestPortTreeIsProgramThenProcessThenPort(t *testing.T) {
	ports, processes := testPortTreeData()
	tree := BuildPortTree(ports, processes)

	if tree.Total != 4 {
		t.Errorf("%d ports counted, want 4", tree.Total)
	}
	if tree.Applications != 2 {
		t.Errorf("%d applications, want Chrome and node", tree.Applications)
	}
	if len(tree.Roots) != 2 {
		t.Fatalf("%d roots, want one per program", len(tree.Roots))
	}

	chrome := rootByLabel(t, tree.Roots, "Google Chrome")
	if chrome.Kind != NodeApplication {
		t.Fatalf("the browser row is %v, want an application", chrome.Kind)
	}
	if chrome.Ports != 3 {
		t.Errorf("the browser holds %d ports, want its three helpers'", chrome.Ports)
	}
	// The processes are the second level: this is what the tree was missing
	// when every child read "All interfaces".
	if len(chrome.Children) != 3 {
		t.Fatalf("%d processes under the browser, want 3", len(chrome.Children))
	}
	for _, process := range chrome.Children {
		if process.Kind != NodeProcess {
			t.Errorf("%q is %v, want a process", process.Label, process.Kind)
		}
		if process.Label == "" {
			t.Error("a process row has no name")
		}
		if process.PID == 0 {
			t.Errorf("%q has no PID", process.Label)
		}
		if len(process.Children) != 1 {
			t.Errorf("%q holds %d ports, want 1", process.Label, len(process.Children))
		}
		for _, leaf := range process.Children {
			if leaf.Kind != NodePort || leaf.Port == nil {
				t.Errorf("%q is not a port row", leaf.Key)
			}
		}
	}
}

func TestPortTreeNamesProcessesWithTheirPIDs(t *testing.T) {
	// Two helpers of one program are told apart by the PID: the name alone
	// repeated "Google Chrome Helper" three times.
	ports, processes := testPortTreeData()
	tree := BuildPortTree(ports, processes)
	chrome := rootByLabel(t, tree.Roots, "Google Chrome")

	pids := make(map[int32]bool, len(chrome.Children))
	for _, process := range chrome.Children {
		pids[process.PID] = true
		if process.Label == "" {
			t.Errorf("process %d has no label", process.PID)
		}
	}
	for _, want := range []int32{100, 101, 102} {
		if !pids[want] {
			t.Errorf("PID %d is not among the browser's processes", want)
		}
	}
}

func TestPortTreeLeavesAreInPortOrder(t *testing.T) {
	ports := []domain.Port{
		{Protocol: "tcp", LocalPort: 9000, State: "LISTEN", PID: 10},
		{Protocol: "tcp", LocalPort: 80, State: "LISTEN", PID: 10},
		{Protocol: "udp", LocalPort: 500, State: "", PID: 10},
	}
	tree := BuildPortTree(ports, []domain.Process{{PID: 10, Name: "server", Executable: "/usr/bin/server"}})
	// One process: the application row holds the ports itself.
	leaves := tree.Roots[0].Children
	if len(leaves) != 3 {
		t.Fatalf("%d leaves, want 3", len(leaves))
	}
	if got := leaves[0].Port.LocalPort; got != 80 {
		t.Errorf("first leaf is port %d, want the lowest", got)
	}
}

func TestPortTreeSaysWhenAPortListensEverywhere(t *testing.T) {
	ports := []domain.Port{{Protocol: "tcp", LocalAddr: "*", LocalPort: 80, State: "LISTEN", PID: 10}}
	tree := BuildPortTree(ports, nil)
	leaf := tree.Roots[0].Children[0]
	if leaf.Address != AddressAll {
		t.Errorf("address %v, want the every-interface kind", leaf.Address)
	}
}

func TestPortTreeKeepsAPortWhoseOwnerCouldNotBeRead(t *testing.T) {
	// A socket is worth showing even when the process behind it is out of
	// reach.
	ports := []domain.Port{{Protocol: "tcp", LocalPort: 4000, State: "LISTEN", PID: 0}}
	tree := BuildPortTree(ports, nil)
	if tree.Total != 1 || len(tree.Roots) != 1 {
		t.Fatalf("tree %+v, want the unknown owner gathered in one row", tree)
	}
	if got := tree.Roots[0].Children[0]; got.Port == nil {
		t.Error("the port was dropped")
	}
}

func TestPortTreeIsEmptyWithoutPorts(t *testing.T) {
	tree := BuildPortTree(nil, nil)
	if tree.Total != 0 || len(tree.Roots) != 0 || tree.Applications != 0 {
		t.Errorf("empty input gave %+v", tree)
	}
}

func TestPortTreeKeysAreUniqueAcrossTheWholeTree(t *testing.T) {
	// A platform can report the same UDP socket twice; every row must still
	// be distinguishable to a table, which keys its rows by Key.
	duplicate := domain.Port{Protocol: "udp", LocalAddr: "*", LocalPort: 5353, PID: 85}
	ports, processes := testPortTreeData()
	ports = append(ports, duplicate, duplicate)
	tree := BuildPortTree(ports, processes)

	seen := make(map[string]bool)
	var walk func(nodes []PortNode)
	walk = func(nodes []PortNode) {
		for _, node := range nodes {
			if seen[node.Key] {
				t.Errorf("key %q appears twice", node.Key)
			}
			seen[node.Key] = true
			walk(node.Children)
		}
	}
	walk(tree.Roots)
}

func TestPortTreeGroupsOneProgramEvenWhenItsProcessesDiffer(t *testing.T) {
	// The identity of a program is its executable, not the name a process
	// happens to carry.
	processes := []domain.Process{
		{PID: 10, Name: "node", Executable: "/opt/homebrew/bin/node"},
		{PID: 11, Name: "node", Executable: "/usr/local/bin/node"},
	}
	ports := []domain.Port{
		{Protocol: "tcp", LocalPort: 3000, PID: 10},
		{Protocol: "tcp", LocalPort: 4000, PID: 11},
	}
	tree := BuildPortTree(ports, processes)
	if tree.Applications != 2 {
		t.Errorf("%d applications, want the two node installations apart", tree.Applications)
	}
}

func rootByLabel(t *testing.T, nodes []PortNode, label string) PortNode {
	t.Helper()
	for _, node := range nodes {
		if node.Label == label {
			return node
		}
	}
	labels := make([]string, len(nodes))
	for i, node := range nodes {
		labels[i] = node.Label
	}
	t.Fatalf("no row labelled %q among %v", label, labels)
	return PortNode{}
}

func TestAnApplicationShowsEveryProcessItRuns(t *testing.T) {
	// The report: the process page lists nineteen Chrome processes, the port
	// page one. Only one of them holds a socket; a page about what an
	// application occupies has to say what it runs, not only what it
	// listens on.
	processes := []domain.Process{
		{PID: 527, Name: "Google Chrome", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 1939, Name: "Google Chrome Helper", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper"},
		{PID: 1905, Name: "Google Chrome Helper (Renderer)", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper (Renderer)"},
		{PID: 1632, Name: "chrome_crashpad_handler", Executable: "/Applications/Google Chrome.app/Contents/MacOS/chrome_crashpad_handler"},
	}
	ports := []domain.Port{
		{Protocol: "tcp", LocalPort: 9222, PID: 1939},
	}
	tree := BuildPortTree(ports, processes)

	if len(tree.Roots) != 1 {
		t.Fatalf("%d applications, want the bundle as one", len(tree.Roots))
	}
	app := tree.Roots[0]
	if len(app.Children) != 4 {
		t.Fatalf("%d processes under the browser, want all four", len(app.Children))
	}
	// The port holder comes first, because it is what the page is about.
	if app.Children[0].Ports != 1 {
		t.Errorf("the first process holds %d ports, want the port holder first",
			app.Children[0].Ports)
	}
	// The rest are there and say they hold nothing.
	withoutPorts := 0
	for _, process := range app.Children {
		if process.Ports == 0 {
			withoutPorts++
		}
	}
	if withoutPorts != 3 {
		t.Errorf("%d processes without ports, want the three helpers", withoutPorts)
	}
}

func TestAnApplicationWithNoPortIsNotOnThePortPage(t *testing.T) {
	// The other side: listing every process with no socket would be the
	// processes page, not this one.
	processes := []domain.Process{
		{PID: 10, Name: "server", Executable: "/usr/bin/server"},
		{PID: 20, Name: "editor", Executable: "/Applications/Editor.app/Contents/MacOS/Editor"},
	}
	ports := []domain.Port{{Protocol: "tcp", LocalPort: 3000, PID: 10}}
	tree := BuildPortTree(ports, processes)

	for _, app := range tree.Roots {
		if app.Label == "Editor" {
			t.Errorf("an application holding no port is on the port page")
		}
	}
}
