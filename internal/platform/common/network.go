package common

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type connectionSource interface {
	ConnectionsWithContext(context.Context, string) ([]gnet.ConnectionStat, error)
}

type NetworkProvider struct {
	source connectionSource
	snap   connectionSnapshot
}

var _ ports.NetworkProvider = (*NetworkProvider)(nil)
var _ connectionSource = gopsutilConnectionSource{}

func NewNetworkProvider() *NetworkProvider {
	return &NetworkProvider{source: newConnectionSource()}
}

type gopsutilConnectionSource struct{}

func (gopsutilConnectionSource) ConnectionsWithContext(ctx context.Context, kind string) ([]gnet.ConnectionStat, error) {
	return gnet.ConnectionsWithContext(ctx, kind)
}

func (p *NetworkProvider) ListPorts(ctx context.Context) ([]domain.Port, error) {
	stats, err := p.connections(ctx)
	if err != nil {
		return nil, err
	}

	ports := make([]domain.Port, 0, len(stats))
	// The platform reports a socket once per file descriptor that holds it:
	// a multi-homed UDP socket, or one opened several ways, appears ten
	// times with the same owner and the same port. That is one port, and
	// listing it ten times made a person think they could not tell the rows
	// apart.
	seen := make(map[string]struct{}, len(stats))
	for _, stat := range stats {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		protocol := networkProtocol(stat)
		if protocol == "" {
			continue
		}
		if protocol == "tcp" && !strings.EqualFold(stat.Status, "LISTEN") {
			continue
		}
		// Port 0 is not a port: it is what a socket that has not been bound
		// reports, and it tells a reader nothing.
		if stat.Laddr.Port == 0 {
			continue
		}
		entry := domain.Port{
			Protocol:   protocol,
			LocalAddr:  stat.Laddr.IP,
			LocalPort:  stat.Laddr.Port,
			RemoteAddr: stat.Raddr.IP,
			RemotePort: stat.Raddr.Port,
			State:      stat.Status,
			PID:        stat.Pid,
		}
		// The peer is part of a socket's identity: two connected UDP sockets
		// on one local port are two ports, not one.
		key := entry.Protocol + "|" + entry.LocalAddr + "|" +
			strconv.FormatUint(uint64(entry.LocalPort), 10) + "|" +
			entry.RemoteAddr + "|" +
			strconv.FormatUint(uint64(entry.RemotePort), 10) + "|" +
			strconv.FormatInt(int64(entry.PID), 10)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		ports = append(ports, entry)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ports, nil
}

func (p *NetworkProvider) ListConnections(ctx context.Context) ([]domain.Connection, error) {
	stats, err := p.connections(ctx)
	if err != nil {
		return nil, err
	}

	connections := make([]domain.Connection, 0, len(stats))
	// A connection is something with a peer: a listening socket belongs to
	// the port list, and a socket with no local port has not been bound, so
	// neither is a connection. The platform also reports one socket once per
	// descriptor that holds it, and the same row twice tells a reader
	// nothing.
	seen := make(map[string]struct{}, len(stats))
	for _, stat := range stats {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		protocol := networkProtocol(stat)
		if protocol == "" {
			continue
		}
		if stat.Laddr.Port == 0 {
			continue
		}
		if protocol == "tcp" && strings.EqualFold(stat.Status, "LISTEN") {
			continue
		}
		if protocol == "udp" && stat.Raddr.Port == 0 {
			continue
		}
		connection := domain.Connection{
			Protocol:   protocol,
			LocalAddr:  stat.Laddr.IP,
			LocalPort:  stat.Laddr.Port,
			RemoteAddr: stat.Raddr.IP,
			RemotePort: stat.Raddr.Port,
			State:      stat.Status,
			PID:        stat.Pid,
		}
		key := connection.Protocol + "|" + connection.LocalAddr + "|" +
			strconv.FormatUint(uint64(connection.LocalPort), 10) + "|" +
			connection.RemoteAddr + "|" +
			strconv.FormatUint(uint64(connection.RemotePort), 10) + "|" +
			connection.State + "|" +
			strconv.FormatInt(int64(connection.PID), 10)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		connections = append(connections, connection)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return connections, nil
}

func (p *NetworkProvider) connections(ctx context.Context) ([]gnet.ConnectionStat, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stats, err := p.snap.read(ctx, p.source)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	return stats, nil
}

// Sharing one reading of the socket table.
//
// The ports and the connections are two views of one enumeration, and on
// macOS that enumeration is the expensive part of a scan: measured here at
// about 120 ms for the whole machine, against 110 ms for 650 processes.
// The overview asks for both at once, so without sharing it runs the
// enumeration twice - once per view, in parallel, both paying the same cost
// to read the same table - and a window that refreshes every second pays
// that twice a second forever.
//
// One reading serves both when they are asked for within connectionTTL. The
// period is short enough that a page refreshed once a second still sees the
// sockets as they are now, and long enough to cover the two views of one
// page, which are asked for together.

// connectionTTL is how long one reading of the socket table serves.
const connectionTTL = 250 * time.Millisecond

type connectionSnapshot struct {
	mu    sync.Mutex
	at    time.Time
	stats []gnet.ConnectionStat
	err   error
	// wait is closed when the reading in flight finishes, and is nil when
	// there is none.
	wait chan struct{}
}

// read returns a reading no older than connectionTTL, sharing one in-flight
// enumeration with every other caller.
func (s *connectionSnapshot) read(ctx context.Context, source connectionSource) ([]gnet.ConnectionStat, error) {
	for {
		s.mu.Lock()
		if !s.at.IsZero() && time.Since(s.at) < connectionTTL {
			stats, err := s.stats, s.err
			s.mu.Unlock()
			return stats, err
		}
		if s.wait != nil {
			wait := s.wait
			s.mu.Unlock()
			select {
			case <-wait:
				// The reading that was in flight is now cached, or failed;
				// the top of the loop answers from it.
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		wait := make(chan struct{})
		s.wait = wait
		s.mu.Unlock()

		stats, err := source.ConnectionsWithContext(ctx, "inet")

		s.mu.Lock()
		// A canceled or timed-out read says nothing about the machine, and
		// caching its error would serve it to the next caller, whose own
		// question is still worth asking.
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.at = time.Now()
			s.stats, s.err = stats, err
		}
		s.wait = nil
		s.mu.Unlock()
		close(wait)
		return stats, err
	}
}

func networkProtocol(stat gnet.ConnectionStat) string {
	if stat.Family == uint32(syscall.AF_UNIX) {
		return ""
	}
	switch stat.Type {
	case uint32(syscall.SOCK_STREAM):
		return "tcp"
	case uint32(syscall.SOCK_DGRAM):
		return "udp"
	default:
		return ""
	}
}
