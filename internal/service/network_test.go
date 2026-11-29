package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

type fakeNetworkProvider struct {
	ports       []domain.Port
	connections []domain.Connection
	err         error
}

func (f fakeNetworkProvider) ListPorts(context.Context) ([]domain.Port, error) { return f.ports, f.err }
func (f fakeNetworkProvider) ListConnections(context.Context) ([]domain.Connection, error) {
	return f.connections, f.err
}

type fakeProcessLister struct {
	result domain.Result[[]domain.Process]
	err    error
}

func (f fakeProcessLister) ListProcesses(context.Context) (domain.Result[[]domain.Process], error) {
	return f.result, f.err
}

func TestNetworkServiceAssociatesPIDAndKeepsPortsOnProcessFailure(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}},
		fakeProcessLister{err: errors.New("process scan failed")},
	)
	network.now = func() time.Time { return time.Unix(300, 0) }
	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Warnings) != 1 || len(result.Data) != 1 || result.Data[0].PID != 10 {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceAssociatesProcessNames(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}},
		fakeProcessLister{result: domain.Result[[]domain.Process]{Data: []domain.Process{{PID: 10, Name: "server"}}, Complete: true}},
	)
	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Warnings) != 0 || len(result.Data) != 1 || result.Data[0].Process != "server" {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceMarksUnmatchedPIDAssociationPartial(t *testing.T) {
	port := domain.Port{
		Protocol:   "tcp",
		LocalAddr:  "127.0.0.1",
		LocalPort:  8080,
		RemoteAddr: "10.0.0.1",
		RemotePort: 9000,
		State:      "LISTEN",
		PID:        10,
	}
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{port}},
		fakeProcessLister{result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 20, Name: "other"}},
			Complete: true,
		}},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Data, []domain.Port{port}) {
		t.Fatalf("ports = %#v, want unchanged %#v", result.Data, []domain.Port{port})
	}
	if result.Complete || !reflect.DeepEqual(result.Warnings, []string{"process name association failed for 1 port entries"}) {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceDoesNotAssociatePIDZero(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{
			{Protocol: "tcp", LocalPort: 8080, PID: 0},
			{Protocol: "tcp", LocalPort: 8081, PID: 10},
		}},
		fakeProcessLister{result: domain.Result[[]domain.Process]{
			Data: []domain.Process{
				{PID: 0, Name: "unknown"},
				{PID: 10, Name: "ten"},
			},
			Complete: true,
		}},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Port{
		{Protocol: "tcp", LocalPort: 8080, PID: 0},
		{Protocol: "tcp", LocalPort: 8081, PID: 10, Process: "ten"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("ports = %#v, want %#v", result.Data, want)
	}
	if result.Complete || !reflect.DeepEqual(result.Warnings, []string{"process name association failed for 1 port entries"}) {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceAggregatesUnresolvedProcessAssociations(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{
			{Protocol: "tcp", LocalPort: 8080, PID: 20},
			{Protocol: "tcp", LocalPort: 8081, PID: 30},
			{Protocol: "tcp", LocalPort: 8082, PID: 0},
			{Protocol: "tcp", LocalPort: 8083, PID: 10},
			{Protocol: "tcp", LocalPort: 8084, PID: 40, Process: "provider-name"},
		}},
		fakeProcessLister{result: domain.Result[[]domain.Process]{
			Data: []domain.Process{
				{PID: 30, Name: ""},
				{PID: 0, Name: "unknown"},
				{PID: 10, Name: "ten"},
			},
			Complete: true,
		}},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Port{
		{Protocol: "tcp", LocalPort: 8080, PID: 20},
		{Protocol: "tcp", LocalPort: 8081, PID: 30},
		{Protocol: "tcp", LocalPort: 8082, PID: 0},
		{Protocol: "tcp", LocalPort: 8083, PID: 10, Process: "ten"},
		{Protocol: "tcp", LocalPort: 8084, PID: 40, Process: "provider-name"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("ports = %#v, want %#v", result.Data, want)
	}
	if result.Complete || !reflect.DeepEqual(result.Warnings, []string{"process name association failed for 3 port entries"}) {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceEmptyPortsDoNotAddAssociationWarning(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{},
		fakeProcessLister{result: domain.Result[[]domain.Process]{Complete: true}},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Data) != 0 || len(result.Warnings) != 0 {
		t.Fatalf("result = %#v", result)
	}
}

func TestNetworkServiceAppendsAssociationWarningAfterInputWarnings(t *testing.T) {
	networkErr := errors.Join(domain.ErrPartialResult, errors.New("network interface unavailable"))
	network := NewNetworkService(
		fakeNetworkProvider{
			ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}},
			err:   networkErr,
		},
		fakeProcessLister{result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 20, Name: "other"}},
			Complete: false,
			Warnings: []string{"process detail unavailable"},
		}},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantWarnings := []string{
		networkErr.Error(),
		"process detail unavailable",
		"process name association failed for 1 port entries",
	}
	if result.Complete || !reflect.DeepEqual(result.Warnings, wantWarnings) {
		t.Fatalf("result = %#v, want warnings %#v", result, wantWarnings)
	}
}

