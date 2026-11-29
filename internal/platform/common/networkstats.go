package common

import (
	"context"
	"sync"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// The machine's own network counters, summed over its interfaces.

type networkCounterSource interface {
	IOCountersWithContext(context.Context, bool) ([]gnet.IOCountersStat, error)
}

type gopsutilNetworkCounterSource struct{}

func (gopsutilNetworkCounterSource) IOCountersWithContext(ctx context.Context, pernic bool) ([]gnet.IOCountersStat, error) {
	return gnet.IOCountersWithContext(ctx, pernic)
}

// NetworkStatsProvider turns the platform's cumulative byte counters into
// the rate a page shows. A machine has one set of counters, so the previous
// sample is kept here rather than per caller: the first collection reports
// the totals with no rate yet, and every later one a rate since the last.
type NetworkStatsProvider struct {
	source networkCounterSource
	now    func() time.Time

	mu       sync.Mutex
	previous *networkSample
}

type networkSample struct {
	recv uint64
	send uint64
	at   time.Time
}

var _ ports.NetworkStatsProvider = (*NetworkStatsProvider)(nil)

func NewNetworkStatsProvider() *NetworkStatsProvider {
	return &NetworkStatsProvider{
		source: gopsutilNetworkCounterSource{},
		now:    time.Now,
	}
}

func (p *NetworkStatsProvider) NetworkStats(ctx context.Context) (domain.NetworkStats, error) {
	if err := ctx.Err(); err != nil {
		return domain.NetworkStats{}, err
	}
	counters, err := p.source.IOCountersWithContext(ctx, false)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.NetworkStats{}, ctxErr
	}
	if err != nil {
		return domain.NetworkStats{}, err
	}

	// The counters are cumulative and may be reported per interface; both
	// the totals and the rate a person reads are for the machine as a
	// whole.
	var recv, send uint64
	for _, counter := range counters {
		recv += counter.BytesRecv
		send += counter.BytesSent
	}

	now := p.now()
	stats := domain.NetworkStats{
		Measured:  true,
		RecvBytes: recv,
		SendBytes: send,
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if previous := p.previous; previous != nil {
		if elapsed := now.Sub(previous.at).Seconds(); elapsed > 0 {
			stats.RateKnown = true
			// A counter that went backwards means the interface reset;
			// a negative rate is not a thing to show.
			if recv >= previous.recv {
				stats.RecvRate = float64(recv-previous.recv) / elapsed
			}
			if send >= previous.send {
				stats.SendRate = float64(send-previous.send) / elapsed
			}
		}
	}
	p.previous = &networkSample{recv: recv, send: send, at: now}
	return stats, nil
}
