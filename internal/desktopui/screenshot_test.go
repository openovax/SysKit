package desktopui

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
)

// The results the pages are rendered with.

func processesResult() domain.Result[[]domain.Process] {
	return domain.Result[[]domain.Process]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: []domain.Process{
		{PID: 10, PPID: 1, Name: "launchd", Username: "root", MemoryRSS: 24 << 20, CPUPercent: 0.1, Status: "sleeping", Threads: 3, Executable: "/sbin/launchd", Cmdline: "/sbin/launchd"},
		{PID: 20, PPID: 1, Name: "postgres", Username: "postgres", MemoryRSS: 148 << 20, CPUPercent: 1.2, Status: "running", Threads: 12, Executable: "/opt/homebrew/bin/postgres", Cmdline: "postgres -D /opt/homebrew/var/postgres"},
		{PID: 30, PPID: 1, Name: "node", Username: "dev", MemoryRSS: 312 << 20, CPUPercent: 4.8, Status: "running", Threads: 24, Executable: "/opt/homebrew/bin/node", Cmdline: "node /Users/dev/src/api/server.js --port 3000"},
		{PID: 40, PPID: 30, Name: "Google Chrome", Username: "dev", MemoryRSS: 512 << 20, CPUPercent: 8.3, Status: "running", Threads: 48, Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 50, PPID: 1, Name: "mds_stores", Username: "root", MemoryRSS: 96 << 20, CPUPercent: 0.7, Status: "sleeping", Threads: 9, Executable: "/System/Library/Frameworks/CoreServices.framework/mds_stores"},
	}}
}

func portsResult() domain.Result[[]domain.Port] {
	return domain.Result[[]domain.Port]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 3000, State: "LISTEN", PID: 30, Process: "node"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 5432, State: "LISTEN", PID: 20, Process: "postgres"},
		{Protocol: "tcp", LocalAddr: "*", LocalPort: 443, State: "LISTEN", PID: 40, Process: "Google Chrome"},
		{Protocol: "udp", LocalAddr: "*", LocalPort: 5353, State: "", PID: 40, Process: "Google Chrome"},
	}}
}

func connectionsResult() domain.Result[[]domain.Connection] {
	return domain.Result[[]domain.Connection]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: []domain.Connection{
		{Protocol: "tcp", LocalAddr: "10.0.0.9", LocalPort: 54321, RemoteAddr: "142.250.72.14", RemotePort: 443, State: "ESTABLISHED", PID: 40},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 54322, RemoteAddr: "127.0.0.1", RemotePort: 5432, State: "ESTABLISHED", PID: 30},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 3000, RemoteAddr: "0.0.0.0", RemotePort: 0, State: "LISTEN", PID: 30},
	}}
}

func filesResult() domain.Result[[]domain.FileOwner] {
	return domain.Result[[]domain.FileOwner]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: []domain.FileOwner{
		{PID: 20, Process: "postgres", Path: "/var/log/system.log", FD: "8", Access: "read", LockState: domain.FileLockStateUnknown},
		{PID: 50, Process: "mds_stores", Path: "/var/log/system.log", FD: "17", Access: "read", LockState: domain.FileLockStateUnknown},
	}}
}

func handlesResult() domain.Result[[]domain.Handle] {
	return domain.Result[[]domain.Handle]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: []domain.Handle{
		{PID: 10, Process: "launchd", Type: "file", HandleID: "0", Name: "/dev/null"},
		{PID: 10, Process: "launchd", Type: "socket", HandleID: "3", Name: "unix:/var/run/syslog"},
		{PID: 10, Process: "launchd", Type: "file", HandleID: "7", Name: "/var/log/system.log"},
	}}
}

