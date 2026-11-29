package desktopui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// The overview's disk and network cards rank applications, and the copy
// button for an application's name sits next to the name it copies.

func TestTheDiskCardRanksApplicationsNotProcesses(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopDiskApps: []domain.AppIO{
				{Name: "Google Chrome", Processes: 12, ReadBytes: 2 << 30, WriteBytes: 300 << 20},
				{Name: "mds_stores", Processes: 1, ReadBytes: 40 << 20, WriteBytes: 2 << 20},
			},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Most disk I/O", "Google Chrome", "mds_stores", "2.0 GiB", "300.0 MiB", "· 12"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the disk card does not show %q: %v", want, h.texts())
		}
	}
	// One process needs no count beside it: the name already says it all.
	// ("· 12" must not be mistaken for a "· 1".)
	if regexp.MustCompile(`· 1([^0-9]|$)`).MatchString(texts) {
		t.Errorf("a single-process application shows a count: %v", h.texts())
	}
}

func TestTheNetworkCardRanksApplications(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopNetworkApps: []domain.AppTraffic{
				{Name: "Google Chrome", Processes: 3, RecvBytes: 120 << 20, SendBytes: 8 << 20},
			},
			Network: domain.NetworkStats{Measured: true, RecvBytes: 7 << 30, SendBytes: 2 << 30},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Most network traffic", "Google Chrome", "120.0 MiB", "8.0 MiB"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the network card does not show %q: %v", want, h.texts())
		}
	}
	if h.hasText("Network throughput") {
		t.Errorf("the host-wide card is still drawn beside the ranking: %v", h.texts())
	}
}

func TestTheRankingCardsCarryNoCaption(t *testing.T) {
	// The report: a line of explanation under every ranking card repeated
	// what the titles already said, and squeezed the lists.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopCPUApps:     []domain.AppUsage{{Name: "node", Processes: 2, CPUPercent: 40}},
			TopMemoryApps:  []domain.AppUsage{{Name: "node", Processes: 2, MemoryRSS: 1 << 30}},
			TopDiskApps:    []domain.AppIO{{Name: "node", Processes: 2, ReadBytes: 1 << 20}},
			TopNetworkApps: []domain.AppTraffic{{Name: "node", Processes: 2, RecvBytes: 1 << 20}},
			Network:        domain.NetworkStats{Measured: true, RecvBytes: 7 << 30, SendBytes: 2 << 30},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	for _, unwanted := range []string{
		"Per application, including its child processes",
		"Host-wide since boot",
		"按应用统计（含子进程）",
		"整机自启动以来",
	} {
		if strings.Contains(texts, unwanted) {
			t.Errorf("a ranking card still carries %q: %v", unwanted, h.texts())
		}
	}
}

func TestAnEmptyRankingSaysSoInsteadOfShowingNothing(t *testing.T) {
	// A measure the machine has nothing to report for is said in words: an
	// empty card above an empty card reads as a page that failed to load.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			Processes: 12,
			// Measured, so the network card keeps the machine-wide figures
			// rather than claiming the platform has no counters at all.
			Network: domain.NetworkStats{Measured: true},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if got := strings.Count(texts, "Nothing to rank here."); got != 3 {
		t.Errorf("%d empty rankings explain themselves, want the three that rank: %v", got, h.texts())
	}
	// A measured network with no per-application rows still shows the
	// machine's own traffic: there is a figure to read, just not a ranking.
	if !strings.Contains(texts, "Host-wide: this platform reports no per-application traffic.") {
		t.Errorf("the measured network card does not fall back to host-wide: %v", h.texts())
	}
}

func TestAnUnmeasuredNetworkSaysSoRatherThanRankingNothing(t *testing.T) {
	// With no per-application counters there is nothing to rank, and the
	// card says which it is: an empty list would blame the machine for
	// something this platform cannot measure.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			Processes: 12,
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if got := strings.Count(texts, "Nothing to rank here."); got != 3 {
		t.Errorf("%d empty rankings explain themselves, want three: %v", got, h.texts())
	}
	if !strings.Contains(texts, "Not measured: this platform reports no network counters.") {
		t.Errorf("the unmeasured network card does not say so: %v", h.texts())
	}
}

func TestTheCPUAndMemoryCardsRankApplications(t *testing.T) {
	// The report: CPU and memory listed processes, so a browser showed up
	// once per renderer while disk and network showed it once. All four
	// cards now answer "which application", with the count of processes
	// summed into it.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopCPUApps: []domain.AppUsage{
				{Name: "Google Chrome", Processes: 12, CPUPercent: 42.8},
			},
			TopMemoryApps: []domain.AppUsage{
				{Name: "Google Chrome", Processes: 12, CPUPercent: 42.8, MemoryRSS: 2600 << 20},
			},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	for _, want := range []string{"Busiest processors", "Largest resident sets", "42.8%", "2.5 GiB"} {
		if !strings.Contains(texts, want) {
			t.Errorf("the overview does not show %q: %v", want, h.texts())
		}
	}
	if strings.Count(texts, "Google Chrome") != 2 {
		t.Errorf("Google Chrome is not one row on each card: %v", h.texts())
	}
	// The count of processes summed into the total sits beside the name.
	if strings.Count(texts, "· 12") != 2 {
		t.Errorf("the process count is not shown on both cards: %v", h.texts())
	}
}

func TestTheApplicationCopyButtonHugsItsName(t *testing.T) {
	// The report: the copy button sat at the row's far edge, away from the
	// name it copies. It now follows the name directly.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopDiskApps: []domain.AppIO{{Name: "Solo", Processes: 1, ReadBytes: 1 << 20}},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	name, ok := h.tester.Find("Solo")
	if !ok {
		t.Fatalf("no application name: %v", h.texts())
	}
	copy, ok := h.tester.Find("Copy Name")
	if !ok {
		t.Fatalf("no copy button for the name: %v", h.texts())
	}
	if copy.X < name.X+name.W {
		t.Errorf("copy button at %.1f overlaps the name ending at %.1f", copy.X, name.X+name.W)
	}
	if gap := copy.X - (name.X + name.W); gap > 16 {
		t.Errorf("copy button is %.1f points from the name, want it adjacent", gap)
	}
	if delta := copy.Y - name.Y; delta < -8 || delta > 8 {
		t.Errorf("copy button and name are not on one line: %.1f vs %.1f", copy.Y, name.Y)
	}
}

func TestTheApplicationCopyButtonCopiesTheName(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			TopDiskApps: []domain.AppIO{{Name: "Google Chrome", Processes: 4, ReadBytes: 1 << 20}},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	if err := h.tester.Click("Copy Name"); err != nil {
		t.Fatalf("no clickable copy button: %v (%v)", err, h.texts())
	}
	h.tester.Frame()

	h.mu.Lock()
	copied := append([]string(nil), h.copied...)
	h.mu.Unlock()
	if len(copied) != 1 || copied[0] != "Google Chrome" {
		t.Errorf("copied %v, want the application name", copied)
	}
}
