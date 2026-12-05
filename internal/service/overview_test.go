package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestOverviewRanksDiskAppsByTheirCumulativeTotals(t *testing.T) {
	// A rate needs an earlier sample, and a window opened once with
	// auto-refresh off has none. The disk card ranks the cumulative bytes
	// the platform reports, which are correct on the first scan, and it
	// ranks them per application.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "reader", DiskReadBytes: 4 << 20},
		{PID: 20, Name: "writer", DiskWriteBytes: 3 << 20},
		{PID: 30, Name: "quiet"},
	}}
	overview := NewOverviewService(NewProcessService(source), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	top := result.Data.TopDiskApps
	if len(top) != 2 {
		t.Fatalf("%d ranked applications, want the two that read or wrote: %+v", len(top), top)
	}
	if top[0].Name != "reader" || top[0].ReadBytes != 4<<20 || top[0].Processes != 1 {
		t.Errorf("first = %+v, want the reader", top[0])
	}
	if top[1].Name != "writer" || top[1].WriteBytes != 3<<20 {
		t.Errorf("second = %+v, want the writer", top[1])
	}
}

func TestOverviewRollsAnAppsHelpersIntoItsTotals(t *testing.T) {
	// A browser's helpers run from their own executables inside nested
	// bundles. They are one application to a person, so their disk totals
	// are summed under the outer bundle's name.
	const chrome = "/Applications/Google Chrome.app/Contents"
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "Google Chrome", Executable: chrome + "/MacOS/Google Chrome", DiskReadBytes: 1 << 20},
		{PID: 11, Name: "Google Chrome Helper (Renderer)",
			Executable:    chrome + "/Frameworks/Google Chrome Framework.framework/Versions/1/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)",
			DiskReadBytes: 2 << 20},
		{PID: 12, Name: "Google Chrome Helper (GPU)",
			Executable:     chrome + "/Frameworks/Google Chrome Framework.framework/Versions/1/Helpers/Google Chrome Helper (GPU).app/Contents/MacOS/Google Chrome Helper (GPU)",
			DiskWriteBytes: 4 << 20},
		{PID: 20, Name: "Safari", Executable: "/Applications/Safari.app/Contents/MacOS/Safari", DiskReadBytes: 8 << 20},
	}}
	overview := NewOverviewService(NewProcessService(source), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	top := result.Data.TopDiskApps
	if len(top) != 2 {
		t.Fatalf("%d applications, want Chrome and Safari: %+v", len(top), top)
	}
	if top[0].Name != "Safari" || top[0].Processes != 1 {
		t.Errorf("first = %+v, want Safari", top[0])
	}
	got := top[1]
	if got.Name != "Google Chrome" {
		t.Errorf("second application is %q, want the outer bundle's name", got.Name)
	}
	if got.Processes != 3 {
		t.Errorf("Chrome counts %d processes, want all three", got.Processes)
	}
	if got.ReadBytes != 3<<20 || got.WriteBytes != 4<<20 {
		t.Errorf("Chrome totals = %d read, %d written; want 3 MiB and 4 MiB", got.ReadBytes, got.WriteBytes)
	}
}

func TestOverviewGroupsBundlessProcessesByExecutable(t *testing.T) {
	// Outside a bundle there is no app identity but the executable: two
	// copies of one program are one application, two programs are two.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "node", Executable: "/usr/local/bin/node", DiskReadBytes: 1 << 20},
		{PID: 11, Name: "node", Executable: "/opt/homebrew/bin/node", DiskWriteBytes: 2 << 20},
		{PID: 20, Name: "postgres", Executable: "/usr/local/bin/postgres", DiskReadBytes: 100 << 10},
	}}
	overview := NewOverviewService(NewProcessService(source), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	top := result.Data.TopDiskApps
	if len(top) != 2 {
		t.Fatalf("%d applications, want node and postgres: %+v", len(top), top)
	}
	if top[0].Name != "node" || top[0].Processes != 2 || top[0].ReadBytes != 1<<20 || top[0].WriteBytes != 2<<20 {
		t.Errorf("first = %+v, want both node processes summed", top[0])
	}
	if top[1].Name != "postgres" {
		t.Errorf("second = %+v, want postgres", top[1])
	}
}

