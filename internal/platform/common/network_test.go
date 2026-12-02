package common

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"syscall"
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/openovax/syskit/internal/domain"
)

type fakeConnectionSource struct {
	items []gnet.ConnectionStat
	err   error
}

func (f fakeConnectionSource) ConnectionsWithContext(context.Context, string) ([]gnet.ConnectionStat, error) {
	return f.items, f.err
}

type connectionSourceFunc func(context.Context, string) ([]gnet.ConnectionStat, error)

func (f connectionSourceFunc) ConnectionsWithContext(ctx context.Context, kind string) ([]gnet.ConnectionStat, error) {
	return f(ctx, kind)
}

type cancelOnErrCheckContext struct {
	context.Context
	checks   int
	cancelAt int
}

func (c *cancelOnErrCheckContext) Err() error {
	c.checks++
	if c.checks >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

type networkListOperation struct {
	name string
	list func(context.Context, *NetworkProvider) error
}

func networkListOperations() []networkListOperation {
	return []networkListOperation{
		{
			name: "ListPorts",
			list: func(ctx context.Context, provider *NetworkProvider) error {
				_, err := provider.ListPorts(ctx)
				return err
			},
		},
		{
			name: "ListConnections",
			list: func(ctx context.Context, provider *NetworkProvider) error {
				_, err := provider.ListConnections(ctx)
				return err
			},
		},
	}
}

func TestNetworkAdapterRequestsInternetSockets(t *testing.T) {
	calls := 0
	provider := &NetworkProvider{source: connectionSourceFunc(func(_ context.Context, kind string) ([]gnet.ConnectionStat, error) {
		calls++
		if kind != "inet" {
			t.Errorf("socket kind = %q, want inet", kind)
		}
		return nil, nil
	})}

	if _, err := provider.ListPorts(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("source calls = %d, want 1", calls)
	}
}

func TestNetworkAdapterSeparatesPortsFromConnections(t *testing.T) {
	provider := &NetworkProvider{source: fakeConnectionSource{items: []gnet.ConnectionStat{
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "LISTEN", Pid: 10},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 50000}, Raddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "ESTABLISHED", Pid: 10},
		{Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "::", Port: 5353}, Status: "NONE", Pid: 20},
		{Family: uint32(syscall.AF_UNIX), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "/tmp/socket"}},
	}}}
	ports, err := provider.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantPorts := []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, State: "LISTEN", PID: 10},
		{Protocol: "udp", LocalAddr: "::", LocalPort: 5353, State: "NONE", PID: 20},
	}
	if !reflect.DeepEqual(ports, wantPorts) {
		t.Fatalf("ports = %#v, want %#v", ports, wantPorts)
	}
	connections, err := provider.ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// A connection has a peer: the listener belongs to the port list, and
	// the unbound UDP socket has nothing on the other end.
	wantConnections := []domain.Connection{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 50000, RemoteAddr: "127.0.0.1", RemotePort: 8080, State: "ESTABLISHED", PID: 10},
	}
	if !reflect.DeepEqual(connections, wantConnections) {
		t.Fatalf("connections = %#v, want %#v", connections, wantConnections)
	}
}

func TestNetworkAdapterPropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := NewNetworkProvider()
	if _, err := provider.ListPorts(ctx); err != context.Canceled {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestNetworkAdapterChecksContextBeforeEnumeration(t *testing.T) {
	for _, operation := range networkListOperations() {
		t.Run(operation.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			calls := 0
			provider := &NetworkProvider{source: connectionSourceFunc(func(context.Context, string) ([]gnet.ConnectionStat, error) {
				calls++
				return nil, nil
			})}

			if err := operation.list(ctx, provider); err != context.Canceled {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if calls != 0 {
				t.Fatalf("source calls = %d, want 0", calls)
			}
		})
	}
}

func TestNetworkAdapterChecksContextAfterEnumeration(t *testing.T) {
	for _, operation := range networkListOperations() {
		t.Run(operation.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			calls := 0
			provider := &NetworkProvider{source: connectionSourceFunc(func(context.Context, string) ([]gnet.ConnectionStat, error) {
				calls++
				cancel()
				return []gnet.ConnectionStat{{
					Family: uint32(syscall.AF_INET),
					Type:   uint32(syscall.SOCK_STREAM),
					Laddr:  gnet.Addr{IP: "127.0.0.1", Port: 8080},
					Status: "LISTEN",
					Pid:    10,
				}}, nil
			})}

			if err := operation.list(ctx, provider); err != context.Canceled {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if calls != 1 {
				t.Fatalf("source calls = %d, want 1", calls)
			}
		})
	}
}

func TestNetworkAdapterChecksContextDuringConversion(t *testing.T) {
	for _, operation := range networkListOperations() {
		t.Run(operation.name, func(t *testing.T) {
			ctx := &cancelOnErrCheckContext{Context: context.Background(), cancelAt: 3}
			provider := &NetworkProvider{source: fakeConnectionSource{items: []gnet.ConnectionStat{
				{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "LISTEN", Pid: 10},
			}}}

			if err := operation.list(ctx, provider); err != context.Canceled {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if ctx.checks < 3 {
				t.Fatalf("context checks = %d, want a check during conversion", ctx.checks)
			}
		})
	}
}

func TestNetworkAdapterPortsUseCaseInsensitiveListenAndKeepAllUDP(t *testing.T) {
	provider := &NetworkProvider{source: fakeConnectionSource{items: []gnet.ConnectionStat{
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "listen", Pid: 10},
		{Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "::1", Port: 8443}, Status: "LiStEn", Pid: 11},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 50000}, Raddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "ESTABLISHED", Pid: 10},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 53}, Pid: 20},
		{Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "::", Port: 5353}, Status: "ESTABLISHED", Pid: 21},
		{Family: uint32(syscall.AF_UNIX), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "/tmp/socket"}, Status: "LISTEN"},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_RAW), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 0}, Status: "LISTEN"},
	}}}

	ports, err := provider.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, State: "listen", PID: 10},
		{Protocol: "tcp", LocalAddr: "::1", LocalPort: 8443, State: "LiStEn", PID: 11},
		{Protocol: "udp", LocalAddr: "127.0.0.1", LocalPort: 53, PID: 20},
		{Protocol: "udp", LocalAddr: "::", LocalPort: 5353, State: "ESTABLISHED", PID: 21},
	}
	if !reflect.DeepEqual(ports, want) {
		t.Fatalf("ports = %#v, want %#v", ports, want)
	}
}

