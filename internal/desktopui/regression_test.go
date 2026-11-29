package desktopui

import (
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// The behaviours reported from using the window: a click that did nothing,
// a page that reloaded on every visit, arrows on rows with nothing below
// them, and no way to free a port.

func TestAClickTakesEffectInTheNextFrame(t *testing.T) {
	// The report: "nothing responds to a click". A click's callback runs
	// after the frame is built, so without asking for another frame the
	// window kept showing the state from before it.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()

	if err := h.tester.Click("Dark"); err != nil {
		t.Fatalf("click Dark: %v", err)
	}
	h.tester.Frame()
	if got := h.app.Theme(); got != "dark" {
		t.Errorf("theme %q after clicking Dark, want dark", got)
	}
}

func TestSwitchingToACollectedPageDoesNotScanAgain(t *testing.T) {
	// The report: "every page load refreshes". A page that already holds
	// rows shows them at once, so returning to it scans nothing.
	h := newHarness(t, nil)
	h.click(t, "Processes")
	h.settle(t)
	if !h.hasText("node") {
		t.Fatalf("the first visit did not collect: %v", h.texts())
	}

	// Leave and come back, with no refresh button pressed. The network page
	// collects nothing of the process list, so what the process page holds
	// on return is still its own full collection. (The ports page is the
	// other case: its tree collects the list as summaries, so returning from
	// there does collect again, for the columns the summary lacks.)
	h.click(t, "Network")
	h.settle(t)
	returning := h.system.processScanCount()

	h.click(t, "Processes")
	h.settle(t)

	if got := h.system.processScanCount(); got != returning {
		t.Errorf("%d scans on returning to a page that held rows, want none", got-returning)
	}
	if !h.hasText("node") {
		t.Errorf("the page lost its rows: %v", h.texts())
	}
}

func TestAPageWithNothingCollectedStillLoadsOnArrival(t *testing.T) {
	// The other half of the rule: an empty page must not stay empty.
	h := newHarness(t, nil)
	h.click(t, "Ports")
	h.settle(t)

	if calls := h.system.portScanCount(); calls == 0 {
		t.Error("arriving on an empty page did not collect")
	}
}

func TestPortLeavesHaveNothingToExpand(t *testing.T) {
	// The report: "a port still shows an arrow". MyGo draws one for every
	// item whose children function answers with a slice, so a leaf must
	// answer nil.
	h := newHarness(t, nil)
	ports := []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 3000, State: "LISTEN", PID: 10},
	}
	processes := []domain.Process{{PID: 10, Name: "node", Username: "dev", Executable: "/usr/bin/node"}}
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen:    1,
		Result: domain.Result[[]domain.Process]{Data: processes, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen:    1,
		Result: domain.Result[[]domain.Port]{Data: ports, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	tree := buildTreeFor(h)
	byKey := indexNodes(tree)
	for _, root := range tree.Roots {
		for _, leaf := range root.Children {
			if leaf.Port == nil {
				continue
			}
			if children := byKey[leaf.Key]; len(children.Children) != 0 {
				t.Errorf("leaf %q holds %d children", leaf.Key, len(children.Children))
			}
		}
	}
}

func TestThePortPageOffersStoppingTheOwner(t *testing.T) {
	// A person looking at who holds a port is often there to free it.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 10, Name: "node", Username: "dev", Executable: "/usr/bin/node"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 3000, State: "LISTEN", PID: 10},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	// The page opens with its groups folded, so the row is looked at after
	// opening one, as a person would.
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()

	// One per port row, so a row can be freed where it is read.
	found := false
	for _, text := range h.texts() {
		if text == "Terminate" {
			found = true
		}
	}
	if !found {
		t.Errorf("the port page offers no way to stop its owner: %v", h.texts())
	}
}

func TestTheSidebarFoldsToIconsAndBack(t *testing.T) {
	// The report: "the menu cannot be collapsed".
	h := newHarness(t, nil)
	h.tester.Frame()
	if h.app.sidebarCollapsed {
		t.Fatal("the sidebar starts collapsed")
	}
	if !h.hasText("Overview") {
		t.Fatalf("the sidebar does not show its labels: %v", h.texts())
	}

	if err := h.tester.Click("Show or hide the sidebar"); err != nil {
		t.Fatalf("click the toggle: %v", err)
	}
	h.tester.Frame()
	if !h.app.sidebarCollapsed {
		t.Fatal("the sidebar did not fold")
	}
	// Folded, the navigation shows icons only: the page's own heading may
	// still say "Overview", so the check is on what the sidebar passes to
	// its items.
	if got := h.app.label(desktop.TabOverview); got != "" {
		t.Errorf("a folded sidebar still labels its items (%q)", got)
	}
	if got := h.app.label(desktop.TabPorts); got != "" {
		t.Errorf("a folded sidebar still labels its items (%q)", got)
	}

	if err := h.tester.Click("Show or hide the sidebar"); err != nil {
		t.Fatalf("click the toggle again: %v", err)
	}
	h.tester.Frame()
	if h.app.sidebarCollapsed {
		t.Error("the sidebar did not unfold")
	}
}

func TestTheSidebarNoLongerHoldsTheAutoRefreshSwitch(t *testing.T) {
	// The report: it belongs with the settings, not beside the navigation
	// where it is easy to hit by accident.
	h := newHarness(t, nil)
	h.tester.Frame()
	texts := strings.Join(h.texts(), " ")
	if strings.Contains(texts, "Auto-refresh toggle") {
		t.Errorf("the sidebar still holds the auto-refresh switch: %v", h.texts())
	}
}

func TestALoadingPageShowsAProgressIcon(t *testing.T) {
	// The report: a loading state with no sign of progress.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindProcesses, Gen: 1})
	h.tester.Frame()
	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Loading") && !strings.Contains(texts, "加载中") {
		t.Errorf("a loading page says nothing about loading: %v", h.texts())
	}
}

func TestTheUpdateCheckOpensADialog(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()
	if err := h.tester.Click("Check for updates"); err != nil {
		t.Fatalf("click Check for updates: %v", err)
	}
	h.tester.Frame()

	if !h.app.updates.open {
		t.Fatal("Check for updates opened nothing")
	}
	texts := strings.Join(h.texts(), " ")
	// The dialog says what this build can honestly say.
	if !strings.Contains(texts, "No update source") {
		t.Errorf("the dialog does not say why there is nothing to check: %v", h.texts())
	}
	if !strings.Contains(texts, "This build") {
		t.Errorf("the dialog does not show the current version: %v", h.texts())
	}
	if err := h.tester.Click("Close"); err != nil {
		t.Fatalf("close the dialog: %v", err)
	}
	h.tester.Frame()
	if h.app.updates.open {
		t.Error("the dialog did not close")
	}
}

// buildTreeFor rebuilds the port tree the view draws, for assertions about
// its shape.
func buildTreeFor(h *harness) service.PortTree {
	return service.BuildPortTree(
		h.app.Model.Ports().Rows,
		h.app.Model.Processes().Rows,
	)
}

// openAllGroups opens every group of the port tree, as a person clicking
// the arrows would: the tests about the tree's leaves read them unfolded.
func openAllGroups(h *harness, tree service.PortTree) {
	var walk func(nodes []service.PortNode)
	walk = func(nodes []service.PortNode) {
		for _, node := range nodes {
			if node.Kind != service.NodePort {
				h.app.portsTree.Open.Add(node.Key)
			}
			walk(node.Children)
		}
	}
	walk(tree.Roots)
}
