package service

import (
	"context"
	"errors"
	"runtime"
	"sort"
	"sync"
	"time"

	"syskit/internal/domain"
	"syskit/internal/ports"
)

// OverviewService summarizes the machine in one pass. It reads the
// providers directly instead of composing the other services, so that a
// dashboard refresh lists processes once rather than once per section.
type OverviewService struct {
	processes ports.ProcessProvider
	network   ports.NetworkProvider
	now       func() time.Time
}

func NewOverviewService(system ports.System) *OverviewService {
	return &OverviewService{
		processes: system,
		network:   system,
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
		wg          sync.WaitGroup
		processes   []domain.Process
		ports       []domain.Port
		connections []domain.Connection
		processErr  error
		portErr     error
		connErr     error
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		processes, processErr = s.processes.ListProcesses(ctx)
	}()
	go func() {
		defer wg.Done()
		ports, portErr = s.network.ListPorts(ctx)
	}()
	go func() {
		defer wg.Done()
		connections, connErr = s.network.ListConnections(ctx)
	}()
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return domain.Result[domain.Overview]{}, err
	}

	complete := true
	var warnings []string
	for _, failure := range []struct {
		section string
		err     error
	}{
		{"processes", processErr},
		{"ports", portErr},
		{"connections", connErr},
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

	overview := domain.Overview{
		Platform:           runtime.GOOS,
		Arch:               runtime.GOARCH,
		Processes:          len(processes),
		TopMemoryProcesses: rankProcesses(processes, overviewTopProcesses, measureMemory),
		TopCPUProcesses:    rankProcesses(processes, overviewTopProcesses, measureCPU),
		TopDiskProcesses:   rankProcesses(processes, overviewTopProcesses, measureDisk),
		CollectedAt:        s.now().UTC(),
	}
	if processErr != nil && !errors.Is(processErr, domain.ErrPartialResult) {
		overview.Processes = 0
	}
	for _, port := range ports {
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
	measureDisk   = measure{of: func(p domain.Process) float64 { return p.DiskReadRate + p.DiskWriteRate }}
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
