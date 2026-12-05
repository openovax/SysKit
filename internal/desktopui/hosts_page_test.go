package desktopui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/hostsfile"
	"github.com/openovax/syskit/internal/service"
)

// hostsApplyRecorder records what a save handed the platform. The save
// runs on its own goroutine, so the recorded values are read under the
// same lock they are written with.
type hostsApplyRecorder struct {
	mu      sync.Mutex
	content []byte
	hash    string
}

func (r *hostsApplyRecorder) apply(_ context.Context, content []byte, expectHash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.content = append([]byte(nil), content...)
	r.hash = expectHash
	return nil
}

// wait returns what the applier was given, waiting until it was given.
func (r *hostsApplyRecorder) wait(t *testing.T) ([]byte, string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		content, hash, saved := r.saved()
		if saved {
			return content, hash
		}
		if time.Now().After(deadline) {
			t.Fatal("the save never reached the applier")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// saved returns what the applier was given, and whether it was called.
func (r *hostsApplyRecorder) saved() ([]byte, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.content, r.hash, r.content != nil
}

// loadHostsPage shows the hosts page over the given file, with the save
// pointed at a recorder instead of an elevation prompt.
func loadHostsPage(t *testing.T, data []byte) (*harness, *hostsApplyRecorder) {
	t.Helper()
	h := newHarness(t, func(h *harness) {
		h.system.mu.Lock()
		h.system.hostsData = append([]byte(nil), data...)
		h.system.mu.Unlock()
	})
	t.Cleanup(h.app.Close)
	recorder := &hostsApplyRecorder{}
	h.app.Controller.Services().Hosts = service.NewHostsServiceWith(h.system, recorder.apply)
	h.app.Model.SetTab(desktop.TabHosts)
	h.tester.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		loaded := h.app.hostsLoaded
		err := h.app.hostsErr
		h.app.viewMu.Unlock()
		if loaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hosts file never loaded: %s", err)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
	h.tester.Frame()
	return h, recorder
}

// The page opens with the machine's mappings as editable rows, and a save
// writes the edited row through the platform's applier with the hash of what
// was read.
func TestHostsPageLoadsEditsAndSaves(t *testing.T) {
	original := "127.0.0.1 localhost\r\n"
	h, recorder := loadHostsPage(t, []byte(original))
	if !h.hasText(h.app.strings.Hosts.Address) {
		t.Fatalf("the table headers are missing: %v", h.texts())
	}
	if len(h.app.hostsDrafts) != 1 || h.app.hostsDrafts[0].address != "127.0.0.1" {
		t.Fatalf("drafts = %+v", h.app.hostsDrafts)
	}

	h.app.hostsDrafts[0].names = "localhost api.local"
	h.app.saveHosts()
	applied, appliedHash := recorder.wait(t)
	if !strings.Contains(string(applied), "localhost api.local") {
		t.Fatalf("applied = %q", applied)
	}
	if appliedHash != hostsfile.Hash([]byte(original)) {
		t.Fatalf("hash = %q, want the hash of what was read", appliedHash)
	}
}

// A row that would not parse is refused before the prompt, not after it.
func TestHostsPageRefusesAnInvalidRow(t *testing.T) {
	h, recorder := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	h.app.hostsDrafts[0].address = "not-an-ip"
	h.app.saveHosts()
	if applied, _, saved := recorder.saved(); saved {
		t.Fatalf("an invalid row reached the applier: %q", applied)
	}
	if got := lastNotice(h.app); got != fmt.Sprintf(h.app.strings.Hosts.Problems, 1) {
		t.Fatalf("notice = %q, want the problem count", got)
	}
}

// The raw view is the same document as text; editing it and going back
// parses the typed text into rows.
func TestHostsRawViewRoundTrips(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\r\n"))
	h.app.hostsView = 1
	h.app.applyHostsViewChange()
	if !strings.Contains(h.app.hostsRaw, "127.0.0.1 localhost") {
		t.Fatalf("raw = %q", h.app.hostsRaw)
	}
	h.app.hostsRaw = "127.0.0.1 localhost\r\n10.0.0.5 db.dev\r\n"
	h.app.hostsRawEdited = true // what the text area's change event runs
	h.app.hostsView = 0
	h.app.applyHostsViewChange()
	if len(h.app.hostsDrafts) != 2 || h.app.hostsDrafts[1].address != "10.0.0.5" {
		t.Fatalf("drafts after raw = %+v", h.app.hostsDrafts)
	}
}

// Adding and deleting rows is local until a save: the page reports the
// document dirty and the count follows.
func TestHostsPageAddsAndDeletesRows(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	if h.app.hostsDirty() {
		t.Fatal("a freshly loaded document reads dirty")
	}
	h.app.addHostsRow()
	if len(h.app.hostsDrafts) != 2 || !h.app.hostsDirty() {
		t.Fatalf("after add: %d rows, dirty=%v", len(h.app.hostsDrafts), h.app.hostsDirty())
	}
	h.app.deleteHostsRow(1)
	if len(h.app.hostsDrafts) != 1 {
		t.Fatalf("%d rows after delete, want 1", len(h.app.hostsDrafts))
	}
}

// Deleting one row must keep the edits held in the others. The delete used
// to rebuild every draft from its edited value, which made the survivors
// read as untouched, so a save wrote their original lines back.
func TestHostsDeleteKeepsTheOtherRowsEdits(t *testing.T) {
	h, recorder := loadHostsPage(t, []byte("127.0.0.1 localhost\n10.0.0.5 db.dev\n10.0.0.6 api.dev\n"))
	h.app.hostsDrafts[0].names = "localhost api.local"
	h.app.deleteHostsRow(1)
	h.app.saveHosts()
	applied, _ := recorder.wait(t)
	text := string(applied)
	if !strings.Contains(text, "localhost api.local") {
		t.Fatalf("applied = %q, want the edit on the surviving row", text)
	}
	if strings.Contains(text, "db.dev") {
		t.Fatalf("applied = %q, want the deleted row gone", text)
	}
}

// A finding is said in the reader's language: the core only carries values.
func TestHostsFindingTextIsLocalized(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	got := h.app.hostsFindingText(hostsfile.Finding{Line: 3, Kind: hostsfile.FindingBadAddress, Address: "nope"})
	if !strings.Contains(got, "not an IP") || !strings.Contains(got, "nope") {
		t.Fatalf("finding = %q, want the English message", got)
	}
	if strings.Contains(got, "3") {
		t.Fatalf("finding = %q, want no file line the page does not show", got)
	}
}

// An edit is reported until the page reloads, whichever view it is seen in:
// the flag follows the page's change events, not a recomputation.
func TestHostsDirtyFollowsThePageEventsAndSurvivesTheView(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	if h.app.hostsDirty() {
		t.Fatal("a freshly loaded document reads dirty")
	}
	h.app.hostsDrafts[0].names = "localhost api.local"
	h.app.hostsTouched = true // what the field's change event runs
	h.app.hostsView = 1
	h.app.applyHostsViewChange()
	if !h.app.hostsDirty() {
		t.Fatal("the edit was lost when the raw view opened")
	}
	h.app.hostsView = 0
	h.app.applyHostsViewChange()
	if !h.app.hostsDirty() {
		t.Fatal("the edit was lost when the list view came back")
	}
	if h.app.hostsDrafts[0].origNames != "localhost" {
		t.Fatalf("the drafts were rebuilt from the text nobody typed: %+v", h.app.hostsDrafts[0])
	}
}

// A reload that lands after the page was edited keeps the edits: the page
// already says it is edited, and replacing it would silently drop them.
func TestHostsLateLoadKeepsTheEdits(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	h.app.hostsDrafts[0].names = "localhost edited"
	h.app.hostsTouched = true
	h.app.loadHosts()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		h.tester.Frame()
		time.Sleep(2 * time.Millisecond)
	}
	h.tester.Frame()
	if h.app.hostsDrafts[0].names != "localhost edited" || !h.app.hostsDirty() {
		t.Fatalf("the late load replaced the edits: %+v", h.app.hostsDrafts)
	}
}

// Through the widgets themselves, an edit made in the list survives a
// switch to the raw text and back.
func TestHostsViewSwitchKeepsTheEditThroughTheWidgets(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	head, ok := h.tester.Find(h.app.strings.Hosts.Comment)
	if !ok {
		t.Fatalf("no comment column header: %v", h.texts())
	}
	h.tester.ClickAt(head.X+head.W/2, head.Y+head.H+hostsRowHeight/2)
	h.tester.Frame()
	h.tester.Type("hello")
	h.tester.Frame()
	if !h.app.hostsDirty() {
		t.Fatalf("a typed comment does not read dirty: %+v", h.app.hostsDrafts)
	}
	if err := h.tester.Click(h.app.strings.Hosts.Raw); err != nil {
		t.Fatalf("switch to the raw view: %v", err)
	}
	h.tester.Frame()
	if err := h.tester.Click(h.app.strings.Hosts.List); err != nil {
		t.Fatalf("switch back to the list: %v", err)
	}
	h.tester.Frame()
	if !h.app.hostsDirty() {
		t.Fatal("the edit was lost through the view switch")
	}
}

// A reload over unsaved rows asks first; the rows stay until it is answered.
func TestHostsReloadAsksBeforeDiscardingEdits(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	h.app.hostsDrafts[0].names = "localhost changed"
	h.app.hostsTouched = true // what the field's change event runs
	h.app.requestHostsReload()
	if !h.app.pendingHostsDiscard {
		t.Fatal("a dirty reload did not ask")
	}
	if h.app.hostsDrafts[0].names != "localhost changed" {
		t.Fatal("the edits were dropped before the ask was answered")
	}
}

// The save bar keeps one shape in every state: the save button is built
// before there is anything to save, disabled, and an edit changes the
// status line's words rather than the bar dropping the line for another.
// Assistive technology finds elements by the place they hold, so a line
// that comes and goes is one a reader may still name after it left.
func TestHostsSaveBarKeepsItsShape(t *testing.T) {
	h, _ := loadHostsPage(t, []byte("127.0.0.1 localhost\n"))
	s := h.app.strings
	save, ok := h.tester.AccessByRole(ui.RoleButton, s.Hosts.Save)
	if !ok {
		t.Fatalf("no save button before an edit: %v", h.texts())
	}
	if !save.Disabled {
		t.Fatal("the save button reads enabled with nothing to save")
	}
	if _, ok := h.tester.Access(s.Hosts.NoChanges); !ok {
		t.Fatalf("no status line before an edit: %v", h.texts())
	}

	h.app.hostsDrafts[0].names = "localhost api.local"
	h.app.hostsTouched = true // what the field's change event runs
	h.tester.Frame()
	save, ok = h.tester.AccessByRole(ui.RoleButton, s.Hosts.Save)
	if !ok {
		t.Fatalf("the save button left the bar after an edit: %v", h.texts())
	}
	if save.Disabled {
		t.Fatal("the save button reads disabled with an edit to save")
	}
	if _, ok := h.tester.Access(s.Hosts.Unsaved); !ok {
		t.Fatalf("the edited status line is missing: %v", h.texts())
	}

	h.app.hostsDrafts[0].address = "not-an-ip"
	h.tester.Frame()
	save, ok = h.tester.AccessByRole(ui.RoleButton, s.Hosts.Save)
	if !ok || !save.Disabled {
		t.Fatalf("the save button with a bad address: found=%v, %+v", ok, save)
	}
	if _, ok := h.tester.Access(s.Hosts.Blocked); !ok {
		t.Fatalf("the blocked status line is missing: %v", h.texts())
	}
}
