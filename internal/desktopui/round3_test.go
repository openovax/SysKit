package desktopui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"syskit/internal/desktop"
	"syskit/internal/domain"
	"syskit/internal/service"
)

// The reports from this round: missing copy buttons, uneven cards, one
// grouping too many, a page that rebuilt its tree every frame, and two pages
// that asked the same question.

func TestTheOverviewRanksCPUAndDiskAsWellAsMemory(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{
			Complete: true,
			Data: domain.Overview{
				Processes: 3,
				TopCPUProcesses: []domain.Process{
					{PID: 30, Name: "node", CPUPercent: 92.5},
				},
				TopMemoryProcesses: []domain.Process{
					{PID: 40, Name: "chrome", MemoryRSS: 900 << 20},
				},
				TopDiskProcesses: []domain.Process{
					{PID: 50, Name: "backup", DiskReadRate: 4 << 20, DiskWriteRate: 1 << 20},
				},
			},
		},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	// Each ranking has its own heading and its own winner: that is what
	// tells a person what the machine is busy with, not just how much
	// memory it uses.
	for _, want := range []string{"Busiest processors", "Largest resident sets", "Busiest disks", "92.5", "900.0 MiB"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the overview does not show %q: %v", want, h.texts())
		}
	}
	// Disk rates are reported as rates, per second.
	if !strings.Contains(texts, "/s") {
		t.Errorf("the disk ranking has no rate: %v", h.texts())
	}
}

func TestTheStatCardsShareOneSize(t *testing.T) {
	// The report: the cards had different heights, because a card with a
	// detail line grew and its neighbours did not.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen:    1,
		Result: overviewResult(),
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	// The labels of the cards themselves: "Processes" also names a page in
	// the sidebar, so the row is read from the values under each heading.
	var tops []float32
	for _, label := range []string{"TCP ports", "UDP ports", "Connections"} {
		rect, ok := h.tester.Find(label)
		if !ok {
			t.Fatalf("no %q card on screen: %v", label, h.texts())
		}
		tops = append(tops, rect.Y)
	}
	// The clients of a row line up when the cards have one height.
	for i := 1; i < len(tops); i++ {
		if diff := tops[i] - tops[0]; diff > 0.5 || diff < -0.5 {
			t.Errorf("card %d starts at %.1f, the first at %.1f: the row is uneven",
				i, tops[i], tops[0])
		}
	}
}

func TestTheProcessTableOffersStoppingFromItsOwnRow(t *testing.T) {
	// The report: the action was only in the details panel, so a person had
	// to select a row first to end it.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 4321, Name: "node", Username: "dev"},
		}, Complete: true},
	})
	h.tester.Frame()

	if err := h.tester.Click("Terminate"); err != nil {
		t.Fatalf("the table has no terminate action: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()
	if h.app.pendingKill == nil {
		t.Error("clicking Terminate in the table opened no confirmation")
	}
}

func TestIdentifiersCarryACopyButton(t *testing.T) {
	// The report: picking a PID out of a table with the pointer is fiddly,
	// so every identifier a person would copy has a button.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 4321, Name: "node", Username: "dev"},
		}, Complete: true},
	})
	h.tester.Frame()

	var copies int
	for _, text := range h.texts() {
		if strings.HasPrefix(text, "Copy") {
			copies++
		}
	}
	if copies < 2 {
		t.Errorf("%d copy buttons on a process row, want one for the PID and one for the name: %v",
			copies, h.texts())
	}
}

func TestThePortTreeGroupsByApplicationPackage(t *testing.T) {
	// Chrome's helpers live in one bundle; a person calls that one program.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 100, Name: "Google Chrome", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			{PID: 101, Name: "Google Chrome Helper", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9222, PID: 100},
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9223, PID: 101},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	tree := buildTreeFor(h)
	if len(tree.Roots) != 1 {
		t.Fatalf("%d application rows, want the bundle as one: %v", len(tree.Roots), tree.Roots)
	}
	if tree.Roots[0].Label != "Google Chrome" {
		t.Errorf("the application is named %q, want the bundle's name", tree.Roots[0].Label)
	}
}

func TestASingleProcessApplicationHasNoSecondLevel(t *testing.T) {
	// The report: a program with one process showed a process row that
	// repeated its name and count one indent deeper.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 10, Name: "postgres", Executable: "/opt/homebrew/bin/postgres"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 5432, PID: 10},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	tree := buildTreeFor(h)
	root := tree.Roots[0]
	if len(root.Children) != 1 {
		t.Fatalf("%d children, want the port directly", len(root.Children))
	}
	if root.Children[0].Kind != service.NodePort {
		t.Errorf("the application's child is %v, want the port itself", root.Children[0].Kind)
	}
	// The PID moves to the application row, so nothing is lost by flattening.
	if root.PID != 10 {
		t.Errorf("the flattened row has PID %d, want 10", root.PID)
	}
}

