package desktopui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// This round's reports, each as a property: the sidebar's size and mark,
// the folded port page, the network PID's place, the default process order,
// the ranking rows' termination, and the narrow layout.

func loadAllPages(h *harness) {
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: processesResult()})
	h.app.Model.Apply(desktop.PortsLoadedEvent{Gen: 1, Result: portsResult()})
	h.app.Model.Apply(desktop.ConnectionsLoadedEvent{Gen: 1, Result: connectionsResult()})
	h.app.Model.Apply(desktop.FilesLoadedEvent{Gen: 1, Result: filesResult()})
	h.app.Model.Apply(desktop.HandlesLoadedEvent{Gen: 1, Result: handlesResult()})
	h.app.Model.Apply(desktop.OverviewLoadedEvent{Gen: 1, Result: overviewResult()})
	h.app.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: "/var/log/system.log"})
	h.app.Model.SetHandlePID("10")
}

func TestTheSidebarIsNarrowerAndCarriesTheAppsMark(t *testing.T) {
	h := newHarness(t, nil)
	h.tester.Frame()

	if iconLogo == nil {
		t.Fatal("the app's mark did not parse")
	}
	item, ok := treeItemFor(h, desktop.TabOverview)
	if !ok {
		t.Fatalf("the sidebar has no Overview item: %v", h.texts())
	}
	if item.Bounds.H != 30 {
		t.Errorf("sidebar row is %v tall, want 30", item.Bounds.H)
	}
	// 184 wide, minus the column's 10pt and MyGo's own 10pt on each side.
	if item.Bounds.W < 140 || item.Bounds.W > 150 {
		t.Errorf("an expanded row is %v wide, want about 144", item.Bounds.W)
	}
	if !h.hasText(h.app.strings.App.Name) {
		t.Errorf("the expanded sidebar does not name the app: %v", h.texts())
	}
}

