package desktopui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// The port tree and the termination flow, which are the two behaviours that
// change what the window does rather than how it looks.

func TestThePortPageShowsProgramsWithTheirPorts(t *testing.T) {
	h := newHarness(t, nil)
	// Two helpers of one browser and one unrelated server, which is the
	// shape the page exists to make readable.
	h.system.mu.Lock()
	h.system.processes = []domain.Process{
		{PID: 100, PPID: 1, Name: "Google Chrome", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 101, PPID: 100, Name: "Google Chrome Helper", Username: "dev", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 200, PPID: 1, Name: "node", Username: "dev", Executable: "/opt/homebrew/bin/node"},
	}
	h.system.ports = []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9222, State: "LISTEN", PID: 100},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9223, State: "LISTEN", PID: 101},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 3000, State: "LISTEN", PID: 200},
	}
	h.system.mu.Unlock()

	// A real session lists processes for the tree to group by; the page
	// relies on that list, so the test provides it as the model holds it.
	processes := append([]domain.Process(nil), h.system.processes...)
	ports := append([]domain.Port(nil), h.system.ports...)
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

	texts := strings.Join(h.texts(), " ")
	// The program is a folder row, and its count says what is under it.
	if !strings.Contains(texts, "Google Chrome") {
		t.Errorf("the browser is not on the page: %v", h.texts())
	}
	if !strings.Contains(texts, "2 ports") {
		t.Errorf("the folder does not gather both helpers' ports: %v", h.texts())
	}
	// Groups start folded: the page opens on the programs, and a port
	// appears when a person opens the program that holds it.
	for _, port := range []string{"9222", "9223", "3000"} {
		if strings.Contains(texts, port) {
			t.Errorf("port %s shows without opening its program: %v", port, h.texts())
		}
	}

	// Opened, the tree shows each port under its program and process.
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()
	texts = strings.Join(h.texts(), " ")
	for _, port := range []string{"9222", "9223", "3000"} {
		if !strings.Contains(texts, port) {
			t.Errorf("port %s is not on the opened page: %v", port, h.texts())
		}
	}
}

func TestThePortTreeShowsProgramsThenProcessesThenPorts(t *testing.T) {
	// The two groupings were merged: one tree says both what a program uses
	// and which of its processes holds what, so there is nothing to switch.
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
	openAllGroups(h, buildTreeFor(h))
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	// The program, both processes with their PIDs, and the ports' numbers.
	for _, want := range []string{"Google Chrome", "Google Chrome Helper", "100", "101", "9222", "9223"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the tree does not show %q: %v", want, h.texts())
		}
	}
	// The grouping switch is gone.
	if strings.Contains(texts, "Process tree") {
		t.Errorf("the merged page still offers a grouping switch: %v", h.texts())
	}
}

// --- termination ---------------------------------------------------------

func TestTerminateOpensAConfirmationNamingTheProcess(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{{
				PID: 4321, Name: "node", Username: "dev",
				Cmdline: "node /Users/dev/src/api/server.js",
			}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()

	if err := h.tester.Click("Terminate"); err != nil {
		t.Fatalf("click Terminate: %v", err)
	}
	h.tester.Frame()

	// The dialog names the process, says what it costs, and offers a way
	// out, so a person can tell one "node" from another.
	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Terminate process?", "node", "4321", "cannot be undone", "Cancel", "Terminate process"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the confirmation is missing %q: %v", want, h.texts())
		}
	}
	// Nothing has been sent yet: the dialog is a question, not the act.
	h.system.mu.Lock()
	calls := h.system.terminateCalls
	h.system.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d terminations before confirming, want none", calls)
	}
}