func TestAnApplicationRowCanEndAllOfItsProcesses(t *testing.T) {
	// The chosen behaviour: a single process, or every process of an
	// application, with a confirmation that says how many.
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

	// The action names what it does to the processes; "All" beside an
	// application read as a filter word.
	if err := h.tester.Click("End all"); err != nil {
		t.Fatalf("the application row has no group action: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()

	group := h.app.pendingGroupKill
	if group == nil {
		t.Fatal("the group confirmation is not open")
	}
	if len(group.PIDs) != 2 {
		t.Errorf("the group holds %d PIDs, want both processes", len(group.PIDs))
	}
	// The dialog says how many, which a single-PID dialog cannot.
	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "2") {
		t.Errorf("the confirmation does not say how many processes: %v", h.texts())
	}
}

func TestThePortTreeIsNotRebuiltEveryFrame(t *testing.T) {
	// The report: the page rebuilt its tree on every frame, which the
	// pointer moving across the window triggered dozens of times a second.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 10, Name: "server", Executable: "/usr/bin/server"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalPort: 3000, PID: 10},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	generation := h.app.portsTree.Generation
	for i := 0; i < 3; i++ {
		h.tester.Frame()
	}
	if h.app.portsTree.Generation != generation {
		t.Errorf("the tree was rebuilt on %d frames, want none: the outline re-walked its rows",
			h.app.portsTree.Generation-generation)
	}
}

func TestTheFilesPageAnswersAllThreeQuestions(t *testing.T) {
	// The report: Files and Handles were two pages asking about what
	// processes hold. They are one page with a switch.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()
	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Who owns a path", "What a process holds", "handles"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the merged page does not offer %q: %v", want, h.texts())
		}
	}
	// The old page is gone from the navigation.
	if strings.Contains(texts, "Settings Files Handles") {
		t.Errorf("a separate Handles page is still in the sidebar: %v", h.texts())
	}
}

func TestTheFoldedSidebarCentersItsIconsAndNamesThemOnHover(t *testing.T) {
	// The reports: folded, the icons had no labels at all, so the navigation
	// became a memory test; the chosen item's highlight stopped short of the
	// icon; and the strip was not centered. All three were one bug: the
	// item, given all the room the sidebar's padded column has left, was
	// narrower than its own icon, so the icon spilled out of the highlight,
	// shrank the area that takes a hover and showed no tip over most of it.
	h := newHarness(t, nil)
	h.app.sidebarCollapsed = true
	h.app.Model.SetTab(desktop.TabProcesses)
	h.tester.Frame()

	if got := h.app.label(desktop.TabPorts); got != "" {
		t.Errorf("a folded sidebar still labels its items (%q)", got)
	}

	item, ok := foldedItemInfo(h, desktop.TabPorts)
	if !ok {
		t.Fatalf("the folded sidebar has no item for Ports: %v", h.texts())
	}
	want := float32(collapsedIconSize + 2*8)
	if item.Bounds.W < want {
		t.Errorf("folded item is %v wide, want %v: its icon spills out of the highlight and the hover area", item.Bounds.W, want)
	}
	if center, middle := item.Bounds.X+item.Bounds.W/2, float32(collapsedSidebarWidth)/2; center != middle {
		t.Errorf("folded item is centered at %v, want %v", center, middle)
	}

	// The tooltip is the name, and it shows from anywhere on the item, not
	// only from the part of the icon that happens to fall inside it.
	if h.hasText(h.app.pageTitle(desktop.TabPorts)) {
		t.Fatalf("the ports page already says its name before a hover: %v", h.texts())
	}
	h.tester.Move(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	h.tester.Advance(700 * time.Millisecond)
	h.tester.Frame()
	if !h.hasText(h.app.pageTitle(desktop.TabPorts)) {
		t.Errorf("hovering a folded item does not name it: %v", h.texts())
	}
}

// foldedItemInfo is the accessibility node of one folded sidebar item, whose
// description is the page's name.
func foldedItemInfo(h *harness, tab desktop.Tab) (ui.AccessInfo, bool) {
	for _, info := range h.tester.AccessAll() {
		if info.Role == ui.RoleTreeItem && info.Description == h.app.pageTitle(tab) {
			return info, true
		}
	}
	return ui.AccessInfo{}, false
}