// treeItemFor is the accessibility node of one sidebar item: an expanded
// one is named by its text, a folded one described by its tooltip.
func treeItemFor(h *harness, tab desktop.Tab) (ui.AccessInfo, bool) {
	want := h.app.pageTitle(tab)
	for _, info := range h.tester.AccessAll() {
		if info.Role == ui.RoleTreeItem && (info.Name == want || info.Description == want) {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestANarrowWindowFoldsTheSidebarAndCanBeOpenedByHand(t *testing.T) {
	h := newHarness(t, nil)
	h.tester = ui.NewTester(h.app.View, 820, 800)
	h.tester.Frame()

	if !h.app.narrow() {
		t.Fatal("an 820 wide window is not treated as narrow")
	}
	if !h.app.sidebarFolded() {
		t.Fatal("a narrow window keeps the full sidebar")
	}
	if got := h.app.label(desktop.TabPorts); got != "" {
		t.Errorf("a folded sidebar still labels its items (%q)", got)
	}

	if err := h.tester.Click(h.app.strings.Chrome.ToggleSidebar); err != nil {
		t.Fatalf("click the sidebar toggle: %v", err)
	}
	h.tester.Frame()
	if h.app.sidebarFolded() {
		t.Fatal("the toggle did not open the sidebar in a narrow window")
	}
	if got := h.app.label(desktop.TabPorts); got == "" {
		t.Error("the opened sidebar does not label its items")
	}
	// It stays open: reopening it every frame would fight the person.
	h.tester.Frame()
	if h.app.sidebarFolded() {
		t.Error("the opened sidebar folded on the next frame")
	}
}

func TestANarrowOverviewStacksItsCards(t *testing.T) {
	h := newHarness(t, func(h *harness) { loadAllPages(h) })
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester = ui.NewTester(h.app.View, 820, 900)
	h.tester.Frame()

	processes, ok := h.tester.Find(h.app.strings.Overview.Processes)
	if !ok {
		t.Fatalf("no process stat card: %v", h.texts())
	}
	tcp, ok := h.tester.Find(h.app.strings.Overview.TCPPorts)
	if !ok {
		t.Fatalf("no TCP stat card: %v", h.texts())
	}
	udp, ok := h.tester.Find(h.app.strings.Overview.UDPPorts)
	if !ok {
		t.Fatalf("no UDP stat card: %v", h.texts())
	}
	connections, ok := h.tester.Find(h.app.strings.Overview.Connections)
	if !ok {
		t.Fatalf("no connection stat card: %v", h.texts())
	}
	if processes.Y != tcp.Y {
		t.Errorf("the first two cards are on different rows (%v, %v)", processes.Y, tcp.Y)
	}
	if udp.Y <= processes.Y || connections.Y <= tcp.Y {
		t.Errorf("the last two cards are not on a second row (%v, %v)", udp.Y, connections.Y)
	}
	// Fractional layout can put the two titles a hair apart, so a row is
	// read as a band rather than an exact line.
	if diff := udp.Y - connections.Y; diff > 1 || diff < -1 {
		t.Errorf("the last two cards are on different rows (%v, %v)", udp.Y, connections.Y)
	}

	cpu, ok := h.tester.Find(h.app.strings.Overview.TopCPU)
	if !ok {
		t.Fatalf("no CPU ranking: %v", h.texts())
	}
	memory, ok := h.tester.Find(h.app.strings.Overview.TopMemory)
	if !ok {
		t.Fatalf("no memory ranking: %v", h.texts())
	}
	if cpu.Y == memory.Y {
		t.Errorf("the rankings share a row at %.1f, want them stacked", cpu.Y)
	}
}

func TestANarrowWindowDropsSecondaryColumns(t *testing.T) {
	h := newHarness(t, func(h *harness) { loadAllPages(h) })
	h.tester = ui.NewTester(h.app.View, 820, 800)

	cases := []struct {
		tab     desktop.Tab
		present []string
		absent  []string
	}{
		// What a process is, what it costs and the action stay; the parent,
		// the user and the state do not.
		{desktop.TabProcesses, []string{"PID", "CPU %", "Memory"}, []string{"PPID", "User", "Status"}},
		{desktop.TabNetwork, []string{"PID", "Local", "Remote"}, []string{"State"}},
		{desktop.TabPorts, []string{"Name", "Port"}, []string{"Protocol", "State"}},
		{desktop.TabFiles, []string{"PID", "Process", "Path", "FD"}, []string{"Access", "Lock"}},
	}
	for _, tc := range cases {
		h.app.Model.SetTab(tc.tab)
		h.tester.Frame()
		texts := h.texts()
		for _, want := range tc.present {
			found := false
			for _, text := range texts {
				if text == want {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s page in a narrow window lacks %q: %v", tc.tab.ID(), want, texts)
			}
		}
		for _, unwanted := range tc.absent {
			for _, text := range texts {
				if text == unwanted {
					t.Errorf("%s page in a narrow window still shows the %q column", tc.tab.ID(), unwanted)
					break
				}
			}
		}
	}
}

func TestARoomyWindowKeepsEveryColumn(t *testing.T) {
	h := newHarness(t, func(h *harness) { loadAllPages(h) })
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()
	for _, want := range []string{"PPID", "User", "Status"} {
		if !h.hasText(want) {
			t.Errorf("the roomy process table lacks the %q column: %v", want, h.texts())
		}
	}
	h.app.Model.SetTab(desktop.TabNetwork)
	h.tester.Frame()
	if !h.hasText("State") {
		t.Errorf("the roomy network table lacks the state column: %v", h.texts())
	}
}

func TestTheNetworkTableLeadsWithThePIDAndItsCopy(t *testing.T) {
	h := newHarness(t, func(h *harness) { loadAllPages(h) })
	h.app.Model.SetTab(desktop.TabNetwork)
	h.tester.Frame()

	pid, ok := h.tester.Find(h.app.strings.Tables.PID)
	if !ok {
		t.Fatalf("no PID column: %v", h.texts())
	}
	protocol, ok := h.tester.Find(h.app.strings.Tables.Protocol)
	if !ok {
		t.Fatalf("no protocol column: %v", h.texts())
	}
	if pid.X >= protocol.X {
		t.Errorf("PID at %v is not left of the protocol at %v", pid.X, protocol.X)
	}
	// The PID a connection is acted on by carries its own copy button, so
	// pasting it into a terminal is one click from the row. The rows are
	// sorted by local port, so the first one's PID is read from the model
	// rather than assumed.
	if err := h.tester.Click(h.app.strings.Chrome.Copy + " " + h.app.strings.Tables.PID); err != nil {
		t.Fatalf("no copy target beside the PID: %v", err)
	}
	first := h.app.Model.ConnectionRows()[0].Connection.PID
	if len(h.copied) == 0 || h.copied[0] != fmt.Sprint(first) {
		t.Errorf("the PID copy button copied %v, want the first row's %d", h.copied, first)
	}
}

func TestAnOverviewRankingRowEndsItsApplication(t *testing.T) {
	overview := domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
		Processes: 3,
		TopCPUApps: []domain.AppUsage{
			{Name: "Chrome", Processes: 2, CPUPercent: 30, PIDs: []int32{100, 101}},
			{Name: "node", Processes: 1, CPUPercent: 10, PIDs: []int32{200}},
		},
	}}
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{Gen: 1, Result: overview})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	// Several processes of one application: a group confirmation that says
	// how many.
	if err := h.tester.Click(h.app.strings.Details.Kill + " Chrome"); err != nil {
		t.Fatalf("the ranking row has no termination action: %v", err)
	}
	h.tester.Frame()
	group := h.app.pendingGroupKill
	if group == nil {
		t.Fatal("the group confirmation is not open")
	}
	if len(group.PIDs) != 2 {
		t.Errorf("the group holds %d PIDs, want the application's two", len(group.PIDs))
	}
}

func TestAnOverviewRankingRowEndsASingleProcess(t *testing.T) {
	overview := domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
		Processes: 1,
		TopCPUApps: []domain.AppUsage{
			{Name: "node", Processes: 1, CPUPercent: 10, PIDs: []int32{200}},
		},
	}}
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{Gen: 1, Result: overview})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	if err := h.tester.Click(h.app.strings.Details.Kill + " node"); err != nil {
		t.Fatalf("the ranking row has no termination action: %v", err)
	}
	h.tester.Frame()
	if h.app.pendingKill == nil {
		t.Fatal("the single-process confirmation is not open")
	}
	if got := h.app.pendingKill.Process.PID; got != 200 {
		t.Errorf("the confirmation names PID %d, want 200", got)
	}
}

