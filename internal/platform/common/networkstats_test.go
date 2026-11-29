package common

import (
	"context"
	"errors"
	"testing"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
)

type fakeCounterSource struct {
	counters []gnet.IOCountersStat
	err      error
}

func (f *fakeCounterSource) IOCountersWithContext(context.Context, bool) ([]gnet.IOCountersStat, error) {
	return f.counters, f.err
}

func TestNetworkStatsTurnsCountersIntoARate(t *testing.T) {
	now := time.Unix(100, 0)
	source := &fakeCounterSource{counters: []gnet.IOCountersStat{
		{Name: "en0", BytesRecv: 1000, BytesSent: 4000},
		{Name: "en1", BytesRecv: 500, BytesSent: 1000},
	}}
	provider := &NetworkStatsProvider{source: source, now: func() time.Time { return now }}

	first, err := provider.NetworkStats(context.Background())
	if err != nil {
		t.Fatalf("first collection: %v", err)
	}
	if !first.Measured {
		t.Error("first collection is not marked measured")
	}
	// Counters are summed over interfaces, not read from the "all" row.
	if first.RecvBytes != 1500 || first.SendBytes != 5000 {
		t.Errorf("totals = %d/%d, want 1500/5000", first.RecvBytes, first.SendBytes)
	}
	// The first collection has no previous sample, so the rate is unknown
	// rather than a rate against zero.
	if first.RateKnown {
		t.Error("first collection claims a rate it could not have measured")
	}
	if first.RecvRate != 0 || first.SendRate != 0 {
		t.Errorf("first rates = %v/%v, want 0/0", first.RecvRate, first.SendRate)
	}

	source.counters = []gnet.IOCountersStat{{Name: "en0", BytesRecv: 3548, BytesSent: 6000}}
	now = now.Add(2 * time.Second)
	second, err := provider.NetworkStats(context.Background())
	if err != nil {
		t.Fatalf("second collection: %v", err)
	}
	if !second.RateKnown {
		t.Error("second collection does not claim the rate it measured")
	}
	if second.RecvRate != 1024 || second.SendRate != 500 {
		t.Errorf("rates = %v/%v, want 1024/500", second.RecvRate, second.SendRate)
	}
	if second.RecvBytes != 3548 || second.SendBytes != 6000 {
		t.Errorf("totals = %d/%d, want 3548/6000", second.RecvBytes, second.SendBytes)
	}
}

func TestNetworkStatsDoesNotReportANegativeRateAfterACounterResets(t *testing.T) {
	now := time.Unix(100, 0)
	source := &fakeCounterSource{counters: []gnet.IOCountersStat{{BytesRecv: 5000, BytesSent: 5000}}}
	provider := &NetworkStatsProvider{source: source, now: func() time.Time { return now }}
	if _, err := provider.NetworkStats(context.Background()); err != nil {
		t.Fatalf("first collection: %v", err)
	}

	// An interface reset takes its counters back to zero.
	source.counters = []gnet.IOCountersStat{{BytesRecv: 100, BytesSent: 200}}
	now = now.Add(time.Second)
	// Send did not reset; receive did.
	stats, err := provider.NetworkStats(context.Background())
	if err != nil {
		t.Fatalf("second collection: %v", err)
	}
	if stats.RecvRate != 0 {
		t.Errorf("receive rate after a reset = %v, want 0", stats.RecvRate)
	}
	if stats.SendRate != 0 {
		t.Errorf("send rate after a reset = %v, want 0", stats.SendRate)
	}
}

func TestNetworkStatsReportsAFailure(t *testing.T) {
	source := &fakeCounterSource{err: errors.New("no counters")}
	provider := &NetworkStatsProvider{source: source, now: time.Now}
	if _, err := provider.NetworkStats(context.Background()); err == nil {
		t.Fatal("NetworkStats swallowed the source error")
	}
}

func TestNetworkStatsHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &NetworkStatsProvider{source: &fakeCounterSource{}, now: time.Now}
	if _, err := provider.NetworkStats(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
