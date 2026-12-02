package platform

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type system struct {
	ports.ProcessProvider
	ports.NetworkProvider
	ports.FileProvider
	ports.HandleProvider
	// networkStats is nil on a platform that cannot read its counters. It is
	// named rather than embedded so that this method can answer for nil: an
	// embedded nil interface would put NetworkStats in the method set and
	// panic when the overview called it.
	networkStats ports.NetworkStatsProvider
	// networkUsage is nil where the platform reports no per-process byte
	// counters. Named for the same reason as networkStats.
	networkUsage ports.ProcessNetworkUsageProvider
	// hosts reads the system hosts file. Writing is not part of it: that is
	// an elevated step the desktop app asks for at save time.
	hosts ports.HostsProvider
	// SSHProvider reads the user's ssh directory: keys, their permissions
	// and what ssh-agent holds. Every platform sets it.
	ports.SSHProvider
}

func NewSystem() ports.System {
	return newSystem()
}

// ListProcessSummaries lists the processes with only the fields a ranking
// page reads. The embedded provider is the concrete one, so the question
// reaches it; a source without a summary path still answers, by listing
// the full rows.
func (s system) ListProcessSummaries(ctx context.Context) ([]domain.Process, error) {
	if summary, ok := s.ProcessProvider.(ports.ProcessSummaryProvider); ok {
		return summary.ListProcessSummaries(ctx)
	}
	return s.ProcessProvider.ListProcesses(ctx)
}

// ListProcessTable lists the processes with the fields a table shows. Like
// the summary, it reaches the concrete provider when it has the read and
// falls back to the whole list when it does not.
func (s system) ListProcessTable(ctx context.Context) ([]domain.Process, error) {
	if table, ok := s.ProcessProvider.(ports.ProcessTableProvider); ok {
		return table.ListProcessTable(ctx)
	}
	return s.ProcessProvider.ListProcesses(ctx)
}

// NetworkStats reports the machine's own network traffic. A platform with no
// counter source reports the measure as not taken rather than failing the
// whole overview.
func (s system) NetworkStats(ctx context.Context) (domain.NetworkStats, error) {
	if s.networkStats == nil {
		return domain.NetworkStats{}, nil
	}
	return s.networkStats.NetworkStats(ctx)
}

// ProcessNetworkUsage reports the bytes each process has moved. A platform
// with no per-process counter source answers nothing, and the overview then
// shows the machine-wide figure alone.
func (s system) ProcessNetworkUsage(ctx context.Context) ([]domain.ProcessNetworkUsage, error) {
	if s.networkUsage == nil {
		return nil, nil
	}
	return s.networkUsage.ProcessNetworkUsage(ctx)
}

// HostsPath is the system hosts file.
func (s system) HostsPath() string {
	return s.hosts.HostsPath()
}

// ReadHosts reads the hosts file. Writing it is a separate, elevated step
// that is not part of this provider.
func (s system) ReadHosts(ctx context.Context) ([]byte, error) {
	return s.hosts.ReadHosts(ctx)
}