func TestFilterPortsByProtocolAndNumber(t *testing.T) {
	items := []domain.Port{
		{Protocol: "tcp", LocalPort: 8080},
		{Protocol: "tcp", LocalPort: 9090},
		{Protocol: "udp", LocalPort: 8080},
	}
	port := uint32(8080)
	filtered := FilterPorts(items, PortFilter{Protocol: "tcp", Port: &port})
	if len(filtered) != 1 || filtered[0].Protocol != "tcp" || filtered[0].LocalPort != 8080 {
		t.Fatalf("filtered = %#v", filtered)
	}
}

type recordingNetworkProvider struct {
	ports          []domain.Port
	connections    []domain.Connection
	portsErr       error
	connectionsErr error
	calls          []string
	order          *[]string
	onPorts        func(context.Context)
	onConnections  func(context.Context)
}

func (p *recordingNetworkProvider) ListPorts(ctx context.Context) ([]domain.Port, error) {
	p.calls = append(p.calls, "ports")
	if p.order != nil {
		*p.order = append(*p.order, "network")
	}
	if p.onPorts != nil {
		p.onPorts(ctx)
	}
	return p.ports, p.portsErr
}

func (p *recordingNetworkProvider) ListConnections(ctx context.Context) ([]domain.Connection, error) {
	p.calls = append(p.calls, "connections")
	if p.order != nil {
		*p.order = append(*p.order, "network")
	}
	if p.onConnections != nil {
		p.onConnections(ctx)
	}
	return p.connections, p.connectionsErr
}

type recordingProcessLister struct {
	result domain.Result[[]domain.Process]
	err    error
	calls  int
	order  *[]string
	onList func(context.Context)
}

func (p *recordingProcessLister) ListProcesses(ctx context.Context) (domain.Result[[]domain.Process], error) {
	p.calls++
	if p.order != nil {
		*p.order = append(*p.order, "processes")
	}
	if p.onList != nil {
		p.onList(ctx)
	}
	return p.result, p.err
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

func TestNetworkServiceReturnsFatalNetworkErrorBeforeProcessScan(t *testing.T) {
	networkErr := errors.New("network scan failed")
	provider := &recordingNetworkProvider{portsErr: networkErr}
	processes := &recordingProcessLister{}
	network := NewNetworkService(provider, processes)

	result, err := network.ListPorts(context.Background())
	if err != networkErr {
		t.Fatalf("error = %v, want unchanged %v", err, networkErr)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Port]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
	if !reflect.DeepEqual(provider.calls, []string{"ports"}) || processes.calls != 0 {
		t.Fatalf("network calls = %#v, process calls = %d", provider.calls, processes.calls)
	}
}

func TestNetworkServiceSortsPortsAndPreservesFieldsWithOneTimestamp(t *testing.T) {
	provider := &recordingNetworkProvider{ports: []domain.Port{
		{Protocol: "udp", LocalAddr: "127.0.0.1", LocalPort: 53, RemoteAddr: "10.0.0.1", RemotePort: 5353, State: "active", PID: 9, Process: "existing"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, RemoteAddr: "10.0.0.2", RemotePort: 9000, State: "LISTEN", PID: 30, Process: "stale"},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 8080, RemoteAddr: "10.0.0.3", RemotePort: 9001, State: "LISTEN", PID: 20, Process: "stale"},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 80, RemoteAddr: "10.0.0.4", RemotePort: 9002, State: "LISTEN", PID: 40},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 8080, RemoteAddr: "10.0.0.5", RemotePort: 9003, State: "LISTEN", PID: 10},
	}}
	original := append([]domain.Port(nil), provider.ports...)
	processes := &recordingProcessLister{result: domain.Result[[]domain.Process]{
		Data: []domain.Process{
			{PID: 40, Name: "forty"},
			{PID: 10, Name: "ten"},
			{PID: 30, Name: "thirty"},
			{PID: 20, Name: "twenty"},
		},
		Complete: true,
	}}
	var order []string
	provider.order = &order
	processes.order = &order
	collectedAt := time.Unix(300, 0)
	nowCalls := 0
	network := NewNetworkService(provider, processes)
	network.now = func() time.Time {
		nowCalls++
		return collectedAt
	}

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(provider.ports, original) {
		t.Fatalf("provider input = %#v, want unchanged %#v", provider.ports, original)
	}
	want := []domain.Port{
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 80, RemoteAddr: "10.0.0.4", RemotePort: 9002, State: "LISTEN", PID: 40, Process: "forty"},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 8080, RemoteAddr: "10.0.0.5", RemotePort: 9003, State: "LISTEN", PID: 10, Process: "ten"},
		{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 8080, RemoteAddr: "10.0.0.3", RemotePort: 9001, State: "LISTEN", PID: 20, Process: "twenty"},
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, RemoteAddr: "10.0.0.2", RemotePort: 9000, State: "LISTEN", PID: 30, Process: "thirty"},
		{Protocol: "udp", LocalAddr: "127.0.0.1", LocalPort: 53, RemoteAddr: "10.0.0.1", RemotePort: 5353, State: "active", PID: 9, Process: "existing"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("ports = %#v, want %#v", result.Data, want)
	}
	if !result.Complete || len(result.Warnings) != 0 || result.Source != "gopsutil/net" || !result.CollectedAt.Equal(collectedAt) || nowCalls != 1 {
		t.Fatalf("metadata = %#v, now calls = %d", result, nowCalls)
	}
	if !reflect.DeepEqual(order, []string{"network", "processes"}) {
		t.Fatalf("call order = %#v", order)
	}
}

