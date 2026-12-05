package common

import (
	"context"
	"strings"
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
	// Read per-interface counters so the machine's total can leave out the
	// interfaces that carry traffic a person did not send over the network:
	// loopback copies every local socket, and tunnels, bridges and virtual
	// adapters re-count bytes that also cross a physical interface. Summed
	// as one "all" row, loopback alone was nearly half the traffic on a
	// development machine.
	counters, err := p.source.IOCountersWithContext(ctx, true)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.NetworkStats{}, ctxErr
	}
	if err != nil {
		return domain.NetworkStats{}, err
	}

	var recv, send uint64
	for _, counter := range counters {
		if !countedInterface(counter.Name) {
			continue
		}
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

// virtualInterfacePrefixes are names of interfaces that loop traffic back or
// alias another interface, on the three platforms. A prefix rather than a
// suffix: encodings add numbers (utun3, awdl0, veth8a1f).
var virtualInterfacePrefixes = []string{
	"lo0",       // darwin loopback (linux's is exactly "lo")
	"utun",      // darwin point-to-point tunnels
	"ipsec",     // darwin VPN
	"awdl",      // darwin peer-to-peer Wi-Fi
	"llw",       // darwin low-latency Wi-Fi
	"anpi",      // darwin cellular co-processor
	"gif",       // darwin/bsd tunnel
	"stf",       // 6to4 tunnel
	"bridge",    // virtual bridge
	"ap1",       // darwin hotspot interface
	"veth",      // linux container pairs
	"docker",    // linux docker bridge
	"br-",       // linux bridge networks
	"virbr",     // libvirt bridge
	"tun",       // userspace tunnels
	"tap",       // userspace ethernet
	"wg",        // wireguard
	"tailscale", // tailscale
	"cni",       // kubernetes
	"flannel",   // kubernetes
	"podman",    // podman
	"vboxnet",   // virtualbox
	"vmnet",     // vmware
	"vethernet", // hyper-v switch
	"isatap",    // windows transition tunnel
	"teredo",    // windows transition tunnel
	"npcap",     // windows packet capture loopback
}

// countedInterface reports whether an interface's counters describe traffic
// that crossed the machine's network rather than a copy inside it.
func countedInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	if lower == "lo" || strings.Contains(lower, "loopback") {
		return false
	}
	for _, prefix := range virtualInterfacePrefixes {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}