func TestADialogFitsAWindowOnlyJustWideEnough(t *testing.T) {
	h := newHarness(t, nil)
	h.tester = ui.NewTester(h.app.View, 380, 700)
	h.app.Model.SetTab(desktop.TabOverview)
	h.app.OpenUpdates()
	h.tester.Frame()

	title, ok := h.tester.Find(h.app.strings.Settings.UpdateTitle)
	if !ok {
		t.Fatalf("the update dialog did not open: %v", h.texts())
	}
	if title.X < 0 || title.X+title.W > 380 {
		t.Errorf("the dialog sits at %v and is %v wide, outside the 380 wide window", title.X, title.W)
	}
	if close, ok := h.tester.Find("Close"); ok && (close.X < 0 || close.X+close.W > 380) {
		t.Errorf("the dialog's button sits outside the window: %v", close)
	}
}

func TestSortingTheProcessTableScrollsBackToTheHead(t *testing.T) {
	processes := make([]domain.Process, 0, 80)
	for i := 1; i <= 80; i++ {
		processes = append(processes, domain.Process{
			PID:        int32(i),
			Name:       fmt.Sprintf("p%02d", i),
			Username:   "dev",
			CPUPercent: float64(100 - i),
			MemoryRSS:  uint64(i) << 20,
		})
	}
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: processes, Complete: true}})
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()

	// The default order puts p01, the heaviest, on top.
	head, ok := h.tester.Find("p01")
	if !ok {
		t.Fatalf("the heaviest process is not shown: %v", h.texts())
	}
	h.tester.Move(head.X+10, head.Y)
	h.tester.Wheel(head.X+10, head.Y, 0, 2400)
	h.tester.Advance(1 * time.Second)
	h.tester.Frame()
	if _, ok := h.tester.Find("p01"); ok {
		t.Fatal("the table did not scroll: the head is still drawn")
	}

	// Clicking the CPU header reverses the order; the new head is p80 and
	// the table returns to it rather than staying at the old offset.
	if err := h.tester.Click(h.app.strings.Tables.CPU); err != nil {
		t.Fatalf("click the CPU header: %v", err)
	}
	h.tester.Frame()
	top, ok := h.tester.Find("p80")
	if !ok {
		t.Fatalf("the new head is not shown after sorting: %v", h.texts())
	}
	if top.Y > head.Y+doubleRowHeight {
		t.Errorf("the new head at %v is not back at the top of the table, where the old head was at %v", top.Y, head.Y)
	}
}

// doubleRowHeight is the room two rows take: enough to say the row is at
// the head of the table rather than somewhere down it.
const doubleRowHeight = float32(80)