func TestNetworkServicePartialInputsMergeWarningsAndMetadata(t *testing.T) {
	networkErr := errors.Join(domain.ErrPartialResult, errors.New("network interface unavailable"))
	provider := &recordingNetworkProvider{
		ports:    []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}},
		portsErr: networkErr,
	}
	processes := &recordingProcessLister{result: domain.Result[[]domain.Process]{
		Data:     []domain.Process{{PID: 10, Name: "server"}},
		Complete: false,
		Warnings: []string{"process detail unavailable"},
	}}
	collectedAt := time.Unix(310, 0)
	nowCalls := 0
	network := NewNetworkService(provider, processes)
	network.now = func() time.Time {
		nowCalls++
		return collectedAt
	}

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || result.Data[0].Process != "server" {
		t.Fatalf("result = %#v", result)
	}
	wantWarnings := []string{networkErr.Error(), "process detail unavailable"}
	if !reflect.DeepEqual(result.Warnings, wantWarnings) {
		t.Fatalf("warnings = %#v, want %#v", result.Warnings, wantWarnings)
	}
	if result.Source != "gopsutil/net" || !result.CollectedAt.Equal(collectedAt) || nowCalls != 1 {
		t.Fatalf("metadata = %#v, now calls = %d", result, nowCalls)
	}
}

func TestNetworkServicePreservesPortsWhenProcessScanFails(t *testing.T) {
	processErr := errors.New("process scan failed")
	provider := &recordingNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}}
	network := NewNetworkService(provider, &recordingProcessLister{err: processErr})

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || result.Data[0].PID != 10 || !reflect.DeepEqual(result.Warnings, []string{processErr.Error()}) {
		t.Fatalf("result = %#v", result)
	}
}

func TestANetworkCollectionCarriesTheProcessListItRead(t *testing.T) {
	provider := &recordingNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}}
	processes := &recordingProcessLister{result: domain.Result[[]domain.Process]{
		Data:     []domain.Process{{PID: 10, Name: "node", Executable: "/usr/bin/node"}},
		Complete: true,
	}}
	network := NewNetworkService(provider, processes)

	both, err := network.ListPortsWithProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The page groups ports by program, so the list the owners were named
	// from comes back with them instead of being read a second time.
	if both.Processes == nil {
		t.Fatal("the collection read processes but returned none")
	}
	if len(both.Processes.Data) != 1 || both.Processes.Data[0].Name != "node" {
		t.Fatalf("processes = %#v", both.Processes)
	}
	if processes.calls != 1 {
		t.Errorf("%d process reads, want 1", processes.calls)
	}
	if len(both.Ports.Data) != 1 || both.Ports.Data[0].Process != "node" {
		t.Fatalf("ports = %#v", both.Ports)
	}
}

