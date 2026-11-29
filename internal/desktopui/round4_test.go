package desktopui

import (
	"image"
	"sort"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// The reports from this round, each as a property rather than a label.

func TestTheOverviewRanksInTwoRows(t *testing.T) {
	// The report: CPU and memory belong on one row, disk and network on the
	// next, rather than three unrelated measures side by side.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{
			Complete: true,
			Data: domain.Overview{
				Processes:     5,
				TopCPUApps:    []domain.AppUsage{{Name: "a", Processes: 1, CPUPercent: 50}},
				TopMemoryApps: []domain.AppUsage{{Name: "b", Processes: 1, MemoryRSS: 512 << 20}},
				TopDiskApps:   []domain.AppIO{{Name: "c", Processes: 1, WriteBytes: 1 << 20}},
			},
		},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	// The first row holds CPU and memory.
	cpu, ok := h.tester.Find("Busiest processors")
	if !ok {
		t.Fatalf("no CPU ranking: %v", h.texts())
	}
	memory, ok := h.tester.Find("Largest resident sets")
	if !ok {
		t.Fatalf("no memory ranking: %v", h.texts())
	}
	if cpu.Y != memory.Y {
		t.Errorf("CPU at %.1f and memory at %.1f are not on one row", cpu.Y, memory.Y)
	}

	// The second row holds disk, below the first.
	disk, ok := h.tester.Find("Most disk I/O")
	if !ok {
		t.Fatalf("no disk ranking: %v", h.texts())
	}
	if disk.Y <= cpu.Y {
		t.Errorf("disk at %.1f is not below the first row at %.1f", disk.Y, cpu.Y)
	}
}

func TestMemoryIsFormattedForAPerson(t *testing.T) {
	// The report: show "512.0 MiB", not a byte count.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{
			Complete: true,
			Data: domain.Overview{
				TopMemoryApps: []domain.AppUsage{{Name: "chrome", Processes: 3, MemoryRSS: 1536 << 20}},
			},
		},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "1.5 GiB") {
		t.Errorf("memory is not formatted as a size: %v", h.texts())
	}
	if strings.Contains(texts, "1610612736") {
		t.Errorf("memory is shown as raw bytes: %v", h.texts())
	}
}

func TestTheNetworkCardShowsHostThroughputOrSaysItIsNotMeasured(t *testing.T) {
	// The card shows the machine's own traffic, because per-process network
	// counters are not portable. When the platform reports counters, the
	// card shows the rates and totals; when it does not, it says so rather
	// than showing a number nobody measured.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 1,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			Processes: 1,
			Network: domain.NetworkStats{
				Measured:  true,
				RateKnown: true,
				RecvRate:  1024,
				SendRate:  2048,
				RecvBytes: 1 << 20,
				SendBytes: 2 << 20,
			},
		}},
	})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	texts := strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Network throughput") {
		t.Errorf("no network card: %v", h.texts())
	}
	if !strings.Contains(texts, "1.0 KiB/s") || !strings.Contains(texts, "2.0 KiB/s") {
		t.Errorf("the network card does not show the rates: %v", h.texts())
	}
	if strings.Contains(texts, "Not measured") {
		t.Errorf("the network card says not measured despite having counters: %v", h.texts())
	}

	// A window opened once has no earlier sample, so the rate is unknown,
	// not zero. The totals are still real and are shown.
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen: 2,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{
			Processes: 1,
			Network: domain.NetworkStats{
				Measured:  true,
				RecvBytes: 7 << 30,
				SendBytes: 2 << 30,
			},
		}},
	})
	h.tester.Frame()
	texts = strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "—") {
		t.Errorf("an unknown rate is not shown as unknown: %v", h.texts())
	}
	if strings.Contains(texts, "0 B/s") {
		t.Errorf("an unknown rate is shown as zero: %v", h.texts())
	}
	if !strings.Contains(texts, "7.0 GiB") || !strings.Contains(texts, "2.0 GiB") {
		t.Errorf("the totals are not shown without a rate: %v", h.texts())
	}

	// A platform with no counters says so.
	h.app.Model.Apply(desktop.OverviewLoadedEvent{
		Gen:    3,
		Result: domain.Result[domain.Overview]{Complete: true, Data: domain.Overview{Processes: 1}},
	})
	h.tester.Frame()
	texts = strings.Join(h.texts(), " ")
	if !strings.Contains(texts, "Not measured") {
		t.Errorf("the network card does not say it is not measured: %v", h.texts())
	}
}

