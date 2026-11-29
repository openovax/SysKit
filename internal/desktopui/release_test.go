package desktopui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
)

// The update check against a real server, so that the parsing, the size
// limit and the version comparison are tested as they run rather than as
// they are described.

func TestFetchReleaseReadsTheDocument(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept %q, want application/json", got)
		}
		w.Write([]byte(`{"version":"0.2.0","url":"https://example.com/d","notes":"faster"}`))
	}))
	defer server.Close()

	release, err := fetchRelease(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetchRelease: %v", err)
	}
	if release.Version != "0.2.0" || release.URL != "https://example.com/d" {
		t.Errorf("release %+v, want the version and url from the document", release)
	}
}

func TestFetchReleaseReadsGitHubsLatestRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v0.2.0","html_url":"https://github.com/openovax/syskit/releases/tag/v0.2.0","body":"faster","draft":false}`))
	}))
	defer server.Close()

	release, err := fetchRelease(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetchRelease: %v", err)
	}
	if release.Version != "0.2.0" {
		t.Errorf("version %q, want the tag without its v", release.Version)
	}
	if release.URL != "https://github.com/openovax/syskit/releases/tag/v0.2.0" {
		t.Errorf("url %q, want the release's html_url", release.URL)
	}
	if release.Notes != "faster" {
		t.Errorf("notes %q, want the release's body", release.Notes)
	}
}

func TestFetchReleaseRefusesWhatItCannotUse(t *testing.T) {
	tests := map[string]http.HandlerFunc{
		"server error": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		},
		"not json": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("<html>hello</html>"))
		},
		"no version": func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"url":"https://example.com"}`))
		},
		"oversized": func(w http.ResponseWriter, r *http.Request) {
			big := make([]byte, maxReleaseBody+1)
			for i := range big {
				big[i] = 'a'
			}
			w.Write(big)
		},
	}
	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			if _, err := fetchRelease(context.Background(), server.URL); err == nil {
				t.Errorf("%s was accepted", name)
			}
		})
	}
}

func TestNewerThanComparesNumbersNotText(t *testing.T) {
	tests := []struct {
		candidate, current string
		want               bool
	}{
		{"0.2.0", "0.1.0", true},
		// A string comparison would say 0.9.0 is newer than 0.10.0.
		{"0.10.0", "0.9.0", true},
		{"0.9.0", "0.10.0", false},
		{"1.0.0", "1.0.0", false},
		{"v1.2.0", "1.1.9", true},
		// A pre-release of the same numbers is not what a person wants
		// offered as an update.
		{"1.0.0-beta", "1.0.0", false},
		{"2", "1.9.9", true},
		{"dev", "0.1.0", false},
		{"", "0.1.0", false},
	}
	for _, tt := range tests {
		if got := newerThan(tt.candidate, tt.current); got != tt.want {
			t.Errorf("newerThan(%q, %q) = %v, want %v", tt.candidate, tt.current, got, tt.want)
		}
	}
}

func TestTheUpdateDialogNamesAnUnreachableSource(t *testing.T) {
	// A source that answers with an error is reported as such rather than
	// as "no source configured".
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	previous := updateSource
	updateSource = server.URL
	defer func() { updateSource = previous }()

	h := newHarness(t, nil)
	h.app.Version = "0.1.0"
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()
	h.app.OpenUpdates()

	// The check runs on its own goroutine; wait for the dialog's state.
	waitForUpdateCheck(t, h)
	h.tester.Frame()

	if h.app.updates.checkErr == nil {
		t.Error("an unreachable source was not reported")
	}
	if h.app.updates.available != "" {
		t.Errorf("an update was offered from a failed check: %q", h.app.updates.available)
	}
}

func TestAnAvailableReleaseIsOffered(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"9.9.9","url":"https://example.com/d"}`))
	}))
	defer server.Close()

	previous := updateSource
	updateSource = server.URL
	defer func() { updateSource = previous }()

	h := newHarness(t, nil)
	h.app.Version = "0.1.0"
	h.app.Model.SetTab(desktop.TabSettings)
	h.tester.Frame()
	h.app.OpenUpdates()

	waitForUpdateCheck(t, h)
	h.tester.Frame()

	if h.app.updates.available != "9.9.9" {
		t.Errorf("available %q, want the newer version", h.app.updates.available)
	}
}

// waitForUpdateCheck waits for the check's goroutine to answer. The loop
// sleeps, so that a single-CPU machine runs the goroutine: bare reads made
// the wait end before the answer landed.
func waitForUpdateCheck(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		h.app.viewMu.Lock()
		checking := h.app.updates.checking
		h.app.viewMu.Unlock()
		if !checking {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the update check did not finish")
}
