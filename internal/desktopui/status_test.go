package desktopui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// The header and the empty states are what a person reads before the
// table. They have to stay short, and they must not claim a machine has
// nothing when the system simply refused to say.

func TestStatusLineStaysShortAndKeepsTheReasonInItsTooltip(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 1, Name: "launchd"}},
			Complete: false,
			Warnings: []string{"partial result: process scan: 239× invalid argument, 1× invalid pid 0"},
		},
	})
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "partial") {
		t.Errorf("the header does not say the page is partial: %v", h.texts())
	}
	// The long warning belongs in the tooltip, not inline: inline it pushes
	// the heading and the buttons out of place.
	if strings.Contains(texts, "239×") {
		t.Errorf("the warning is printed inline, which overflows the header: %v", h.texts())
	}
	if strings.Contains(texts, "partial result:") {
		t.Errorf("the header repeats words it already said: %v", h.texts())
	}
}

// A refresh of a page that already shows rows must not move the header.
//
// The ports page collects ports and process names as two answers, and each
// answer that lands redraws the header: the count keeps its place while the
// second one is still in flight.
func TestARefreshDoesNotMoveTheHeader(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabPorts)
	at := time.Date(2026, time.November, 29, 16, 27, 26, 0, time.UTC)
	h.app.Model.Apply(desktop.PortsLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Port]{
		Complete:    true,
		CollectedAt: at,
		Data: []domain.Port{
			{Protocol: "tcp", LocalAddr: "*", LocalPort: 53, PID: 10, Process: "dns"},
		},
	}})
	h.tester.Frame()

	meta := fmt.Sprintf("%d %s · %s", 1, h.app.strings.Status.Rows, localClock(at))
	before, ok := h.tester.Find(meta)
	if !ok {
		t.Fatalf("the header shows no count: %v", h.texts())
	}

	h.app.Model.Apply(desktop.StartedEvent{What: desktop.KindPorts, Gen: 2})
	h.tester.Frame()

	after, ok := h.tester.Find(meta)
	if !ok {
		t.Fatalf("the count disappeared while refreshing: %v", h.texts())
	}
	if after.X != before.X {
		t.Errorf("the header moved while refreshing: count x %.1f -> %.1f", before.X, after.X)
	}
}

// The header's detail line keeps its slot: the count opens the warnings
// when they exist, and reads as the text it is when they do not — the same
// element in the same place, so assistive technology never drops the line
// and finds a button where the count was.
func TestTheHeaderDetailLineKeepsItsSlot(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	at := time.Date(2026, time.November, 29, 16, 27, 26, 0, time.UTC)
	meta := fmt.Sprintf("%d %s · %s", 1, h.app.strings.Status.Rows, localClock(at))
	loaded := func(gen uint64, warnings []string) desktop.ProcessesLoadedEvent {
		return desktop.ProcessesLoadedEvent{Gen: gen, Result: domain.Result[[]domain.Process]{
			Data:        []domain.Process{{PID: 1, Name: "launchd"}},
			Complete:    true,
			CollectedAt: at,
			Warnings:    warnings,
		}}
	}

	h.app.Model.Apply(loaded(1, nil))
	h.tester.Frame()
	line, ok := h.tester.AccessByRole(ui.RoleText, meta)
	if !ok {
		t.Fatalf("the count does not read as a text: %v", h.texts())
	}

	h.app.Model.Apply(loaded(2, []string{"partial result: process scan: 2× invalid argument"}))
	h.tester.Frame()
	opener, ok := h.tester.AccessByRole(ui.RoleButton, meta)
	if !ok {
		t.Fatalf("the count does not open the warnings: %v", h.texts())
	}
	if opener.Bounds.X != line.Bounds.X || opener.Bounds.Y != line.Bounds.Y {
		t.Errorf("the line moved when it became a button: %+v -> %+v", line.Bounds, opener.Bounds)
	}
}

func TestExplainWarningsDropsTheWordsTheHeaderSaid(t *testing.T) {
	got := explainWarnings([]string{
		"partial result: process scan: 3× invalid argument",
		"  ",
		"process name association failed for 2 port entries",
	})
	want := "process scan: 3× invalid argument\nprocess name association failed for 2 port entries"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := explainWarnings(nil); got != "" {
		t.Errorf("no warnings gave %q, want nothing", got)
	}
}

