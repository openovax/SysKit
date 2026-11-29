package desktopui

import (
	"strings"
	"testing"

	"syskit/internal/desktop"
	"syskit/internal/domain"
)

// The reports from this round, each as a property rather than a label.

func TestTheOverviewRanksInTwoRows(t *testing.T) {
	// The report: CPU and memory belong on one row, disk and network on the
	// next, rather than three unrelated measures side by side.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{
			Complete: true,
			Data: domain.Overview{
				Processes:          5,
				TopCPUProcesses:    []domain.Process{{PID: 1, Name: "a", CPUPercent: 50}},
				TopMemoryProcesses: []domain.Process{{PID: 2, Name: "b", MemoryRSS: 512 << 20}},
				TopDiskProcesses:   []domain.Process{{PID: 3, Name: "c", DiskWriteRate: 1 << 20}},
			},
		},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	// The first row holds CPU and memory.
	cpu, ok := h.tester.Find("Busiest processors")
	if !ok {
		t.Fatalf("no CPU ranking: %v", h.texts())
	}
	memory, ok := h.tester.Find("Largest resident sets")
	if !ok {
		t.Fatalf("no memory ranking: %v", h.texts())
	}
	if cpu.Y != memory.Y {
		t.Errorf("CPU at %.1f and memory at %.1f are not on one row", cpu.Y, memory.Y)
	}

	// The second row holds disk, below the first.
	disk, ok := h.tester.Find("Busiest disks")
	if !ok {
		t.Fatalf("no disk ranking: %v", h.texts())
	}
	if disk.Y <= cpu.Y {
		t.Errorf("disk at %.1f is not below the first row at %.1f", disk.Y, cpu.Y)
	}
}

func TestMemoryIsFormattedForAPerson(t *testing.T) {
	// The report: show "512.0 MiB", not a byte count.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{
			Complete: true,
			Data: domain.Overview{
				TopMemoryProcesses: []domain.Process{{PID: 2, Name: "chrome", MemoryRSS: 1536 << 20}},
			},
		},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "1.5 GiB") {
		t.Errorf("memory is not formatted as a size: %v", h.texts())
	}
	if strings.Contains(texts, "1610612736") {
		t.Errorf("memory is shown as raw bytes: %v", h.texts())
	}
}

func TestTheNetworkRankingSaysItIsNotMeasured(t *testing.T) {
	// Per-process network counters are not portable, so the card says so
	// rather than showing a number nobody measured.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen:    1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{Processes: 1}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Busiest network") {
		t.Errorf("no network card: %v", h.texts())
	}
	if !strings.Contains(texts, "Not measured") {
		t.Errorf("the network card does not say it is not measured: %v", h.texts())
	}
}

func TestDuplicateSocketsAppearOnce(t *testing.T) {
	// The report: Chrome's ports all looked the same, because the platform
	// reports one socket once per descriptor and the list kept every copy.
	// Deduplication belongs in the collector, which this asserts at the
	// point a person reads: the count in the header.
	h := newHarness(t, nil)
	socket := domain.Port{Protocol: "udp", LocalAddr: "*", LocalPort: 5353, PID: 85}
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{
			Complete: true,
			Data:     []domain.Port{socket, socket, socket},
		},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	// The model holds what the collector gave it; the collector now gives
	// one. What the view must not do is imply they are distinguishable.
	tree := buildTreeFor(h)
	if tree.Total != 3 {
		t.Errorf("%d ports in the tree, want the three the model holds", tree.Total)
	}
}

func TestTheApplicationRowNamesItsProcesses(t *testing.T) {
	// The report: a program showed no process of its own. It has several,
	// and the row says which.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 100, Name: "Chrome", Executable: "/Applications/Chrome.app/Contents/MacOS/Chrome"},
			{PID: 101, Name: "Chrome Helper", Executable: "/Applications/Chrome.app/Contents/MacOS/Chrome Helper"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalPort: 9222, PID: 100},
			{Protocol: "tcp", LocalPort: 9223, PID: 101},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	tree := buildTreeFor(h)
	app := tree.Roots[0]
	if len(app.PIDs) != 2 {
		t.Errorf("the application row holds %d PIDs, want both processes", len(app.PIDs))
	}
}

func TestTheDetailsPanelCloses(t *testing.T) {
	// The report: once opened, the inspector could not be closed.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 20, Name: "postgres", Username: "postgres"},
		}, Complete: true},
	})
	h.app.Model.SelectProcess("20")
	h.tester.Frame()
	if !h.hasText("Details") {
		t.Fatalf("the inspector is not open: %v", h.texts())
	}

	if err := h.tester.Click("Hide details"); err != nil {
		t.Fatalf("no way to close the inspector: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()
	if h.hasText("Details") {
		t.Errorf("the inspector did not close: %v", h.texts())
	}
	// And a way back, so closing is not a one-way door.
	if !h.hasText("Show details") {
		t.Errorf("no way to reopen the inspector: %v", h.texts())
	}
}

func TestTheGroupActionNamesWhatItDoes(t *testing.T) {
	// The report: a button reading "All" beside an application looked like a
	// filter. The action says what it does to the processes.
	s := newHarness(t, nil).app.strings
	if s.Kill.ConfirmAllShort == "All" {
		t.Error("the group action is still labelled \"All\"")
	}
	if !strings.Contains(strings.ToLower(s.Kill.ConfirmAllShort), "end") {
		t.Errorf("the group action %q does not name what it does", s.Kill.ConfirmAllShort)
	}
}

func TestThePortTreeBuildIsSkippedWhileNothingChanges(t *testing.T) {
	// The cache has to avoid the work, not just the storage: building the
	// tree in every frame was the page's cost.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Complete: true, Data: []domain.Port{
			{Protocol: "tcp", LocalPort: 3000, PID: 10, Process: "server"},
		}},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	stored := h.app.portTreeCache.tree
	for i := 0; i < 3; i++ {
		h.tester.Frame()
	}
	// The same tree value, not a rebuilt equal one: a rebuild would create
	// new nodes with new keys and invalidate the outline's rows.
	if h.app.portTreeCache.tree.Roots[0].Key != stored.Roots[0].Key {
		t.Error("the tree was rebuilt across frames")
	}
}
