package common

import (
	"context"
	"strconv"
	"strings"
	"syscall"

	gnet "github.com/shirou/gopsutil/v4/net"

	"syskit/internal/domain"
	"syskit/internal/ports"
)

type connectionSource interface {
	ConnectionsWithContext(context.Context, string) ([]gnet.ConnectionStat, error)
}

type NetworkProvider struct {
	source connectionSource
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
		key := entry.Protocol + "|" + entry.LocalAddr + "|" +
			strconv.FormatUint(uint64(entry.LocalPort), 10) + "|" +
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
	stats, err := p.source.ConnectionsWithContext(ctx, "inet")
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	return stats, nil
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
