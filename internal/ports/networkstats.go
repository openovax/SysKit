package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

// NetworkStatsProvider reports the machine's own network traffic. It is
// separate from NetworkProvider because not every platform can fill it in:
// a provider with no counters reports Measured false, so the overview says
// the measure was not taken rather than showing a zero it did not read.
type NetworkStatsProvider interface {
	NetworkStats(context.Context) (domain.NetworkStats, error)
}
