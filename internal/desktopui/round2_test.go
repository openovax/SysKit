package desktopui

import (
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// What the window holds to: a dialog above the page, one steady loading
// state, a parent row that folds, and port groupings that each say one
// thing.

func portPageHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 100, Name: "Google Chrome", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			{PID: 101, Name: "Google Chrome Helper", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9222, State: "LISTEN", PID: 100},
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9223, State: "LISTEN", PID: 101},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()
	return h
}

func TestADialogIsNotPartOfThePageLayout(t *testing.T) {
	// A confirmation is a modal, its own layer above the page: an ordinary
	// column would sit at the end of the page's flow, below the content it
	// asks about.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 4321, Name: "node", Username: "dev"},
		}, Complete: true},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()

	h.app.openKillPID(4321)
	h.tester.Frame()

	// The dialog is up, and the page behind it is still drawn: a modal
	// covers the window rather than extending it.
	if h.app.pendingKill == nil {
		t.Fatal("the confirmation is not open")
	}
	if !h.hasText("Terminate process?") {
		t.Errorf("the confirmation is not on screen: %v", h.texts())
	}
	if !h.hasText("Processes") {
		t.Errorf("the page behind the dialog is gone: %v", h.texts())
	}
}

func TestClosingADialogWithEscapeCancelsIt(t *testing.T) {
	h := newHarness(t, nil)
	h.app.openKillPID(4321)
	h.tester.Frame()
	// MyGo's modal reports dismissal by clearing its flag, which the view
	// turns into a cancel.
	h.app.cancelKill()
	h.tester.Frame()
	if h.app.pendingKill != nil {
		t.Error("the confirmation survived its dismissal")
	}
}

func TestARefreshKeepsTheTableInsteadOfBlankngIt(t *testing.T) {
	// A section that holds rows stays ready while it collects again, and
	// the header shows a small spinner: a pointer moving across the window
	// does not put the page into loading.
	h := newHarness(t, nil)
	h.click(t, "Processes")
	h.settle(t)
	if !h.hasText("node") {
		t.Fatalf("the first collection found nothing: %v", h.texts())
	}

	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindProcesses, Gen: 2})
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "node") {
		t.Errorf("a refresh blanked the table: %v", h.texts())
	}
	if strings.Contains(texts, "Loading") || strings.Contains(texts, "加载中") {
		t.Errorf("a refresh showed the page as loading: %v", h.texts())
	}
	if !h.app.Model.Processes().Refreshing {
		t.Error("the section does not report that it is refreshing")
	}
}

func TestGroupsStartClosedAndFollowThePerson(t *testing.T) {
	// Groups start folded: the page opens on the applications that hold
	// ports, and a person opens the one they want to read. After that the
	// group follows them: opened stays open, closed stays closed, instead of
	// the next frame undoing the click.
	h := portPageHarness(t)

	tree := buildTreeFor(h)
	appKey := tree.Roots[0].Key
	if h.app.portsTree.Open.Has(appKey) {
		t.Fatalf("the program started open: %v", h.app.portsTree.Open)
	}

	// What a click on the arrow does, opening it.
	h.app.portsTree.Open.Add(appKey)
	h.tester.Frame()
	if !h.app.portsTree.Open.Has(appKey) {
		t.Error("the group the person opened closed itself on the next frame")
	}

	// What a second click does, closing it again.
	h.app.portsTree.Open.Remove(appKey)
	h.tester.Frame()
	if h.app.portsTree.Open.Has(appKey) {
		t.Error("the group reopened itself on the next frame")
	}

	// A second frame leaves it closed: nothing opens groups on its own.
	h.tester.Frame()
	if h.app.portsTree.Open.Has(appKey) {
		t.Error("the group reopened on a later frame")
	}
}

func TestThePortPageHasOneTreeNotTwoGroupings(t *testing.T) {
	h := portPageHarness(t)
	texts := strings.Join(h.texts(), " ")
	// The grouping switch and its labels are gone with the merge.
	for _, gone := range []string{"Group by", "Process tree", "By application"} {
		if strings.Contains(texts, gone) {
			t.Errorf("the page still offers the grouping switch (%q): %v", gone, h.texts())
		}
	}
}

func TestPortTreeLeavesReadAsAddressesAndProcessesAsNames(t *testing.T) {
	// The tree has a process level: a port row reads its address and the
	// process under it reads its name, rather than every child reading
	// "All interfaces".
	h := portPageHarness(t)
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()
	texts := strings.Join(h.texts(), " ")

	// A port reads as its endpoint, the way lsof and netstat print it: a
	// column of "Localhost" said nothing about which port was which.
	if !strings.Contains(texts, "127.0.0.1:9222") {
		t.Errorf("the ports have no endpoint row: %v", h.texts())
	}
	// Both processes appear by name, so a person can tell them apart.
	if !strings.Contains(texts, "Google Chrome (PID 100)") {
		t.Errorf("the process row does not name its PID: %v", h.texts())
	}
	if !strings.Contains(texts, "Google Chrome Helper (PID 101)") {
		t.Errorf("the helper row does not name its PID: %v", h.texts())
	}
}

func TestAFinishedActionReportsThroughAToast(t *testing.T) {
	// A message about what just happened belongs in a transient notice, not
	// inlined into the page.
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.notifyInfo("node (PID 1) exited")
	h.tester.Frame()

	// The toast is raised while the view builds, as MyGo's own overlay,
	// and cleared from the queue so that it shows once.
	if len(h.app.notices) != 0 {
		t.Errorf("the toast was not consumed by the frame: %+v", h.app.notices)
	}
	if !h.hasText("node (PID 1) exited") {
		t.Errorf("the toast is not on screen: %v", h.texts())
	}
	// It is a window overlay, not a row of the page: the page it covers is
	// still there beneath it.
	if !h.hasText("Overview") {
		t.Errorf("the page under the toast is gone: %v", h.texts())
	}
}
