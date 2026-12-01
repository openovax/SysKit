package desktopui

import (
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// Typing, which no test had driven: every search test set the model directly,
// so the path a person takes — keystrokes into a field, then the frame that
// syncs it — was never exercised. The sync copies the model into the widget
// fields before each build and writes the widget fields back after, and doing
// that in the wrong order would swallow what was typed.

func TestTypingInTheSearchBoxFiltersTheTable(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Complete: true, Data: []domain.Process{
			{PID: 10, Name: "node", Username: "dev"},
			{PID: 20, Name: "postgres", Username: "postgres"},
		}},
	})
	h.tester.Frame()
	if !h.hasText("postgres") {
		t.Fatalf("both processes should show: %v", h.texts())
	}

	// Focus the field and type, as a person does.
	h.tester.Click("Filter what is shown")
	h.tester.Type("node")
	h.tester.Frame()

	if got := h.app.Model.Search(); got != "node" {
		t.Fatalf("search %q, want what was typed", got)
	}
	texts := strings.Join(h.texts(), " ")
	if strings.Contains(texts, "postgres") {
		t.Errorf("a row the search excludes is still shown: %v", h.texts())
	}
	if !strings.Contains(texts, "node") {
		t.Errorf("the matching row is gone: %v", h.texts())
	}
}

// The periodic list carries no command line, which a search matches, so the
// first text typed asks for the whole list at once; the keys after it
// filter what arrives.
func TestTypingInTheSearchBoxAsksForTheWholeListOnce(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Complete: true, Data: []domain.Process{
			{PID: 10, Name: "node", Username: "dev"},
		}},
	})
	h.tester.Frame()
	if got := h.system.fullProcessScanCount(); got != 0 {
		t.Fatalf("%d command-line reads before typing, want none", got)
	}

	h.tester.Click("Filter what is shown")
	h.tester.Type("node")
	h.tester.Frame()

	deadline := time.Now().Add(2 * time.Second)
	for h.system.fullProcessScanCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if got := h.system.fullProcessScanCount(); got != 1 {
		t.Errorf("%d command-line reads for the first keystroke, want 1", got)
	}
	// The periodic read is not what a search asks for.
	if got := h.system.tableScanCount(); got != 0 {
		t.Errorf("%d table reads from typing, want none", got)
	}
}

func TestTypingAPathReachesTheFileQuestion(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()

	h.tester.Click("Choose a file or a folder")
	h.tester.Type("/tmp/example.log")
	h.tester.Frame()

	if got := h.app.filePath; got != "/tmp/example.log" {
		t.Fatalf("the field holds %q, want what was typed", got)
	}
	// Typing is not asking: the model holds no question yet, so the
	// periodic refresh collects nothing for a half-typed path.
	if got := h.app.Model.FileQuery().Path; got != "" {
		t.Fatalf("typing wrote %q into the question before it was asked", got)
	}
	if _, _, calls := h.system.fileScan(); calls != 0 {
		t.Errorf("%d scans for a path nobody asked about, want none", calls)
	}
	// Asking then collects exactly that path.
	h.tester.Click("Find")
	h.settle(t)
	if _, path, calls := h.system.fileScan(); calls == 0 || path != "/tmp/example.log" {
		t.Errorf("%d scans of %q, want one of the typed path", calls, path)
	}
}

func TestTypingAPIDReachesTheProcessQuestion(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.tester.Frame()
	if err := h.tester.Click("What a process holds"); err != nil {
		t.Fatalf("switch to the process question: %v", err)
	}
	h.tester.Frame()

	h.tester.Click("Process ID field")
	h.tester.Type("4321")
	h.tester.Frame()
	if got := h.app.filePID; got != "4321" {
		t.Fatalf("the field holds %q, want 4321", got)
	}

	h.tester.Click("Find")
	h.settle(t)
	if got := h.app.Model.FileQuery().PID; got != "4321" {
		t.Errorf("the question asks about PID %q, want 4321", got)
	}
	if _, _, calls := h.system.fileScan(); calls == 0 {
		t.Error("the question collected nothing")
	}
}

func TestTheHandleModeHeaderDescribesTheHandleTable(t *testing.T) {
	// The heading reads the section on screen: with the handle table shown,
	// a loaded handle list must not read "Not loaded" above its own rows.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.fileMode = fileModeHandle
	h.app.Model.Apply(desktop.HandlesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Handle]{Complete: true, Data: []domain.Handle{
			{PID: 10, Process: "node", Type: "file", HandleID: "3", Name: "/tmp/log"},
		}},
	})
	h.tester.Frame()

	// The heading reports the handles, not nothing.
	state, _, _, _, _ := h.app.pageStatus()
	if state != desktop.StateReady {
		t.Errorf("state %q with a loaded handle table, want ready", state)
	}
	if got := h.app.pageCount(); got != 1 {
		t.Errorf("%d rows counted, want the handle row", got)
	}
}

func TestAFailedFileQuestionSaysSoInsteadOfAskingAgain(t *testing.T) {
	// Launching with --pid for a process that no longer exists runs the
	// question, fails it, and the body still read "Ask a question" under a
	// pill that said "failed": the page contradicted itself about whether
	// anything had been asked.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.fileMode = fileModeHandle
	h.app.Model.Apply(desktop.FailedEvent{
		What: desktop.KindHandles,
		Gen:  1,
		Err:  domain.ErrProcessNotFound,
	})
	h.tester.Frame()

	if !h.hasText("Could not answer the question") {
		t.Errorf("a failed question shows no failure state: %v", h.texts())
	}
	if h.hasText("Ask a question") {
		t.Errorf("a failed question still asks for one: %v", h.texts())
	}
}