func TestANetworkCollectionDoesNotCarryAProcessListItCouldNotRead(t *testing.T) {
	processErr := errors.New("process scan failed")
	provider := &recordingNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}}
	network := NewNetworkService(provider, &recordingProcessLister{err: processErr})

	both, err := network.ListPortsWithProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// A refused read leaves the page its old rows rather than replacing them
	// with an empty list.
	if both.Processes != nil {
		t.Error("a refused process read was carried as a list")
	}
	if len(both.Ports.Data) != 1 {
		t.Fatalf("ports were dropped with the process read: %#v", both.Ports)
	}
}

func TestNetworkServiceFatalProcessErrorAddsOnlyOneWarning(t *testing.T) {
	processErr := errors.New("process scan failed")
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}},
		fakeProcessLister{
			result: domain.Result[[]domain.Process]{Complete: true, Warnings: []string{"stale result warning"}},
			err:    processErr,
		},
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Warnings, []string{processErr.Error()}) {
		t.Fatalf("warnings = %#v, want only the fatal process error", result.Warnings)
	}
}

func TestNetworkServiceFatalProcessErrorIgnoresStaleProcessData(t *testing.T) {
	processErr := errors.New("process scan failed")
	providerPort := domain.Port{
		Protocol:   "tcp",
		LocalAddr:  "127.0.0.1",
		LocalPort:  8080,
		RemoteAddr: "10.0.0.1",
		RemotePort: 9000,
		State:      "LISTEN",
		PID:        10,
		Process:    "existing",
	}
	provider := &recordingNetworkProvider{ports: []domain.Port{providerPort}}
	processes := &recordingProcessLister{
		result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 10, Name: "stale"}},
			Complete: true,
			Warnings: []string{"stale result warning"},
		},
		err: processErr,
	}
	collectedAt := time.Unix(300, 0)
	network := NewNetworkService(provider, processes)
	network.now = func() time.Time { return collectedAt }

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Result[[]domain.Port]{
		Data:        []domain.Port{providerPort},
		CollectedAt: collectedAt.UTC(),
		Source:      "gopsutil/net",
		Complete:    false,
		Warnings:    []string{processErr.Error()},
	}
	if !reflect.DeepEqual(result, want) {
		t.Fatalf("result = %#v, want %#v", result, want)
	}
}

func TestNetworkServiceListConnectionsPreservesProviderOrderWithoutProcessScan(t *testing.T) {
	connections := []domain.Connection{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, RemoteAddr: "10.0.0.1", RemotePort: 9000, State: "ESTABLISHED", PID: 10},
		{Protocol: "udp", LocalAddr: "0.0.0.0", LocalPort: 53, RemoteAddr: "10.0.0.2", RemotePort: 5353, State: "active", PID: 20},
	}
	provider := &recordingNetworkProvider{connections: connections}
	processes := &recordingProcessLister{err: errors.New("must not be called")}
	collectedAt := time.Unix(320, 0)
	nowCalls := 0
	network := NewNetworkService(provider, processes)
	network.now = func() time.Time {
		nowCalls++
		return collectedAt
	}

	result, err := network.ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Data, connections) {
		t.Fatalf("connections = %#v, want provider order %#v", result.Data, connections)
	}
	if !result.Complete || len(result.Warnings) != 0 || result.Source != "gopsutil/net" || !result.CollectedAt.Equal(collectedAt) || nowCalls != 1 {
		t.Fatalf("metadata = %#v, now calls = %d", result, nowCalls)
	}
	if processes.calls != 0 || !reflect.DeepEqual(provider.calls, []string{"connections"}) {
		t.Fatalf("network calls = %#v, process calls = %d", provider.calls, processes.calls)
	}
}