// Two connected UDP sockets on one local port are two rows: the peer is
// part of a socket's identity.
func TestNetworkAdapterPortsKeepConnectedUDPPeersApart(t *testing.T) {
	provider := &NetworkProvider{source: fakeConnectionSource{items: []gnet.ConnectionStat{
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 5000}, Raddr: gnet.Addr{IP: "1.1.1.1", Port: 53}, Pid: 20},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 5000}, Raddr: gnet.Addr{IP: "8.8.8.8", Port: 53}, Pid: 20},
	}}}
	ports, err := provider.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 {
		t.Fatalf("ports = %#v, want both peers", ports)
	}
}

func TestNetworkAdapterConnectionsKeepEstablishedAndClosing(t *testing.T) {
	provider := &NetworkProvider{source: fakeConnectionSource{items: []gnet.ConnectionStat{
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 50000}, Raddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "CLOSE_WAIT", Pid: 10},
		{Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "::", Port: 5353}, Raddr: gnet.Addr{IP: "::1", Port: 5353}, Status: "NONE", Pid: 20},
		{Family: uint32(syscall.AF_UNIX), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "/tmp/socket"}},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_RAW), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 0}, Status: "NONE", Pid: 30},
		// A listener is a port, not a connection; an unbound UDP socket has
		// no peer; and the same socket reported twice is one row.
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "LISTEN", Pid: 10},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 53}, Pid: 40},
		{Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 50000}, Raddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "CLOSE_WAIT", Pid: 10},
	}}}

	connections, err := provider.ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Connection{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 50000, RemoteAddr: "127.0.0.1", RemotePort: 8080, State: "CLOSE_WAIT", PID: 10},
		{Protocol: "udp", LocalAddr: "::", LocalPort: 5353, RemoteAddr: "::1", RemotePort: 5353, State: "NONE", PID: 20},
	}
	if !reflect.DeepEqual(connections, want) {
		t.Fatalf("connections = %#v, want %#v", connections, want)
	}
}

func TestNetworkAdapterPropagatesSourceErrors(t *testing.T) {
	sourceErrors := []struct {
		name string
		err  error
	}{
		{name: "missing lsof", err: exec.ErrNotFound},
		{name: "permission denied", err: os.ErrPermission},
		{name: "enumeration failure", err: errors.New("enumeration failed")},
	}
	for _, sourceError := range sourceErrors {
		for _, operation := range networkListOperations() {
			t.Run(sourceError.name+"/"+operation.name, func(t *testing.T) {
				provider := &NetworkProvider{source: fakeConnectionSource{
					items: []gnet.ConnectionStat{{
						Family: uint32(syscall.AF_INET),
						Type:   uint32(syscall.SOCK_STREAM),
						Laddr:  gnet.Addr{IP: "127.0.0.1", Port: 8080},
						Status: "LISTEN",
						Pid:    10,
					}},
					err: sourceError.err,
				}}

				if err := operation.list(context.Background(), provider); !errors.Is(err, sourceError.err) {
					t.Fatalf("error = %v, want %v", err, sourceError.err)
				}
			})
		}
	}
}

// A read canceled by its caller says nothing about the machine, and it is
// not the next caller's answer: the snapshot keeps only reads that say
// something, so a refresh after a withdrawn one asks its own question
// rather than failing with that caller's cancellation.
func TestConnectionSnapshotDoesNotServeACancelledRead(t *testing.T) {
	var calls int
	source := connectionSourceFunc(func(context.Context, string) ([]gnet.ConnectionStat, error) {
		calls++
		if calls == 1 {
			return nil, context.Canceled
		}
		return []gnet.ConnectionStat{{Pid: 1}}, nil
	})
	var snapshot connectionSnapshot

	if _, err := snapshot.read(context.Background(), source); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read: err = %v, want the cancellation", err)
	}
	stats, err := snapshot.read(context.Background(), source)
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if len(stats) != 1 {
		t.Fatalf("%d stats, want the machine's answer", len(stats))
	}
	if calls != 2 {
		t.Errorf("%d enumerations, want 2: a canceled read is not cached", calls)
	}
}