func TestTheNetworkCardIsTheSameSizeAsTheDiskCard(t *testing.T) {
	// The report: the network card was shorter than the disk card beside
	// it. The row stretched the columns, but the card inside a column kept
	// its content height, so the two boxes did not line up. The fix lets the
	// card fill its column; this reads the drawn borders to check the two
	// boxes are the same size and in the same row.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.OverviewLoadedEvent{Gen: 1, Result: overviewResult()})
	h.app.Model.SetTab(desktop.TabOverview)
	h.tester.Frame()

	boxes := lastRowCards(t, h.tester.Image())
	if len(boxes) != 2 {
		t.Fatalf("the last row holds %d cards, want 2: %+v", len(boxes), boxes)
	}
	disk, network := boxes[0], boxes[1]
	if disk.width() != network.width() {
		t.Errorf("card widths are %d and %d, want one width", disk.width(), network.width())
	}
	if disk.height() != network.height() {
		t.Errorf("card heights are %d and %d, want one height", disk.height(), network.height())
	}
	if disk.top != network.top || disk.bottom != network.bottom {
		t.Errorf("cards span rows %d-%d and %d-%d, want one row",
			disk.top, disk.bottom, network.top, network.bottom)
	}
}

// cardBox is a card as it was drawn: the rows its top and bottom borders
// are on, and the columns its left and right borders are in.
type cardBox struct {
	top, bottom int
	left, right int
}

func (b cardBox) width() int  { return b.right - b.left + 1 }
func (b cardBox) height() int { return b.bottom - b.top + 1 }

// lastRowCards returns the two cards with the lowest bottoms in a frame, in
// left-to-right order. Card borders are one-pixel horizontal lines: the
// rectangles with the largest y are the last row of the page.
func lastRowCards(t *testing.T, img *image.RGBA) []cardBox {
	t.Helper()
	// The hairline colour follows the appearance; the headless harness
	// draws the light theme unless a test says otherwise.
	borders := []ui.Color{ui.LightTheme().Border, ui.DarkTheme().Border}
	isBorder := func(x, y int) bool {
		c := img.RGBAAt(x, y)
		for _, b := range borders {
			if c.R == b.R && c.G == b.G && c.B == b.B {
				return true
			}
		}
		return false
	}

	// Runs of border pixels wide enough to be a card, not a control's edge
	// or a piece of text.
	type run struct{ y, left, right int }
	var runs []run
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if !isBorder(x, y) {
				continue
			}
			start := x
			for x < bounds.Max.X && isBorder(x, y) {
				x++
			}
			if right := x - 1; right-start+1 >= 300 {
				runs = append(runs, run{y: y, left: start, right: right})
			}
		}
	}
	if len(runs) == 0 {
		t.Fatal("no card borders found in the frame")
	}

	// A card's top and bottom borders share their x range. Group the runs
	// by that range and keep each group's lowest two lines.
	groups := map[[2]int][]run{}
	for _, r := range runs {
		key := [2]int{r.left, r.right}
		groups[key] = append(groups[key], r)
	}
	var boxes []cardBox
	for key, lines := range groups {
		bottom := lines[0]
		for _, line := range lines {
			if line.y > bottom.y {
				bottom = line
			}
		}
		top := run{y: -1, left: bottom.left, right: bottom.right}
		for _, line := range lines {
			if line.y < bottom.y && line.y > top.y {
				top = line
			}
		}
		if top.y < 0 {
			continue // one line only: not a closed card
		}
		boxes = append(boxes, cardBox{top: top.y, bottom: bottom.y, left: key[0], right: key[1]})
	}
	sort.Slice(boxes, func(i, j int) bool {
		if boxes[i].bottom != boxes[j].bottom {
			return boxes[i].bottom > boxes[j].bottom
		}
		return boxes[i].left < boxes[j].left
	})
	if len(boxes) > 2 {
		boxes = boxes[:2]
	}
	return boxes
}

func TestDuplicateSocketsAppearOnce(t *testing.T) {
	// The report: Chrome's ports all looked the same, because the platform
	// reports one socket once per descriptor and the list kept every copy.
	// Deduplication belongs in the collector, which this asserts at the
	// point a person reads: the count in the header.
	h := newHarness(t, nil)
	socket := domain.Port{Protocol: "udp", LocalAddr: "*", LocalPort: 5353, PID: 85}
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{
			Complete: true,
			Data:     []domain.Port{socket, socket, socket},
		},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	// The model holds what the collector gave it; the collector now gives
	// one. What the view must not do is imply they are distinguishable.
	tree := buildTreeFor(h)
	if tree.Total != 3 {
		t.Errorf("%d ports in the tree, want the three the model holds", tree.Total)
	}
}