func overviewResult() domain.Result[domain.Overview] {
	return domain.Result[domain.Overview]{Complete: true, CollectedAt: time.Unix(1_700_000_000, 0), Data: domain.Overview{
		Platform: "darwin", Arch: "arm64",
		Processes: 711, TCPPorts: 26, ListeningPorts: 26, UDPPorts: 20,
		TCPConnections: 117, UDPConnections: 20,
		TopCPUApps: []domain.AppUsage{
			{Name: "Google Chrome", Processes: 12, CPUPercent: 42.8, MemoryRSS: 2600 << 20, PIDs: []int32{40}},
			{Name: "node", Processes: 3, CPUPercent: 18.4, MemoryRSS: 900 << 20, PIDs: []int32{30}},
			{Name: "mds_stores", Processes: 1, CPUPercent: 6.2, MemoryRSS: 90 << 20, PIDs: []int32{50}},
		},
		TopMemoryApps: []domain.AppUsage{
			{Name: "Google Chrome", Processes: 12, CPUPercent: 42.8, MemoryRSS: 2600 << 20, PIDs: []int32{40}},
			{Name: "postgres", Processes: 6, CPUPercent: 2.1, MemoryRSS: 1200 << 20, PIDs: []int32{20}},
			{Name: "node", Processes: 3, CPUPercent: 18.4, MemoryRSS: 900 << 20, PIDs: []int32{30}},
		},
		TopDiskApps: []domain.AppIO{
			{Name: "mds_stores", Processes: 1, ReadBytes: 4300 << 20, WriteBytes: 1150 << 20, PIDs: []int32{50}},
			{Name: "postgres", Processes: 2, ReadBytes: 950 << 20, WriteBytes: 2200 << 20, PIDs: []int32{20}},
			{Name: "node", Processes: 1, ReadBytes: 120 << 20, WriteBytes: 40 << 20, PIDs: []int32{30}},
		},
		TopNetworkApps: []domain.AppTraffic{
			{Name: "Google Chrome", Processes: 9, RecvBytes: 120 << 20, SendBytes: 8 << 20, PIDs: []int32{40}},
			{Name: "mds_stores", Processes: 1, RecvBytes: 4 << 20, SendBytes: 2 << 20, PIDs: []int32{50}},
		},
		Network: domain.NetworkStats{
			Measured:  true,
			RateKnown: true,
			RecvRate:  1.4 * (1 << 20),
			SendRate:  240 * (1 << 10),
			RecvBytes: 7 << 30,
			SendBytes: 2 << 30,
		},
	}}
}

// TestRenderScreenshots writes a PNG of each page, so that a layout can be
// looked at without a display. It runs only when SYSKIT_SCREENSHOTS names
// a directory: it draws the whole window, and the images are large.
func TestRenderScreenshots(t *testing.T) {
	dir := os.Getenv("SYSKIT_SCREENSHOTS")
	if dir == "" {
		t.Skip("set SYSKIT_SCREENSHOTS to a directory to write page images")
	}
	// SYSKIT_SCREENSHOTS_LANG=zh-Hans renders the same pages translated,
	// which is how the Chinese layout is checked without a second test.
	language := i18n.English
	if tag := os.Getenv("SYSKIT_SCREENSHOTS_LANG"); tag != "" {
		language = i18n.FromTag(tag)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// SYSKIT_SCREENSHOTS_WIDTH draws the window at another width, which is
	// how the narrow layout is looked at beside the roomy one.
	width := 1280
	if value := os.Getenv("SYSKIT_SCREENSHOTS_WIDTH"); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			width = parsed
		}
	}

	for _, tab := range []desktop.Tab{
		desktop.TabOverview, desktop.TabProcesses, desktop.TabPorts,
		desktop.TabNetwork, desktop.TabFiles,
		desktop.TabSettings,
	} {
		t.Run(tab.ID(), func(t *testing.T) {
			h := newHarness(t, func(h *harness) {
				h.app.Model.SetTab(tab)
				h.app.setLanguage(language)
			})
			if width != 1280 {
				h.tester = ui.NewTester(h.app.View, width, 900)
			}
			// Fill every page a screenshot can show, so that the image has
			// rows in it rather than an empty state.
			h.app.Model.Apply(desktop.ProcessesLoadedEvent{Gen: 1, Result: processesResult()})
			h.app.Model.Apply(desktop.PortsLoadedEvent{Gen: 1, Result: portsResult()})
			h.app.Model.Apply(desktop.ConnectionsLoadedEvent{Gen: 1, Result: connectionsResult()})
			h.app.Model.Apply(desktop.FilesLoadedEvent{Gen: 1, Result: filesResult()})
			h.app.Model.Apply(desktop.HandlesLoadedEvent{Gen: 1, Result: handlesResult()})
			h.app.Model.Apply(desktop.OverviewLoadedEvent{Gen: 1, Result: overviewResult()})
			h.app.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: "/var/log/system.log"})
			h.app.Model.SetHandlePID("10")
			h.app.Model.SelectProcess("20")
			h.tester.Frame()

			image := h.tester.Image()
			name := tab.ID()
			if width != 1280 {
				name += "-" + strconv.Itoa(width)
			}
			if language != i18n.English {
				name += "-" + string(language)
			}
			path := filepath.Join(dir, name+".png")
			file, err := os.Create(path)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			defer file.Close()
			if err := png.Encode(file, image); err != nil {
				t.Fatalf("encode: %v", err)
			}
			info, err := file.Stat()
			if err != nil {
				t.Fatalf("stat: %v", err)
			}
			t.Logf("wrote %s (%d bytes, %v)", path, info.Size(), image.Bounds())
		})
	}
}