func TestShortenKeepsShortTextIntactAndMarksACut(t *testing.T) {
	if got := shorten("permission denied", 20); got != "permission denied" {
		t.Errorf("short text %q was changed", got)
	}
	long := "read process 1 executable: unknown error: proc_pidpath returned 0"
	got := shorten(long, 20)
	if !strings.HasSuffix(got, "…") {
		t.Errorf("%q does not mark that it was cut", got)
	}
	if len([]rune(got)) > 21 {
		t.Errorf("%q is longer than asked", got)
	}
}

func TestAFailedPageShowsAShortReason(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.FailedEvent{
		What: desktop.KindProcesses,
		Gen:  1,
		Err:  domain.ErrPermissionDenied,
	})
	h.tester.Frame()
	if !h.hasText("Failed") || !h.hasText(domain.ErrPermissionDenied.Error()) {
		t.Errorf("a failed page does not name its reason: %v", h.texts())
	}

	// A long reason is cut rather than allowed to run across the header.
	h.app.Model.Apply(desktop.FailedEvent{
		What: desktop.KindProcesses,
		Gen:  2,
		Err:  errLongReason{},
	})
	h.tester.Frame()
	// The reason is cut to a phrase, so no line runs across the header.
	for _, text := range h.texts() {
		if len([]rune(text)) > maxStatusReason+3 && strings.HasPrefix(text, "read process") {
			t.Errorf("the failure line is %d runes long: %q", len([]rune(text)), text)
		}
	}
}

type errLongReason struct{}

func (errLongReason) Error() string {
	return "read process 1 executable: unknown error: proc_pidpath returned 0 and then the " +
		"system said more things that nobody can act on, at length, twice over"
}

// A refused scan with no rows must not present itself as a machine with
// nothing on it: that is the one answer that makes a person stop looking.
func TestARefusedScanSaysSoInsteadOfNothingToShow(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{
			Data:     nil,
			Complete: false,
			Warnings: []string{"partial result: process scan: 239× invalid argument"},
		},
	})
	h.tester.Frame()

	if h.hasText("Nothing to show") {
		t.Errorf("a refused scan is presented as nothing to show: %v", h.texts())
	}
	if !h.hasText("Could not read everything") {
		t.Errorf("no explanation for a refused scan: %v", h.texts())
	}
}

// A file answer that read only part of the machine still answered: the
// handles it was refused are expected, not a question that could not run.
func TestAFileAnswerThatReadOnlyPartSaysSo(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabFiles)
	h.app.Model.Apply(desktop.FilesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.FileOwner]{
			Data:     nil,
			Complete: false,
			Warnings: []string{"partial result: file scan: 198× operation not permitted"},
		},
	})
	h.tester.Frame()
	if h.hasText(h.app.strings.Empty.NothingToShow) {
		t.Errorf("a partial file scan is presented as a complete empty answer: %v", h.texts())
	}
	if !h.hasText(h.app.strings.Empty.PartialNothing) {
		t.Errorf("a partial file scan does not say what it read: %v", h.texts())
	}
	if !h.hasText(h.app.strings.Empty.PartialNothingHint) {
		t.Errorf("a partial file scan does not say what may be missing: %v", h.texts())
	}
}

func TestACompleteEmptyCollectionStillSaysNothingToShow(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen:    1,
		Result: domain.Result[[]domain.Process]{Data: nil, Complete: true},
	})
	h.tester.Frame()
	if !h.hasText("Nothing to show") {
		t.Errorf("a complete empty scan does not say so: %v", h.texts())
	}
}

func TestTheStatusClockIsLocalNotUTC(t *testing.T) {
	// The service layer reports UTC, which scripts want. A window that
	// printed the UTC hour would show a time eight hours off in China and
	// make every row look stale.
	utc := time.Date(2026, time.November, 28, 8, 34, 19, 0, time.UTC)
	if got, want := localClock(utc), utc.Local().Format("15:04:05"); got != want {
		t.Errorf("clock %q, want the local reading %q", got, want)
	}
	if _, offset := time.Now().Zone(); offset != 0 {
		// Only meaningful away from UTC; say so rather than pass silently.
		if localClock(utc) == "08:34:19" {
			t.Errorf("a UTC time is printed as if it were local (%s)", localClock(utc))
		}
	}
	if got := localClock(time.Time{}); got != "—" {
		t.Errorf("an unset time reads %q, want a dash", got)
	}
}