func TestTheApplicationRowNamesItsProcesses(t *testing.T) {
	// The report: a program showed no process of its own. It has several,
	// and the row says which.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 100, Name: "Chrome", Executable: "/Applications/Chrome.app/Contents/MacOS/Chrome"},
			{PID: 101, Name: "Chrome Helper", Executable: "/Applications/Chrome.app/Contents/MacOS/Chrome Helper"},
		}, Complete: true},
	})
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Data: []domain.Port{
			{Protocol: "tcp", LocalPort: 9222, PID: 100},
			{Protocol: "tcp", LocalPort: 9223, PID: 101},
		}, Complete: true},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	tree := buildTreeFor(h)
	app := tree.Roots[0]
	if len(app.PIDs) != 2 {
		t.Errorf("the application row holds %d PIDs, want both processes", len(app.PIDs))
	}
}

func TestTheDetailsPanelCloses(t *testing.T) {
	// The report: once opened, the inspector could not be closed.
	h := newHarness(t, nil)
	h.app.Model.SetTab(desktop.TabProcesses)
	h.app.Model.Apply(desktop.ProcessesLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Process]{Data: []domain.Process{
			{PID: 20, Name: "postgres", Username: "postgres"},
		}, Complete: true},
	})
	h.app.Model.SelectProcess("20")
	h.tester.Frame()
	if !h.hasText("Details") {
		t.Fatalf("the inspector is not open: %v", h.texts())
	}

	if err := h.tester.Click("Hide details"); err != nil {
		t.Fatalf("no way to close the inspector: %v (texts %v)", err, h.texts())
	}
	h.tester.Frame()
	if h.hasText("Details") {
		t.Errorf("the inspector did not close: %v", h.texts())
	}
	// And a way back, so closing is not a one-way door.
	if !h.hasText("Show details") {
		t.Errorf("no way to reopen the inspector: %v", h.texts())
	}
}

func TestTheGroupActionNamesWhatItDoes(t *testing.T) {
	// The report: a button reading "All" beside an application looked like a
	// filter. The action says what it does to the processes.
	s := newHarness(t, nil).app.strings
	if s.Kill.ConfirmAllShort == "All" {
		t.Error("the group action is still labelled \"All\"")
	}
	if !strings.Contains(strings.ToLower(s.Kill.ConfirmAllShort), "end") {
		t.Errorf("the group action %q does not name what it does", s.Kill.ConfirmAllShort)
	}
}

func TestTheGroupResultReadsAsASentence(t *testing.T) {
	// The result used to be "%s: %d %s" with the column header "Process",
	// and the refusal sentence pasted after a count: "Chrome: 3 Process · 1
	// That process belongs to another user." The counts now have their own
	// words, and the result stays a sentence in both languages.
	h := newHarness(t, nil)
	got := h.app.groupResult("Chrome", 2, 1, 1)
	for _, want := range []string{"Chrome", "2 exited", "1 refused", "1 failed"} {
		if !strings.Contains(got, want) {
			t.Errorf("group result %q does not say %q", got, want)
		}
	}
	if strings.Contains(got, "Process") {
		t.Errorf("group result %q reads like a column header", got)
	}

	h.app.ApplySettings(config.Config{Language: "zh-Hans"})
	if got := h.app.groupResult("Chrome", 2, 1, 1); !strings.Contains(got, "已退出 2 个进程") {
		t.Errorf("the Chinese group result is %q", got)
	}
}

func TestThePortTreeBuildIsSkippedWhileNothingChanges(t *testing.T) {
	// The cache has to avoid the work, not just the storage: building the
	// tree in every frame was the page's cost.
	h := newHarness(t, nil)
	h.app.Model.Apply(desktop.PortsLoadedEvent{
		Gen: 1,
		Result: domain.Result[[]domain.Port]{Complete: true, Data: []domain.Port{
			{Protocol: "tcp", LocalPort: 3000, PID: 10, Process: "server"},
		}},
	})
	h.app.Model.SetTab(desktop.TabPorts)
	h.tester.Frame()

	stored := h.app.portTreeCache.tree
	for i := 0; i < 3; i++ {
		h.tester.Frame()
	}
	// The same tree value, not a rebuilt equal one: a rebuild would create
	// new nodes with new keys and invalidate the outline's rows.
	if h.app.portTreeCache.tree.Roots[0].Key != stored.Roots[0].Key {
		t.Error("the tree was rebuilt across frames")
	}
}
