package desktopui

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
)

// The tray's update card draws the same answer as the window's dialog, in a
// window of its own, so that checking from the tray does not have to bring
// the window forward.

func updateCardHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.tester = ui.NewTester(h.app.UpdateCard, 360, 220)
	return h
}

func TestTheUpdateCardSaysWhenTheBuildHasNoSource(t *testing.T) {
	previous := updateSource
	updateSource = ""
	defer func() { updateSource = previous }()

	h := updateCardHarness(t)
	h.app.Version = "0.1.0"
	h.app.OpenUpdates()
	h.tester.Frame()

	if _, ok := h.tester.Find(h.app.strings.Settings.UpdateTitle); !ok {
		t.Fatalf("the card was not drawn: %v", h.texts())
	}
	if _, ok := h.tester.Find(h.app.strings.Settings.NoUpdateSource); !ok {
		t.Errorf("the card does not say the build has no source: %v", h.texts())
	}
	if _, ok := h.tester.Find(h.app.strings.Settings.UpdateCurrent); !ok {
		t.Errorf("the card does not name this build: %v", h.texts())
	}
}

func TestTheUpdateCardShowsTheCheckAndItsAnswer(t *testing.T) {
	h := updateCardHarness(t)
	h.app.updates.open = true
	h.app.updates.checking = true
	h.tester.Frame()
	if _, ok := h.tester.Find(h.app.strings.Chrome.Loading); !ok {
		t.Fatalf("the checking card does not say it is loading: %v", h.texts())
	}

	h.app.updates.checking = false
	h.app.updates.latest = "9.9.9"
	h.app.updates.available = "9.9.9"
	h.tester.Frame()
	if _, ok := h.tester.Find("9.9.9"); !ok {
		t.Errorf("the card does not name the newer version: %v", h.texts())
	}
	if _, ok := h.tester.Find(h.app.strings.Settings.UpdateAvailable); !ok {
		t.Errorf("the card does not say an update is available: %v", h.texts())
	}

	h.app.updates.available = ""
	h.app.updates.latest = "0.1.0"
	h.tester.Frame()
	if _, ok := h.tester.Find(h.app.strings.Settings.UpdateNone); !ok {
		t.Errorf("the card does not say the build is current: %v", h.texts())
	}
}

func TestClosingTheUpdateCardDismissesItAndClosesTheWindow(t *testing.T) {
	h := updateCardHarness(t)
	closed := 0
	h.app.OnUpdateCardClose = func() { closed++ }
	h.app.updates.open = true
	h.app.updates.checkErr = errNoUpdateSource
	h.tester.Frame()

	if err := h.tester.Click(h.app.strings.Common.Close); err != nil {
		t.Fatalf("the card has no Close button: %v", err)
	}
	h.tester.Frame()

	if h.app.updates.open {
		t.Error("the card's answer was not dismissed")
	}
	if closed != 1 {
		t.Errorf("the card's window was closed %d times, want once", closed)
	}
}

func TestTheUpdateCardIsToldWhenTheAnswerChanges(t *testing.T) {
	previous := updateSource
	updateSource = ""
	defer func() { updateSource = previous }()

	h := updateCardHarness(t)
	changes := 0
	h.app.OnUpdatesChanged = func() { changes++ }

	h.app.OpenUpdates()
	if changes != 1 {
		t.Errorf("the card was told %d times of an answer that needed no check, want once", changes)
	}
	if h.app.updates.checkErr == nil {
		t.Error("the card has no error to show")
	}
}

func TestTheUpdateCardIsToldAgainWhenASlowCheckAnswers(t *testing.T) {
	// Without the second telling, a card would sit on "checking" until some
	// other redraw happened to reach it.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"9.9.9"}`))
	}))
	defer server.Close()

	previous := updateSource
	updateSource = server.URL
	defer func() { updateSource = previous }()

	h := updateCardHarness(t)
	h.app.Version = "0.1.0"
	var mu sync.Mutex
	changes := 0
	h.app.OnUpdatesChanged = func() {
		mu.Lock()
		changes++
		mu.Unlock()
	}

	h.app.OpenUpdates()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.app.viewMu.Lock()
		available := h.app.updates.available
		h.app.viewMu.Unlock()
		if available != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if h.app.updates.available != "9.9.9" {
		t.Fatalf("the answer never arrived: %+v", h.app.updates)
	}
	mu.Lock()
	defer mu.Unlock()
	if changes < 2 {
		t.Errorf("the card was told %d times, want the check and its answer", changes)
	}
}

func TestACheckFromTheTrayDoesNotAlsoOpenTheWindowsDialog(t *testing.T) {
	// With the window open, a tray check drew both the card and the window's
	// dialog: the state only said "an answer is up", not where it belongs.
	previous := updateSource
	updateSource = ""
	defer func() { updateSource = previous }()

	h := updateCardHarness(t)
	h.app.Version = "0.1.0"
	h.app.Model.SetTab(desktop.TabSettings)

	h.app.OpenUpdatesCard()
	h.tester.Frame()
	if _, ok := h.tester.Find(h.app.strings.Settings.UpdateCurrent); !ok {
		t.Fatalf("the card did not draw the answer: %v", h.texts())
	}

	window := ui.NewTester(h.app.View, 1180, 760)
	window.Frame()
	if _, ok := window.Find(h.app.strings.Settings.UpdateCurrent); ok {
		t.Fatalf("the window drew the answer too: %v", window.Texts())
	}
}

func TestTheWindowsDialogClosesTheCardItReplaces(t *testing.T) {
	h := newHarness(t, nil)
	closed := 0
	h.app.OnUpdateCardClose = func() { closed++ }
	h.app.updates.open = true
	h.app.updates.inCard = true

	h.app.OpenUpdates()

	if closed != 1 {
		t.Errorf("the card was closed %d times, want once", closed)
	}
	if h.app.updates.inCard {
		t.Error("the answer stayed on the card")
	}
}