func TestOverviewRanksCPUAndMemoryApplicationsNotProcesses(t *testing.T) {
	// All four cards answer "which application": a browser is one line, not
	// one line per renderer, and the line says how many processes the total
	// covers.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "Google Chrome", CPUPercent: 40, MemoryRSS: 300 << 20},
		{PID: 11, Name: "Google Chrome Helper (Renderer)", CPUPercent: 30, MemoryRSS: 700 << 20,
			Executable: "/Applications/Google Chrome.app/Contents/Frameworks/X.framework/Versions/1/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)"},
		{PID: 20, Name: "node", CPUPercent: 90, MemoryRSS: 100 << 20, Executable: "/usr/local/bin/node"},
		{PID: 30, Name: "postgres", CPUPercent: 5, MemoryRSS: 900 << 20, Executable: "/usr/local/bin/postgres"},
	}}
	overview := NewOverviewService(NewProcessService(source), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	cpu := result.Data.TopCPUApps
	if len(cpu) != 3 {
		t.Fatalf("%d CPU applications, want three: %+v", len(cpu), cpu)
	}
	if cpu[0].Name != "node" || cpu[0].CPUPercent != 90 || cpu[0].Processes != 1 {
		t.Errorf("busiest CPU = %+v, want node at 90", cpu[0])
	}
	if cpu[1].Name != "Google Chrome" || cpu[1].CPUPercent != 70 || cpu[1].Processes != 2 {
		t.Errorf("second CPU = %+v, want both Chrome processes summed", cpu[1])
	}

	memory := result.Data.TopMemoryApps
	if len(memory) != 3 {
		t.Fatalf("%d memory applications, want three: %+v", len(memory), memory)
	}
	if memory[0].Name != "Google Chrome" || memory[0].MemoryRSS != 1000<<20 || memory[0].Processes != 2 {
		t.Errorf("largest memory = %+v, want Chrome's two processes summed", memory[0])
	}
	if memory[1].Name != "postgres" {
		t.Errorf("second memory = %+v, want postgres", memory[1])
	}
}

func TestOverviewLeavesOutProcessesWhoseCountersWereWithheld(t *testing.T) {
	// A process whose CPU and memory the platform would not report carries
	// positional zeros, not measurements. Summing them would understate an
	// application's total and count a process it never measured.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "measured", CPUPercent: 12, MemoryRSS: 64 << 20},
		{PID: 11, Name: "measured", MetricsUnknown: true},
	}}
	overview := NewOverviewService(NewProcessService(source), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	cpu := result.Data.TopCPUApps
	if len(cpu) != 1 {
		t.Fatalf("%d CPU applications, want one: %+v", len(cpu), cpu)
	}
	if cpu[0].CPUPercent != 12 || cpu[0].Processes != 1 {
		t.Errorf("CPU total = %+v, want the measured process alone", cpu[0])
	}
}

// networkUsageProvider is a network provider that also reports how many
// bytes each process has moved.
type networkUsageProvider struct {
	fakeNetworkProvider
	usage []domain.ProcessNetworkUsage
	err   error
}

func (p networkUsageProvider) ProcessNetworkUsage(context.Context) ([]domain.ProcessNetworkUsage, error) {
	return p.usage, p.err
}

