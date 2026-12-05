package service

import (
	"context"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// OverviewService summarizes the machine in one pass. It lists processes
// through the process service so that the CPU ranking uses the sampled
// percentage rather than the provider's lifetime average. Disk is ranked by
// the cumulative counters the platform reports: a total is correct on the
// first scan, which is the one a window opened once takes, while a rate
// would need a previous sample nobody asked for. Ports and connections are
// read from the network provider, since no other section owns them.
type OverviewService struct {
	processes *ProcessService
	network   ports.NetworkProvider
	now       func() time.Time

	// readUsage alternates: one scan reads the per-process byte counters,
	// the next answers from that reading.
	usageMu     sync.Mutex
	usage       []domain.ProcessNetworkUsage
	usageCached bool
	readUsage   bool
}

func NewOverviewService(processes *ProcessService, network ports.NetworkProvider) *OverviewService {
	return &OverviewService{
		processes: processes,
		network:   network,
		now:       time.Now,
	}
}

// Overview collects process, port and connection counts concurrently.
//
// A section that fails does not blank the others: the report keeps what it
// has, marks the result incomplete and says which section failed. Losing
// the port count must not hide the process count.
func (s *OverviewService) Overview(ctx context.Context) (domain.Result[domain.Overview], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[domain.Overview]{}, err
	}

	var (
		wg            sync.WaitGroup
		processResult domain.Result[[]domain.Process]
		processErr    error
		openPorts     []domain.Port
		connections   []domain.Connection
		portErr       error
		connErr       error

		netStats domain.NetworkStats
		netErr   error

		processUsage []domain.ProcessNetworkUsage
		usageErr     error
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		// The overview ranks processes by CPU, memory and disk; it shows no
		// command line, user or thread count, so it reads the summary.
		processResult, processErr = s.processes.ListProcessSummaries(ctx)
	}()
	go func() {
		defer wg.Done()
		openPorts, portErr = s.network.ListPorts(ctx)
	}()
	go func() {
		defer wg.Done()
		connections, connErr = s.network.ListConnections(ctx)
	}()
	if provider, ok := s.network.(ports.NetworkStatsProvider); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			netStats, netErr = provider.NetworkStats(ctx)
		}()
	}
	// Per-process counters are optional: a platform that reports none does
	// not implement the provider, and the overview then ranks no
	// application by traffic and shows the machine-wide figure alone.
	_, perApp := s.network.(ports.ProcessNetworkUsageProvider)
	if provider, ok := s.network.(ports.ProcessNetworkUsageProvider); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			processUsage, usageErr = s.processNetworkUsage(ctx, provider)
		}()
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return domain.Result[domain.Overview]{}, err
	}

	complete := true
	var warnings []string
	processes := processResult.Data
	for _, failure := range []struct {
		section string
		err     error
	}{
		{"processes", processErr},
		{"ports", portErr},
		{"connections", connErr},
		{"network stats", netErr},
		{"network usage", usageErr},
	} {
		ok, warning, err := overviewSectionStatus(failure.section, failure.err)
		if err != nil {
			return domain.Result[domain.Overview]{}, err
		}
		if !ok {
			complete = false
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	// A partial process scan is not an error the service returns: it comes
	// back as an incomplete result with the warnings that say what could not
	// be read.
	if processErr == nil && !processResult.Complete {
		complete = false
		warnings = append(warnings, processResult.Warnings...)
	}

	overview := domain.Overview{
		Platform:            runtime.GOOS,
		Arch:                runtime.GOARCH,
		Processes:           len(processes),
		TopMemoryProcesses:  rankProcesses(processes, overviewTopProcesses, measureMemory),
		TopCPUProcesses:     rankProcesses(processes, overviewTopProcesses, measureCPU),
		TopDiskApps:         topDiskApps(processes, overviewTopProcesses),
		TopNetworkApps:      topNetworkApps(processes, processUsage, overviewTopProcesses),
		Network:             netStats,
		NetworkPerApp:       perApp && usageErr == nil,
		NetworkPerAppFailed: perApp && usageErr != nil,
		CollectedAt:         s.now().UTC(),
	}
	// CPU and memory rank the applications that use them, which is what
	// the page shows and what the process lists above cannot answer without
	// reading a PID.
	overview.TopCPUApps, overview.TopMemoryApps = topUsageApps(processes, overviewTopProcesses)
	// NetworkStats.Measured is set by the provider: a platform without
	// counters reports false, which the page renders as "not measured".
	for _, port := range openPorts {
		switch port.Protocol {
		case "tcp", "tcp4", "tcp6":
			overview.TCPPorts++
			if isListeningState(port.State) {
				overview.ListeningPorts++
			}
		case "udp", "udp4", "udp6":
			overview.UDPPorts++
		}
	}
	for _, connection := range connections {
		switch connection.Protocol {
		case "tcp", "tcp4", "tcp6":
			overview.TCPConnections++
		case "udp", "udp4", "udp6":
			overview.UDPConnections++
		}
	}

	return domain.Result[domain.Overview]{
		Data:        overview,
		CollectedAt: overview.CollectedAt,
		Source:      "overview",
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}

// overviewTopProcesses is how many processes a summary keeps for display.
const overviewTopProcesses = 5

// processNetworkUsage reads the per-process byte counters on every other
// scan.
//
// On macOS the counters come from `nettop`, a subprocess with a table of
// every process to its name: measured here as 76 ms of a scan's 80 ms of
// wall time, and CPU burnt in a process of its own. The counters are
// cumulative, so a reading one scan old understates the traffic by at most
// one refresh interval and ranks the applications the same way. A failed
// read is retried on the next scan rather than served as a stale one.
func (s *OverviewService) processNetworkUsage(ctx context.Context, provider ports.ProcessNetworkUsageProvider) ([]domain.ProcessNetworkUsage, error) {
	s.usageMu.Lock()
	defer s.usageMu.Unlock()
	s.readUsage = !s.readUsage
	if !s.readUsage && s.usageCached {
		return s.usage, nil
	}
	usage, err := provider.ProcessNetworkUsage(ctx)
	if err != nil {
		s.usageCached = false
		return nil, err
	}
	s.usage, s.usageCached = usage, true
	return usage, nil
}

// overviewSectionStatus turns one section's error into the report's
// completeness and a warning: a cancelled caller is the only error that
// ends the whole call, and it is reported separately.
func overviewSectionStatus(section string, err error) (bool, string, error) {
	if err == nil {
		return true, "", nil
	}
	if isContextError(err) {
		return false, "", err
	}
	return false, section + ": " + err.Error(), nil
}

func isListeningState(state string) bool {
	switch state {
	case "LISTEN", "listen", "LISTENING", "listening":
		return true
	}
	return false
}

// A measure is one thing a dashboard ranks processes by: the value it reads,
// and how to write it.
type measure struct {
	// of reads the value a process has of this measure.
	of func(domain.Process) float64
}

var (
	measureCPU    = measure{of: func(p domain.Process) float64 { return p.CPUPercent }}
	measureMemory = measure{of: func(p domain.Process) float64 { return float64(p.MemoryRSS) }}
)

// rankProcesses returns the processes a measure puts first.
//
// A process with nothing to report is left out, because a list of the
// busiest processes that is half zeros is a list of nothing. A machine with
// no quiet processes at all still gets its list, so that the card explains
// itself rather than staying empty.
func rankProcesses(processes []domain.Process, limit int, m measure) []domain.Process {
	if limit <= 0 {
		return nil
	}
	active := make([]domain.Process, 0, len(processes))
	for _, process := range processes {
		if m.of(process) > 0 {
			active = append(active, process)
		}
	}
	if len(active) == 0 {
		active = append(active, processes...)
	}
	sort.SliceStable(active, func(i, j int) bool { return m.of(active[i]) > m.of(active[j]) })
	if len(active) > limit {
		active = active[:limit]
	}
	if len(active) == 0 {
		return nil
	}
	return active
}

// applicationName is the application a process belongs to: the outer
// bundle its executable lives in, or, outside a bundle, the executable's
// own name. Grouping by bundle is what rolls a browser's helper processes
// (which run from their own nested bundles) into the app a person
// recognizes; grouping by executable does the same for programs that run
// several copies of one binary. A process spawned by another application
// (a shell started in a terminal) stays its own entry, because it is a
// different application rather than part of the parent.
func applicationName(process domain.Process) string {
	if name := bundleName(process.Executable); name != "" {
		return name
	}
	if executable := strings.TrimSpace(process.Executable); executable != "" {
		if base := filepath.Base(executable); base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	return process.Name
}

// bundleName is the outermost ".app" bundle the executable lives in. The
// outermost one is the application's own: Chrome's helpers sit in
// "Google Chrome Helper (Renderer).app" inside "Google Chrome.app".
func bundleName(executable string) string {
	for _, element := range strings.Split(executable, "/") {
		if len(element) > len(".app") && strings.HasSuffix(element, ".app") {
			return strings.TrimSuffix(element, ".app")
		}
	}
	return ""
}

// appDisk is one application's disk totals while they are being summed.
type appDisk struct {
	processes   int
	read, write uint64
	pids        map[int32]struct{}
}

// topDiskApps sums each application's cumulative disk counters and returns
// the busiest. An application that has moved nothing is left out: a list of
// the busiest applications that is half zeros is a list of nothing.
func topDiskApps(processes []domain.Process, limit int) []domain.AppIO {
	if limit <= 0 {
		return nil
	}
	totals := make(map[string]*appDisk)
	for _, process := range processes {
		name := applicationName(process)
		if name == "" {
			continue
		}
		app := totals[name]
		if app == nil {
			app = &appDisk{pids: make(map[int32]struct{})}
			totals[name] = app
		}
		app.processes++
		app.read += process.DiskReadBytes
		app.write += process.DiskWriteBytes
		app.pids[process.PID] = struct{}{}
	}
	apps := make([]domain.AppIO, 0, len(totals))
	for name, app := range totals {
		if app.read+app.write == 0 {
			continue
		}
		apps = append(apps, domain.AppIO{
			Name:       name,
			Processes:  app.processes,
			ReadBytes:  app.read,
			WriteBytes: app.write,
			PIDs:       sortedPIDs(app.pids),
		})
	}
	sort.Slice(apps, func(i, j int) bool {
		li, lj := apps[i].ReadBytes+apps[i].WriteBytes, apps[j].ReadBytes+apps[j].WriteBytes
		if li != lj {
			return li > lj
		}
		return apps[i].Name < apps[j].Name
	})
	if len(apps) > limit {
		apps = apps[:limit]
	}
	if len(apps) == 0 {
		return nil
	}
	return apps
}

// appUse is one application's CPU and memory while they are being summed.
type appUse struct {
	processes int
	cpu       float64
	rss       uint64
	pids      map[int32]struct{}
}

// topUsageApps sums each application's CPU and memory and returns the
// busiest of each.
//
// A process whose counters the platform withheld is left out: its zeros are
// not measurements, and a total that included them would read as one it did
// not measure. A total of zero is left out of the ranking for the same
// reason a zero process is: a list of the busiest applications that is half
// zeros is a list of nothing.
func topUsageApps(processes []domain.Process, limit int) (cpu, memory []domain.AppUsage) {
	if limit <= 0 {
		return nil, nil
	}
	totals := make(map[string]*appUse)
	for _, process := range processes {
		if process.MetricsUnknown {
			continue
		}
		name := applicationName(process)
		if name == "" {
			continue
		}
		app := totals[name]
		if app == nil {
			app = &appUse{pids: make(map[int32]struct{})}
			totals[name] = app
		}
		app.processes++
		app.cpu += process.CPUPercent
		app.rss += process.MemoryRSS
		app.pids[process.PID] = struct{}{}
	}
	usage := make([]domain.AppUsage, 0, len(totals))
	for name, app := range totals {
		usage = append(usage, domain.AppUsage{
			Name:       name,
			Processes:  app.processes,
			CPUPercent: app.cpu,
			MemoryRSS:  app.rss,
			PIDs:       sortedPIDs(app.pids),
		})
	}
	cpu = rankUsage(usage, limit, func(app domain.AppUsage) float64 { return app.CPUPercent })
	memory = rankUsage(usage, limit, func(app domain.AppUsage) float64 { return float64(app.MemoryRSS) })
	return cpu, memory
}

// rankUsage returns the applications a measure puts first. Ties fall back to
// the name, so that one collection ranks the same way every time.
func rankUsage(usage []domain.AppUsage, limit int, of func(domain.AppUsage) float64) []domain.AppUsage {
	ranked := make([]domain.AppUsage, 0, len(usage))
	for _, app := range usage {
		if of(app) > 0 {
			ranked = append(ranked, app)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		li, lj := of(ranked[i]), of(ranked[j])
		if li != lj {
			return li > lj
		}
		return ranked[i].Name < ranked[j].Name
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	if len(ranked) == 0 {
		return nil
	}
	return ranked
}

// sortedPIDs lists a process set in PID order: the overview hands the list
// to a confirmation, which shows it as it is and ends the processes in
// turn, so one collection names the same order every time.
func sortedPIDs(pids map[int32]struct{}) []int32 {
	out := make([]int32, 0, len(pids))
	for pid := range pids {
		out = append(out, pid)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// appTraffic is one application's traffic totals while they are being
// summed. The PIDs are kept so that a counter reported twice cannot count
// twice.
type appTraffic struct {
	pids       map[int32]struct{}
	recv, send uint64
}

// topNetworkApps joins the per-process counters to the process list and
// sums them per application. A PID the list does not know is dropped: the
// platform's counters alone cannot name an application.
func topNetworkApps(processes []domain.Process, usage []domain.ProcessNetworkUsage, limit int) []domain.AppTraffic {
	if limit <= 0 || len(usage) == 0 {
		return nil
	}
	apps := make(map[int32]string, len(processes))
	for _, process := range processes {
		if name := applicationName(process); name != "" {
			apps[process.PID] = name
		}
	}
	totals := make(map[string]*appTraffic)
	for _, counters := range usage {
		name, known := apps[counters.PID]
		if !known {
			continue
		}
		app := totals[name]
		if app == nil {
			app = &appTraffic{pids: make(map[int32]struct{})}
			totals[name] = app
		}
		app.pids[counters.PID] = struct{}{}
		app.recv += counters.RecvBytes
		app.send += counters.SendBytes
	}
	ranked := make([]domain.AppTraffic, 0, len(totals))
	for name, app := range totals {
		if app.recv+app.send == 0 {
			continue
		}
		ranked = append(ranked, domain.AppTraffic{
			Name:      name,
			Processes: len(app.pids),
			RecvBytes: app.recv,
			SendBytes: app.send,
			PIDs:      sortedPIDs(app.pids),
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		li, lj := ranked[i].RecvBytes+ranked[i].SendBytes, ranked[j].RecvBytes+ranked[j].SendBytes
		if li != lj {
			return li > lj
		}
		return ranked[i].Name < ranked[j].Name
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	if len(ranked) == 0 {
		return nil
	}
	return ranked
}