func TestNetworkServiceListConnectionsHandlesFatalAndPartialErrors(t *testing.T) {
	t.Run("fatal", func(t *testing.T) {
		networkErr := errors.New("connection scan failed")
		provider := &recordingNetworkProvider{connectionsErr: networkErr}
		processes := &recordingProcessLister{}
		network := NewNetworkService(provider, processes)

		result, err := network.ListConnections(context.Background())
		if err != networkErr || !reflect.DeepEqual(result, domain.Result[[]domain.Connection]{}) {
			t.Fatalf("result = %#v, error = %v", result, err)
		}
		if processes.calls != 0 {
			t.Fatalf("process calls = %d", processes.calls)
		}
	})

	t.Run("partial", func(t *testing.T) {
		networkErr := errors.Join(domain.ErrPartialResult, errors.New("connection detail unavailable"))
		connections := []domain.Connection{{Protocol: "tcp", LocalPort: 8080, PID: 10}}
		provider := &recordingNetworkProvider{connections: connections, connectionsErr: networkErr}
		processes := &recordingProcessLister{}
		collectedAt := time.Unix(330, 0)
		network := NewNetworkService(provider, processes)
		network.now = func() time.Time { return collectedAt }

		result, err := network.ListConnections(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.Complete || !reflect.DeepEqual(result.Data, connections) || !reflect.DeepEqual(result.Warnings, []string{networkErr.Error()}) {
			t.Fatalf("result = %#v", result)
		}
		if result.Source != "gopsutil/net" || !result.CollectedAt.Equal(collectedAt) || processes.calls != 0 {
			t.Fatalf("metadata = %#v, process calls = %d", result, processes.calls)
		}
	})
}

func TestNetworkServiceReturnsCancellationDuringPortProcessing(t *testing.T) {
	// Four context checks precede mapping: before/after each external call.
	// Subsequent checks occur once per process, once per port, and in sorting.
	tests := []struct {
		name      string
		ports     []domain.Port
		processes []domain.Process
		cancelAt  int
	}{
		{
			name:      "process PID/name mapping",
			processes: []domain.Process{{PID: 10, Name: "ten"}, {PID: 20, Name: "twenty"}},
			cancelAt:  6, // Second process-mapping iteration.
		},
		{
			name:      "port mapping/association",
			ports:     []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}, {Protocol: "tcp", LocalPort: 8081, PID: 20}},
			processes: []domain.Process{{PID: 10, Name: "ten"}},
			cancelAt:  7, // Second port-mapping iteration, after the first association.
		},
		{
			name:     "port sorting",
			ports:    []domain.Port{{Protocol: "tcp", LocalPort: 8080}, {Protocol: "tcp", LocalPort: 80}},
			cancelAt: 7, // First sorting comparison.
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &cancelOnErrCheckContext{Context: context.Background(), cancelAt: tt.cancelAt}
			provider := &recordingNetworkProvider{ports: tt.ports}
			processes := &recordingProcessLister{result: domain.Result[[]domain.Process]{
				Data:     tt.processes,
				Complete: true,
			}}
			network := NewNetworkService(provider, processes)

			result, err := network.ListPorts(ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context cancellation", err)
			}
			if !reflect.DeepEqual(result, domain.Result[[]domain.Port]{}) {
				t.Fatalf("result = %#v, want zero result", result)
			}
			if ctx.checks != tt.cancelAt {
				t.Fatalf("context checks = %d, want %d", ctx.checks, tt.cancelAt)
			}
		})
	}
}

func TestNetworkServiceChecksContextBeforeExternalCalls(t *testing.T) {
	for _, method := range []string{"ports", "connections"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			provider := &recordingNetworkProvider{}
			processes := &recordingProcessLister{}
			network := NewNetworkService(provider, processes)

			var err error
			if method == "ports" {
				_, err = network.ListPorts(ctx)
			} else {
				_, err = network.ListConnections(ctx)
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context cancellation", err)
			}
			if len(provider.calls) != 0 || processes.calls != 0 {
				t.Fatalf("network calls = %#v, process calls = %d", provider.calls, processes.calls)
			}
		})
	}
}

func TestNetworkServiceReturnsCancellationAfterNetworkCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	provider := &recordingNetworkProvider{
		ports:    []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}},
		portsErr: errors.New("network scan failed"),
		onPorts:  func(context.Context) { cancel() },
	}
	processes := &recordingProcessLister{}
	network := NewNetworkService(provider, processes)

	result, err := network.ListPorts(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Port]{}) || processes.calls != 0 {
		t.Fatalf("result = %#v, process calls = %d", result, processes.calls)
	}
}

func TestNetworkServiceReturnsCancellationAfterProcessCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	provider := &recordingNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}}
	processes := &recordingProcessLister{
		err:    errors.New("process scan failed"),
		onList: func(context.Context) { cancel() },
	}
	network := NewNetworkService(provider, processes)

	result, err := network.ListPorts(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Port]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
}

func TestNetworkServiceReturnsCancellationAfterConnectionCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	provider := &recordingNetworkProvider{
		connections:    []domain.Connection{{Protocol: "tcp", LocalPort: 8080}},
		connectionsErr: errors.Join(domain.ErrPartialResult, errors.New("connection detail unavailable")),
		onConnections:  func(context.Context) { cancel() },
	}
	network := NewNetworkService(provider, &recordingProcessLister{})

	result, err := network.ListConnections(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Connection]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
}