func TestOverviewRanksNetworkAppsByTheBytesTheirProcessesMoved(t *testing.T) {
	// The per-process counters are joined to the process list and summed
	// the same way disk is: a browser's helpers count under the browser,
	// and a PID the list does not know is dropped rather than guessed at.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "Google Chrome", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		{PID: 11, Name: "Google Chrome Helper (Renderer)", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper (Renderer)"},
		{PID: 20, Name: "node", Executable: "/usr/local/bin/node"},
		{PID: 30, Name: "quiet", Executable: "/usr/bin/true"},
	}}
	system := networkUsageProvider{usage: []domain.ProcessNetworkUsage{
		{PID: 10, RecvBytes: 1 << 20, SendBytes: 2 << 20},
		{PID: 11, RecvBytes: 3 << 20, SendBytes: 4 << 20},
		{PID: 20, RecvBytes: 10 << 20, SendBytes: 1 << 20},
		{PID: 99, RecvBytes: 100 << 20, SendBytes: 100 << 20},
	}}
	overview := NewOverviewService(NewProcessService(source), system)

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}

	top := result.Data.TopNetworkApps
	if len(top) != 2 {
		t.Fatalf("%d ranked applications, want node and Chrome: %+v", len(top), top)
	}
	if !result.Data.NetworkPerApp || result.Data.NetworkPerAppFailed {
		t.Errorf("network per app = %v (failed %v), want a successful per-application read",
			result.Data.NetworkPerApp, result.Data.NetworkPerAppFailed)
	}
	if top[0].Name != "node" || top[0].RecvBytes != 10<<20 || top[0].SendBytes != 1<<20 {
		t.Errorf("first = %+v, want node", top[0])
	}
	if top[1].Name != "Google Chrome" || top[1].Processes != 2 ||
		top[1].RecvBytes != 4<<20 || top[1].SendBytes != 6<<20 {
		t.Errorf("second = %+v, want Chrome's two processes summed", top[1])
	}
}

func TestOverviewWarnsWhenPerProcessNetworkCountersFail(t *testing.T) {
	// The nettop read is one section like the others: its failure is a
	// warning on an incomplete report, not a failed overview.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "node", Executable: "/usr/local/bin/node", DiskReadBytes: 1 << 20},
	}}
	system := networkUsageProvider{err: errors.New("nettop missing")}
	overview := NewOverviewService(NewProcessService(source), system)

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if result.Complete {
		t.Error("the report claims complete after a section failed")
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "network usage") {
		t.Errorf("warnings = %v, want one naming the network usage section", result.Warnings)
	}
	if len(result.Data.TopNetworkApps) != 0 {
		t.Errorf("network apps = %+v, want none without counters", result.Data.TopNetworkApps)
	}
	// The platform supports the counters; this read is what failed. The page
	// says so instead of claiming the platform cannot measure per app.
	if result.Data.NetworkPerApp {
		t.Error("NetworkPerApp = true after a failed read")
	}
	if !result.Data.NetworkPerAppFailed {
		t.Error("NetworkPerAppFailed = false, want the failed measurement recorded")
	}
	if len(result.Data.TopDiskApps) != 1 {
		t.Errorf("disk apps = %+v, want the section that succeeded", result.Data.TopDiskApps)
	}
}

// networkStatsProvider is a network provider that also reports the
// machine's own counters.
type networkStatsProvider struct {
	fakeNetworkProvider
	stats domain.NetworkStats
	err   error
}

func (p networkStatsProvider) NetworkStats(context.Context) (domain.NetworkStats, error) {
	return p.stats, p.err
}

func TestOverviewCarriesTheMachinesNetworkThroughput(t *testing.T) {
	owner := fakeProcessProvider{}
	system := networkStatsProvider{
		fakeNetworkProvider: fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080}}},
		stats: domain.NetworkStats{
			Measured:  true,
			RateKnown: true,
			RecvRate:  1024,
			SendRate:  2048,
			RecvBytes: 1 << 30,
			SendBytes: 2 << 30,
		},
	}
	overview := NewOverviewService(NewProcessService(owner), system)

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	got := result.Data.Network
	if !got.Measured || got.RecvRate != 1024 || got.SendRate != 2048 {
		t.Errorf("network = %+v, want the measured rates", got)
	}
	if got.RecvBytes != 1<<30 || got.SendBytes != 2<<30 {
		t.Errorf("network totals = %d/%d, want the counters", got.RecvBytes, got.SendBytes)
	}
}

func TestOverviewMarksNetworkUnmeasuredWhenThePlatformHasNoCounters(t *testing.T) {
	// Not every platform implements NetworkStatsProvider. The report then
	// says "not measured" instead of showing a zero it did not read.
	overview := NewOverviewService(NewProcessService(fakeProcessProvider{}), fakeNetworkProvider{})

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if result.Data.Network.Measured {
		t.Errorf("network is measured on a platform without counters: %+v", result.Data.Network)
	}
}

