package app

import (
	"context"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

type fakeContainerSystem struct {
	processes       []domain.Process
	ports           []domain.Port
	files           []domain.FileOwner
	handles         []domain.Handle
	processCalls    int
	portCalls       int
	connectionCalls int
	fileCalls       int
	processFileCall int
	handleCalls     int
}

func (s *fakeContainerSystem) ListProcesses(context.Context) ([]domain.Process, error) {
	s.processCalls++
	return append([]domain.Process(nil), s.processes...), nil
}

func (s *fakeContainerSystem) GetProcess(_ context.Context, pid int32) (*domain.Process, error) {
	for _, process := range s.processes {
		if process.PID == pid {
			copy := process
			return &copy, nil
		}
	}
	return nil, domain.ErrProcessNotFound
}

func (s *fakeContainerSystem) KillProcess(context.Context, int32) error {
	return domain.ErrUnsupported
}

func (s *fakeContainerSystem) TerminateProcess(context.Context, int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

func (s *fakeContainerSystem) ListPorts(context.Context) ([]domain.Port, error) {
	s.portCalls++
	return append([]domain.Port(nil), s.ports...), nil
}

func (s *fakeContainerSystem) ListConnections(context.Context) ([]domain.Connection, error) {
	s.connectionCalls++
	return []domain.Connection{{Protocol: "tcp", LocalPort: 8080, PID: 10}}, nil
}

func (s *fakeContainerSystem) FindFileOwners(context.Context, string) ([]domain.FileOwner, error) {
	s.fileCalls++
	return append([]domain.FileOwner(nil), s.files...), nil
}

func (s *fakeContainerSystem) FindProcessFiles(context.Context, int32) ([]domain.FileOwner, error) {
	s.processFileCall++
	return append([]domain.FileOwner(nil), s.files...), nil
}

func (s *fakeContainerSystem) ListProcessHandles(context.Context, int32) ([]domain.Handle, error) {
	s.handleCalls++
	return append([]domain.Handle(nil), s.handles...), nil
}

func TestNewContainerWithSystemWiresDeterministicServices(t *testing.T) {
	system := &fakeContainerSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports:     []domain.Port{{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10}},
		files:     []domain.FileOwner{{PID: 10, Path: "/tmp/server.log", FD: "3", LockState: domain.FileLockStateLocked}},
		handles:   []domain.Handle{{PID: 10, Type: "File", HandleID: "4", Name: "server.log"}},
	}
	container := NewContainerWithSystem(system)
	if container == nil || container.Processes == nil || container.Network == nil || container.Files == nil || container.Handles == nil {
		t.Fatalf("container = %#v", container)
	}

	processes, err := container.Processes.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !processes.Complete || len(processes.Data) != 1 || processes.Data[0].Name != "server" {
		t.Fatalf("processes = %#v", processes)
	}

	ports, err := container.Network.ListPorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !ports.Complete || len(ports.Data) != 1 || ports.Data[0].Process != "server" {
		t.Fatalf("ports = %#v", ports)
	}

	connections, err := container.Network.ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !connections.Complete || len(connections.Data) != 1 || connections.Data[0].PID != 10 {
		t.Fatalf("connections = %#v", connections)
	}

	owners, err := container.Files.FindOwners(context.Background(), "/tmp/server.log")
	if err != nil {
		t.Fatal(err)
	}
	if !owners.Complete || len(owners.Data) != 1 || owners.Data[0].Process != "server" || owners.Data[0].LockState != domain.FileLockStateUnknown {
		t.Fatalf("owners = %#v", owners)
	}

	processFiles, err := container.Files.ListProcessFiles(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if !processFiles.Complete || len(processFiles.Data) != 1 || processFiles.Data[0].Process != "server" {
		t.Fatalf("process files = %#v", processFiles)
	}

	handles, err := container.Handles.ListProcessHandles(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if !handles.Complete || len(handles.Data) != 1 || handles.Data[0].Process != "server" {
		t.Fatalf("handles = %#v", handles)
	}

	if system.processCalls != 2 || system.portCalls != 1 || system.connectionCalls != 1 || system.fileCalls != 1 || system.processFileCall != 1 || system.handleCalls != 1 {
		t.Fatalf("process calls = %d, port calls = %d, connection calls = %d, file calls = %d, process file calls = %d, handle calls = %d",
			system.processCalls, system.portCalls, system.connectionCalls, system.fileCalls, system.processFileCall, system.handleCalls)
	}
}

func TestNewContainerProvidesBothServices(t *testing.T) {
	container := NewContainer()
	if container == nil || container.Processes == nil || container.Network == nil || container.Files == nil || container.Handles == nil {
		t.Fatalf("container = %#v", container)
	}
}