func TestNetworkServiceDoesNotConvertContextErrorsToWarnings(t *testing.T) {
	for _, contextErr := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(contextErr.Error(), func(t *testing.T) {
			provider := &recordingNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080}}}
			network := NewNetworkService(provider, &recordingProcessLister{err: contextErr})

			result, err := network.ListPorts(context.Background())
			if !errors.Is(err, contextErr) {
				t.Fatalf("error = %v, want %v", err, contextErr)
			}
			if !reflect.DeepEqual(result, domain.Result[[]domain.Port]{}) {
				t.Fatalf("result = %#v, want zero result", result)
			}
		})
	}
}

func TestFilterPortsMatchesProtocolCaseInsensitivelyAndAllowsAll(t *testing.T) {
	items := []domain.Port{
		{Protocol: "tcp", LocalPort: 8080, RemotePort: 8080},
		{Protocol: "TCP", LocalPort: 9090, RemotePort: 8080},
		{Protocol: "udp", LocalPort: 8080},
	}
	port := uint32(8080)
	missingPort := uint32(9090)
	tests := []struct {
		name   string
		filter PortFilter
		want   []domain.Port
	}{
		{name: "case insensitive protocol", filter: PortFilter{Protocol: "TcP"}, want: items[:2]},
		{name: "empty protocol", filter: PortFilter{}, want: items},
		{name: "all protocol", filter: PortFilter{Protocol: "ALL", Port: &port}, want: []domain.Port{items[0], items[2]}},
		{name: "local port only", filter: PortFilter{Port: &port}, want: []domain.Port{items[0], items[2]}},
		{name: "no matches", filter: PortFilter{Protocol: "udp", Port: &missingPort}, want: []domain.Port{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FilterPorts(items, tt.filter); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("filtered = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestFilterPortsReturnsIndependentSliceWithoutMutatingInput(t *testing.T) {
	items := []domain.Port{{Protocol: "tcp", LocalPort: 8080, Process: "server"}}
	original := append([]domain.Port(nil), items...)

	filtered := FilterPorts(items, PortFilter{})
	if len(filtered) != 1 || &filtered[0] == &items[0] {
		t.Fatalf("filtered = %#v, want independent slice", filtered)
	}
	filtered[0].Process = "changed"
	if !reflect.DeepEqual(items, original) {
		t.Fatalf("input = %#v, want %#v", items, original)
	}
}

func TestNetworkServicePartialWarningIsReadable(t *testing.T) {
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}, err: domain.ErrPartialResult},
		fakeProcessLister{result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 10, Name: "server"}},
			Complete: true,
		}},
	)
	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Warnings) != 1 || !strings.Contains(strings.ToLower(result.Warnings[0]), "partial") {
		t.Fatalf("result = %#v", result)
	}
}

type summarizingProcessLister struct {
	recordingProcessLister
	summaryResult domain.Result[[]domain.Process]
	summaryCalls  int
}

func (p *summarizingProcessLister) ListProcessSummaries(context.Context) (domain.Result[[]domain.Process], error) {
	p.summaryCalls++
	return p.summaryResult, nil
}

func TestNetworkServiceNamesPortsFromTheProcessSummary(t *testing.T) {
	// The port table shows a name and an executable per row; the full list
	// reads a command line and thread count for every process on the
	// machine, which no row here uses.
	processes := &summarizingProcessLister{
		recordingProcessLister: recordingProcessLister{result: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 10, Name: "from-full"}},
			Complete: true,
		}},
		summaryResult: domain.Result[[]domain.Process]{
			Data:     []domain.Process{{PID: 10, Name: "server", Executable: "/usr/bin/server"}},
			Complete: true,
		},
	}
	network := NewNetworkService(
		fakeNetworkProvider{ports: []domain.Port{{Protocol: "tcp", LocalPort: 8080, PID: 10}}},
		processes,
	)

	result, err := network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if processes.summaryCalls != 1 || processes.calls != 0 {
		t.Fatalf("summary calls = %d, full calls = %d, want the summary only", processes.summaryCalls, processes.calls)
	}
	if len(result.Data) != 1 || result.Data[0].Process != "server" || result.Data[0].Executable != "/usr/bin/server" {
		t.Fatalf("port = %#v, want the summary's name and executable", result.Data)
	}
}
