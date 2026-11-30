package desktopui

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

const releaseTestPath = `C:\Temp\locked.txt`

// loadFileOwner shows one owner row for the release tests.
func loadFileOwner(t *testing.T, h *harness, owner domain.FileOwner) {
	t.Helper()
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.Model.Apply(desktop.FilesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.FileOwner]{
			Complete: true,
			Data:     []domain.FileOwner{owner},
		},
	})
	h.tester.Frame()
}

// seedProcess gives the fake system the process a row names, owned by owner.
func seedProcess(h *harness, pid int32, owner string) {
	h.system.mu.Lock()
	defer h.system.mu.Unlock()
	h.system.processes = append(h.system.processes, domain.Process{PID: pid, Name: "builder", Username: owner})
}

// confirmRelease clicks the row's action and the confirmation.
func confirmRelease(t *testing.T, h *harness) {
	t.Helper()
	if err := h.tester.Click(h.app.strings.Release.Button); err != nil {
		t.Fatalf("the release button is missing: %v", err)
	}
	h.tester.Frame()
	if err := h.tester.Click(h.app.strings.Release.Confirm); err != nil {
		t.Fatalf("the confirmation did not open: %v", err)
	}
}

func releaseCalls(h *harness) int {
	h.system.mu.Lock()
	defer h.system.mu.Unlock()
	return len(h.system.released)
}

func waitForRelease(t *testing.T, h *harness, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for releaseCalls(h) < want {
		if time.Now().After(deadline) {
			t.Fatalf("%d releases ran, want %d", releaseCalls(h), want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// waitForToast waits until the page shows text. A refusal is proven by its
// notice, not by a sleep: a sleep that ends before the action ran would pass
// the tests below for the wrong reason.
func waitForToast(t *testing.T, h *harness, text string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.tester.Frame()
		if h.hasText(text) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the notice %q never appeared: %v", text, h.texts())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// A row that says which process holds a path offers the two ways to free it:
// ending the process, and closing just the handle it holds. The second is
// confirmed, and the confirmation carries the PID, the handle and the path
// the page showed.
func TestFilesPageReleasesAHandle(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	seedProcess(h, 7, "dev")
	loadFileOwner(t, h, domain.FileOwner{PID: 7, Process: "builder", Path: releaseTestPath, FD: "55"})

	confirmRelease(t, h)
	waitForRelease(t, h, 1)

	h.system.mu.Lock()
	got := h.system.released[0]
	h.system.mu.Unlock()
	if got.pid != 7 || got.handle != 55 || got.path != releaseTestPath {
		t.Errorf("released %+v, want process 7 handle 55 %s", got, releaseTestPath)
	}
}

// The same boundary the terminator holds: another user's process is refused
// before the platform is asked.
func TestFilesPageRefusesAnotherUsersHandle(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	seedProcess(h, 7, "someone")
	loadFileOwner(t, h, domain.FileOwner{PID: 7, Process: "builder", Path: releaseTestPath, FD: "55"})

	confirmRelease(t, h)
	waitForToast(t, h, h.app.strings.Release.NotOwned)
	if got := releaseCalls(h); got != 0 {
		t.Errorf("%d releases ran for another user's process, want none", got)
	}
}

// And the tool never closes a handle it holds itself.
func TestFilesPageRefusesReleasingItsOwnHandle(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	seedProcess(h, int32(os.Getpid()), "dev")
	loadFileOwner(t, h, domain.FileOwner{PID: int32(os.Getpid()), Process: "syskit-gui", Path: releaseTestPath, FD: "55"})

	confirmRelease(t, h)
	waitForToast(t, h, h.app.strings.Release.Self)
	if got := releaseCalls(h); got != 0 {
		t.Errorf("%d releases ran for SysKit itself, want none", got)
	}
}

// A failed release is reported, and the row stays where it was.
func TestFilesPageReportsAFailedRelease(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	seedProcess(h, 7, "dev")
	h.system.mu.Lock()
	h.system.releaseErr = errors.New("boom")
	h.system.mu.Unlock()
	loadFileOwner(t, h, domain.FileOwner{PID: 7, Process: "builder", Path: releaseTestPath, FD: "55"})

	confirmRelease(t, h)
	waitForRelease(t, h, 1)
	waitForToast(t, h, fmt.Sprintf(h.app.strings.Release.Failed, "boom"))
}