func TestTheConfirmationNamesTheCommandLineTheTableLeavesOut(t *testing.T) {
	h := newHarness(t, nil)
	const cmdline = "node --inspect server.js"
	h.system.mu.Lock()
	h.system.processes = []domain.Process{{
		PID: 4321, Name: "node", Username: "dev", Cmdline: cmdline,
	}}
	h.system.mu.Unlock()

	h.app.Model.SetTab(desktop.TabProcesses)
	// The periodic list carries no command line: the confirmation has to
	// read the process in full to tell one "node" from another.
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data:     []domain.Process{{PID: 4321, Name: "node", Username: "dev"}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()

	if err := h.tester.Click("Terminate"); err != nil {
		t.Fatalf("click Terminate: %v", err)
	}
	if !waitForProcessDetail(h, "4321", 2*time.Second) {
		t.Fatal("the confirmation asked for no full read")
	}
	h.tester.Frame()
	if texts := strings.Join(h.texts(), " "); !strings.Contains(texts, cmdline) {
		t.Errorf("the confirmation does not name the command line: %v", h.texts())
	}
}

func TestCancellingTheConfirmationSendsNothing(t *testing.T) {
	h := newHarness(t, nil)
	openConfirmation(h)
	if err := h.tester.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	h.tester.Frame()

	if h.app.pendingKill != nil {
		t.Error("the confirmation is still open after Cancel")
	}
	h.system.mu.Lock()
	calls := h.system.terminateCalls
	h.system.mu.Unlock()
	if calls != 0 {
		t.Errorf("%d terminations after Cancel, want none", calls)
	}
}

func TestConfirmingAsksPolitely(t *testing.T) {
	h := newHarness(t, nil)
	openConfirmation(h)
	if err := h.clickKillConfirm(); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	h.settle(t)

	h.system.mu.Lock()
	kinds := append([]domain.TerminationKind(nil), h.system.signalled...)
	pid := h.system.terminatedPID
	h.system.mu.Unlock()
	if len(kinds) != 1 || kinds[0] != domain.TerminateAsk {
		t.Fatalf("signals %v, want one polite request", kinds)
	}
	if pid != 4321 {
		t.Errorf("signalled PID %d, want 4321", pid)
	}
}

func TestAProcessOfAnotherUserIsRefusedInTheWindow(t *testing.T) {
	// The service refuses it; the window must say why rather than appear to
	// fail silently.
	h := newHarness(t, nil)
	h.system.mu.Lock()
	h.system.terminateErr = domain.ErrNotOwned
	h.system.mu.Unlock()

	openConfirmation(h)
	if err := h.clickKillConfirm(); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	h.settle(t)

	found := false
	for _, text := range h.texts() {
		if strings.Contains(text, "belongs to another user") {
			found = true
		}
	}
	if !found {
		t.Errorf("the refusal is not reported: %v", h.texts())
	}
}

func TestAPoliteRequestThatFailsOffersTheForcedOne(t *testing.T) {
	h := newHarness(t, nil)
	h.system.mu.Lock()
	// The process ignored the polite request: the platform reports it as
	// still running.
	h.system.terminateErr = errors.New("still running")
	h.system.mu.Unlock()

	openConfirmation(h)
	if err := h.clickKillConfirm(); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	h.settle(t)

	if h.app.pendingKill == nil {
		t.Fatal("the forced request was not offered after the polite one failed")
	}
	if !h.app.killForce {
		t.Error("the reopened confirmation is not the forced one")
	}
	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Forcing it may corrupt") {
		t.Errorf("the forced confirmation does not warn: %v", h.texts())
	}
}

// A platform that has no polite request still lets the person end the
// process: the answer is the forced confirmation, not a refusal.
func TestAPlatformWithoutAPoliteRequestOffersTheForcedOne(t *testing.T) {
	h := newHarness(t, nil)
	h.system.mu.Lock()
	h.system.terminateErr = domain.ErrUnsupportedTermination
	h.system.mu.Unlock()

	openConfirmation(h)
	if err := h.clickKillConfirm(); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	h.settle(t)

	if h.app.pendingKill == nil {
		t.Fatal("the forced request was not offered where no polite one exists")
	}
	if !h.app.killForce {
		t.Error("the reopened confirmation is not the forced one")
	}
	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Forcing it may corrupt") {
		t.Errorf("the forced confirmation does not warn: %v", h.texts())
	}
	if !strings.Contains(lastNotice(h.app), "no polite request") {
		t.Errorf("the notice does not say why the polite request was skipped: %q", lastNotice(h.app))
	}
}

// openConfirmation puts a process on screen and opens the dialog for it.
//
// The process is registered with the platform as well as the model: ending
// one looks it up through the provider first, so a model-only row would be
// reported as no longer running.
func openConfirmation(h *harness) {
	h.system.mu.Lock()
	h.system.processes = []domain.Process{{
		PID: 4321, Name: "node", Username: "dev",
		Cmdline: "node /Users/dev/src/api/server.js",
	}}
	h.system.mu.Unlock()

	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Complete: true,
			Data: []domain.Process{{
				PID: 4321, Name: "node", Username: "dev",
				Cmdline: "node /Users/dev/src/api/server.js",
			}},
		},
	})
	h.app.Model.SelectProcess("4321")
	h.tester.Frame()
	_ = h.tester.Click("Terminate")
	h.tester.Frame()
}

// clickKillConfirm presses the confirmation's button. Its label differs
// from the details panel's on purpose: two controls with one name leave a
// person, and a screen reader, unsure which will act.
func (h *harness) clickKillConfirm() error {
	return h.tester.Click("Terminate process")
}