func TestOverviewCountsWhatTheNetworkProviderListed(t *testing.T) {
	system := fakeNetworkProvider{
		ports: []domain.Port{
			{Protocol: "tcp", LocalPort: 80, State: "LISTEN"},
			{Protocol: "tcp", LocalPort: 443, State: "ESTABLISHED"},
			{Protocol: "udp", LocalPort: 5353},
		},
		connections: []domain.Connection{
			{Protocol: "tcp", RemotePort: 443},
			{Protocol: "udp", RemotePort: 53},
		},
	}
	overview := NewOverviewService(NewProcessService(fakeProcessProvider{}), system)

	result, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	data := result.Data
	if data.TCPPorts != 2 || data.ListeningPorts != 1 || data.UDPPorts != 1 {
		t.Errorf("ports = tcp %d, listening %d, udp %d; want 2/1/1", data.TCPPorts, data.ListeningPorts, data.UDPPorts)
	}
	if data.TCPConnections != 1 || data.UDPConnections != 1 {
		t.Errorf("connections = tcp %d, udp %d; want 1/1", data.TCPConnections, data.UDPConnections)
	}
}

// countingUsageProvider reports how many times the counters were read, and
// can fail the first reads.
type countingUsageProvider struct {
	fakeNetworkProvider
	usage []domain.ProcessNetworkUsage
	errs  []error
	calls int
}

func (p *countingUsageProvider) ProcessNetworkUsage(context.Context) ([]domain.ProcessNetworkUsage, error) {
	p.calls++
	if p.calls <= len(p.errs) && p.errs[p.calls-1] != nil {
		return nil, p.errs[p.calls-1]
	}
	return p.usage, nil
}

func TestOverviewReadsPerProcessCountersOnEveryOtherScan(t *testing.T) {
	// nettop is a subprocess and most of a scan's wall time; its counters are
	// cumulative, so a reading one scan old ranks the applications the same
	// way. Two scans read, two reuse.
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "node", Executable: "/usr/local/bin/node"},
	}}
	system := &countingUsageProvider{usage: []domain.ProcessNetworkUsage{
		{PID: 10, RecvBytes: 1 << 20, SendBytes: 2 << 20},
	}}
	overview := NewOverviewService(NewProcessService(source), system)

	for scan := 1; scan <= 4; scan++ {
		result, err := overview.Overview(context.Background())
		if err != nil {
			t.Fatalf("scan %d: %v", scan, err)
		}
		if len(result.Data.TopNetworkApps) != 1 || result.Data.TopNetworkApps[0].Name != "node" {
			t.Fatalf("scan %d: network apps = %+v, want node ranked on every scan", scan, result.Data.TopNetworkApps)
		}
	}
	if system.calls != 2 {
		t.Fatalf("counter reads = %d, want 2 of 4 scans", system.calls)
	}
}

func TestOverviewRetriesAFailedCounterReadOnTheNextScan(t *testing.T) {
	source := &fakeProcessProvider{items: []domain.Process{
		{PID: 10, Name: "node", Executable: "/usr/local/bin/node"},
	}}
	system := &countingUsageProvider{
		usage: []domain.ProcessNetworkUsage{{PID: 10, RecvBytes: 1 << 20}},
		errs:  []error{errors.New("nettop missing")},
	}
	overview := NewOverviewService(NewProcessService(source), system)

	first, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("first scan: %v", err)
	}
	if first.Complete || len(first.Data.TopNetworkApps) != 0 {
		t.Fatalf("first scan = complete %v, apps %+v, want the failure reported",
			first.Complete, first.Data.TopNetworkApps)
	}

	second, err := overview.Overview(context.Background())
	if err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if !second.Complete || len(second.Data.TopNetworkApps) != 1 {
		t.Fatalf("second scan = complete %v, apps %+v, want the counter read retried",
			second.Complete, second.Data.TopNetworkApps)
	}
	if system.calls != 2 {
		t.Fatalf("counter reads = %d, want the failure retried on the next scan", system.calls)
	}
}
