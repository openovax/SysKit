package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
)

// testFilePath is a file that exists for the life of the test binary:
// file owners stats its path before scanning, and a path that does not
// exist is a usage error.
var testFilePath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "syskit-cli")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testFilePath = filepath.Join(dir, "a")
	if err := os.WriteFile(testFilePath, nil, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type fakeSystem struct {
	processes      []domain.Process
	ports          []domain.Port
	connections    []domain.Connection
	files          []domain.FileOwner
	handles        []domain.Handle
	networkUsage   []domain.ProcessNetworkUsage
	listErr        error
	getErr         error
	connectionsErr error
	portsErr       error
	fileErr        error
	processFileErr error
	handleErr      error
	onList         func(context.Context)
	onGet          func(context.Context, int32)
	onPorts        func(context.Context)
	onFindOwners   func(context.Context)
	onProcessFiles func(context.Context)
	onHandles      func(context.Context)
	terminateErr   error

	listCalls        int
	getCalls         int
	portCalls        int
	connectionCalls  int
	fileCalls        int
	processFileCalls int
	handleCalls      int
	terminateCalls   int
	terminatedPID    int32
	terminatedKind   domain.TerminationKind
	gotPID           int32
	gotFilePath      string
	gotFilePID       int32
	gotHandlePID     int32
	listCtx          context.Context
	listDeadline     time.Time
	fileDeadline     time.Time
	handleDeadline   time.Time
}

func (s *fakeSystem) ListProcesses(ctx context.Context) ([]domain.Process, error) {
	s.listCalls++
	s.listCtx = ctx
	s.listDeadline, _ = ctx.Deadline()
	if s.onList != nil {
		s.onList(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]domain.Process(nil), s.processes...), s.listErr
}

func (s *fakeSystem) GetProcess(ctx context.Context, pid int32) (*domain.Process, error) {
	s.getCalls++
	s.gotPID = pid
	if s.onGet != nil {
		s.onGet(ctx, pid)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.getErr != nil {
		return nil, s.getErr
	}
	for _, process := range s.processes {
		if process.PID == pid {
			copy := process
			return &copy, nil
		}
	}
	return nil, domain.ErrProcessNotFound
}

func (s *fakeSystem) KillProcess(context.Context, int32) error {
	return domain.ErrUnsupported
}

func (s *fakeSystem) TerminateProcess(_ context.Context, pid int32, kind domain.TerminationKind) error {
	s.terminateCalls++
	s.terminatedPID = pid
	s.terminatedKind = kind
	if s.terminateErr != nil {
		return s.terminateErr
	}
	return nil
}

func (s *fakeSystem) ListPorts(ctx context.Context) ([]domain.Port, error) {
	s.portCalls++
	if s.onPorts != nil {
		s.onPorts(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]domain.Port(nil), s.ports...), s.portsErr
}

func (s *fakeSystem) ListConnections(context.Context) ([]domain.Connection, error) {
	s.connectionCalls++
	return append([]domain.Connection(nil), s.connections...), s.connectionsErr
}

func (s *fakeSystem) FindFileOwners(ctx context.Context, path string) ([]domain.FileOwner, error) {
	s.fileCalls++
	s.gotFilePath = path
	s.fileDeadline, _ = ctx.Deadline()
	if s.onFindOwners != nil {
		s.onFindOwners(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]domain.FileOwner(nil), s.files...), s.fileErr
}

func (s *fakeSystem) FindProcessFiles(ctx context.Context, pid int32) ([]domain.FileOwner, error) {
	s.processFileCalls++
	s.gotFilePID = pid
	s.fileDeadline, _ = ctx.Deadline()
	if s.onProcessFiles != nil {
		s.onProcessFiles(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]domain.FileOwner(nil), s.files...), s.processFileErr
}

func (s *fakeSystem) ListProcessHandles(ctx context.Context, pid int32) ([]domain.Handle, error) {
	s.handleCalls++
	s.gotHandlePID = pid
	s.handleDeadline, _ = ctx.Deadline()
	if s.onHandles != nil {
		s.onHandles(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append([]domain.Handle(nil), s.handles...), s.handleErr
}

func (s *fakeSystem) ProcessNetworkUsage(context.Context) ([]domain.ProcessNetworkUsage, error) {
	return append([]domain.ProcessNetworkUsage(nil), s.networkUsage...), nil
}

func executeCommand(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	container := app.NewContainerWithSystem(&fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports:     []domain.Port{{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10}},
	})
	command := NewRootCommand(container, Options{Version: "test", Timeout: time.Second})
	var stdout, stderr bytes.Buffer
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	command.SetArgs(args)
	err := command.Execute()
	return stdout.String(), stderr.String(), err
}

func executeWithSystem(t *testing.T, system *fakeSystem, options Options, args ...string) (string, string, error) {
	t.Helper()
	return executeWithContext(t, system, options, context.Background(), args...)
}

func executeWithContext(t *testing.T, system *fakeSystem, options Options, ctx context.Context, args ...string) (string, string, error) {
	t.Helper()
	command := NewRootCommand(app.NewContainerWithSystem(system), options)
	var stdout, stderr bytes.Buffer
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	command.SetArgs(args)
	err := command.ExecuteContext(ctx)
	return stdout.String(), stderr.String(), err
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func requireContains(t *testing.T, output string, values ...string) {
	t.Helper()
	for _, value := range values {
		if !strings.Contains(output, value) {
			t.Errorf("output %q does not contain %q", output, value)
		}
	}
}

func requireFields(t *testing.T, line string, want []string) {
	t.Helper()
	if got := strings.Fields(line); !slices.Equal(got, want) {
		t.Fatalf("fields = %#v, want %#v (line %q)", got, want, line)
	}
}

func TestVersionJSON(t *testing.T) {
	stdout, _, err := executeCommand(t, "version", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var info versionInfo
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		t.Fatal(err)
	}
	if info.Version != "test" || info.OS == "" || info.Arch == "" {
		t.Fatalf("info = %#v", info)
	}
}

func TestProcessListJSONUsesResultEnvelope(t *testing.T) {
	stdout, _, err := executeCommand(t, "process", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var result domain.Result[[]domain.Process]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Data) != 1 || result.Data[0].PID != 10 {
		t.Fatalf("result = %#v", result)
	}
}

func TestPortListFiltersAndAssociatesProcess(t *testing.T) {
	stdout, _, err := executeCommand(t, "port", "list", "--protocol", "tcp", "--port", "8080", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var result domain.Result[[]domain.Port]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].Process != "server" {
		t.Fatalf("result = %#v", result)
	}
}

func TestInvalidArgumentsFailWithoutJSONOnStdout(t *testing.T) {
	stdout, _, err := executeCommand(t, "process", "info", "0")
	if err == nil {
		t.Fatal("expected invalid PID error")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestRootCommandContract(t *testing.T) {
	command := NewRootCommand(app.NewContainerWithSystem(&fakeSystem{}), Options{})
	if command.Name() != "syskit" {
		t.Fatalf("name = %q, want syskit", command.Name())
	}
	if !command.SilenceErrors || !command.SilenceUsage {
		t.Fatalf("silence errors = %v, silence usage = %v", command.SilenceErrors, command.SilenceUsage)
	}
}

func TestGlobalFlagsWorkBeforeAndAfterSubcommands(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "json before process", args: []string{"--json", "process", "list"}},
		{name: "json after list", args: []string{"process", "list", "--json"}},
		{name: "json between commands", args: []string{"process", "--json", "list"}},
		{name: "timeout before commands", args: []string{"--timeout", "2s", "process", "list", "--json"}},
		{name: "timeout after list", args: []string{"process", "list", "--timeout", "2s", "--json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test", Timeout: time.Second}, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q", stderr)
			}
			var result domain.Result[[]domain.Process]
			if err := json.Unmarshal([]byte(stdout), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Data) != 1 || result.Data[0].PID != 10 {
				t.Fatalf("result = %#v", result)
			}
			if strings.Contains(strings.Join(tt.args, " "), "2s") {
				remaining := time.Until(system.listDeadline)
				if remaining <= time.Second || remaining > 2*time.Second {
					t.Fatalf("timeout remaining = %v, want between 1s and 2s", remaining)
				}
			}
		})
	}
}

func TestZeroOptionsTimeoutDefaultsToTenSeconds(t *testing.T) {
	system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
	_, _, err := executeWithSystem(t, system, Options{}, "process", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(system.listDeadline)
	if remaining <= 9*time.Second || remaining > 10*time.Second {
		t.Fatalf("timeout remaining = %v, want between 9s and 10s", remaining)
	}
}

func TestNonPositiveTimeoutIsRejected(t *testing.T) {
	for _, timeout := range []string{"0s", "-1s"} {
		t.Run(timeout, func(t *testing.T) {
			stdout, stderr, err := executeCommand(t, "version", "--timeout", timeout)
			if err == nil {
				t.Fatal("expected non-positive timeout error")
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestVersionTableAndDefaultVersion(t *testing.T) {
	stdout, stderr, err := executeWithSystem(t, &fakeSystem{}, Options{}, "version")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	requireContains(t, stdout, "VERSION", "GO", "OS", "ARCH", "dev", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

func TestVersionJSONContainsRuntimeMetadata(t *testing.T) {
	stdout, _, err := executeCommand(t, "version", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var info versionInfo
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		t.Fatal(err)
	}
	if info.Version != "test" || info.Go != runtime.Version() || info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("info = %#v", info)
	}
}

func TestVersionRejectsArguments(t *testing.T) {
	stdout, _, err := executeCommand(t, "version", "extra")
	if err == nil || stdout != "" {
		t.Fatalf("stdout = %q, error = %v", stdout, err)
	}
}

func TestProcessListRejectsArguments(t *testing.T) {
	stdout, _, err := executeCommand(t, "process", "list", "extra")
	if err == nil || stdout != "" {
		t.Fatalf("stdout = %q, error = %v", stdout, err)
	}
}

func TestProcessListTableColumns(t *testing.T) {
	system := &fakeSystem{processes: []domain.Process{{
		PID: 10, PPID: 1, Name: "server", CPUPercent: 12.5, MemoryRSS: 2048,
		MemoryPercent: 6.25, Username: "alice", Status: "running",
	}}}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "list")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	requireContains(t, stdout,
		"PID", "PPID", "NAME", "CPU%", "RSS_BYTES", "MEMORY%", "USERNAME", "STATUS",
		"10", "1", "server", "12.50", "2048", "6.25", "alice", "running",
	)
}

func TestProcessSearchExcludesTheInvocationItself(t *testing.T) {
	own := int32(os.Getpid())
	system := &fakeSystem{processes: []domain.Process{
		{PID: own, Name: "syskit", Cmdline: "syskit process search needle"},
		{PID: 4242, Name: "needle-worker"},
	}}
	for _, args := range [][]string{
		{"process", "search", "needle"},
		{"process", "list", "--name", "needle"},
	} {
		t.Run(args[1], func(t *testing.T) {
			stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err != nil {
				t.Fatal(err)
			}
			requireContains(t, stdout, "needle-worker")
			ownPID := fmt.Sprint(own)
			for _, line := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
				if fields := strings.Fields(line); len(fields) > 0 && fields[0] == ownPID {
					t.Fatalf("the search listed itself: %q", line)
				}
			}
		})
	}
}

func TestProcessListWithoutTextKeepsTheInvocation(t *testing.T) {
	own := int32(os.Getpid())
	system := &fakeSystem{processes: []domain.Process{
		{PID: own, Name: "syskit"},
		{PID: 4242, Name: "worker"},
	}}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "list")
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, stdout, "syskit", "worker")
}

func TestProcessInfoTableRendersAllPublicFields(t *testing.T) {
	system := &fakeSystem{processes: []domain.Process{{
		PID: 10, PPID: 1, Name: "server", Executable: "/usr/bin/server", Cmdline: "server --flag",
		Username: "alice", CPUPercent: 12.5, MemoryRSS: 2048, MemoryPercent: 6.25, Threads: 7,
		StartTime: time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC), Status: "running", CPUTimeSeconds: 12.75,
	}}}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "info", "10")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	requireContains(t, stdout,
		"PID", "PPID", "Name", "Executable", "Cmdline", "Username", "CPU%", "RSS bytes", "Memory%", "Threads", "Start time", "Status", "CPU time seconds",
		"10", "1", "server", "/usr/bin/server", "server --flag", "alice", "12.50", "2048", "6.25", "7", "2026-01-02T03:04:05Z", "running", "12.75",
	)
	if system.gotPID != 10 {
		t.Fatalf("PID = %d, want 10", system.gotPID)
	}
}

func TestProcessInfoJSONUsesResultEnvelope(t *testing.T) {
	stdout, _, err := executeCommand(t, "process", "info", "10", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var result domain.Result[*domain.Process]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Complete || result.Data == nil || result.Data.PID != 10 || result.Data.Name != "server" {
		t.Fatalf("result = %#v", result)
	}
}

func TestProcessInfoPartialNilData(t *testing.T) {
	for _, jsonMode := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", jsonMode), func(t *testing.T) {
			system := &fakeSystem{getErr: fmt.Errorf("%w: details unavailable", domain.ErrPartialResult)}
			args := []string{"process", "info", "10"}
			if jsonMode {
				args = append(args, "--json")
			}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := stderr, "warning: partial result: details unavailable\n"; got != want {
				t.Fatalf("stderr = %q, want %q", got, want)
			}
			if jsonMode {
				if !strings.Contains(stdout, `"data": null`) {
					t.Fatalf("stdout = %q, want data:null envelope", stdout)
				}
				var result domain.Result[*domain.Process]
				if err := json.Unmarshal([]byte(stdout), &result); err != nil {
					t.Fatal(err)
				}
				if result.Data != nil || result.Complete || result.CollectedAt.IsZero() || result.Source == "" ||
					len(result.Warnings) != 1 || result.Warnings[0] != "partial result: details unavailable" {
					t.Fatalf("result = %#v", result)
				}
				return
			}
			if strings.Count(stdout, "\n") != 1 {
				t.Fatalf("stdout = %q, want header without detail rows", stdout)
			}
			requireContains(t, stdout, "FIELD", "VALUE")
		})
	}
}

func TestProcessInfoRejectsInvalidPIDs(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing"},
		{name: "zero", args: []string{"0"}},
		{name: "negative", args: []string{"-1"}},
		{name: "not a number", args: []string{"abc"}},
		{name: "int32 overflow", args: []string{"2147483648"}},
		{name: "too many", args: []string{"10", "20"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
			args := append([]string{"process", "info"}, tt.args...)
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err == nil {
				t.Fatal("expected invalid PID error")
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
			if system.getCalls != 0 {
				t.Fatalf("GetProcess calls = %d, want 0", system.getCalls)
			}
		})
	}
}

func TestProcessInfoMissingProcessPropagates(t *testing.T) {
	stdout, stderr, err := executeCommand(t, "process", "info", "99")
	if !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("error = %v, want ErrProcessNotFound", err)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
	}
}

func TestServiceErrorsPropagateWithoutCobraOutput(t *testing.T) {
	serviceErr := errors.New("scan failed")
	tests := []struct {
		name   string
		system *fakeSystem
		args   []string
	}{
		{name: "process list", system: &fakeSystem{listErr: serviceErr}, args: []string{"process", "list", "--json"}},
		{name: "process info", system: &fakeSystem{getErr: serviceErr}, args: []string{"process", "info", "10", "--json"}},
		{name: "port list", system: &fakeSystem{portsErr: serviceErr}, args: []string{"port", "list", "--json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, err := executeWithSystem(t, tt.system, Options{Version: "test"}, tt.args...)
			if !errors.Is(err, serviceErr) {
				t.Fatalf("error = %v, want %v", err, serviceErr)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestPortListRejectsArguments(t *testing.T) {
	stdout, _, err := executeCommand(t, "port", "list", "extra")
	if err == nil || stdout != "" {
		t.Fatalf("stdout = %q, error = %v", stdout, err)
	}
}

func TestPortListValidatesProtocolAndPort(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "protocol", args: []string{"--protocol", "sctp"}},
		{name: "port above range", args: []string{"--port", "65536"}},
		{name: "negative port", args: []string{"--port", "-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{}
			args := append([]string{"port", "list"}, tt.args...)
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err == nil {
				t.Fatal("expected invalid port filter error")
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
			if system.portCalls != 0 {
				t.Fatalf("ListPorts calls = %d, want 0", system.portCalls)
			}
		})
	}
}

func TestPortListAppliesProtocolAndPortFilters(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}, {PID: 20, Name: "dns"}, {PID: 30, Name: "zero"}},
		ports: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10},
			{Protocol: "udp", LocalAddr: "127.0.0.1", LocalPort: 53, PID: 20},
			{Protocol: "tcp", LocalAddr: "0.0.0.0", LocalPort: 0, PID: 30},
		},
	}
	tests := []struct {
		name         string
		args         []string
		wantCount    int
		wantProtocol string
		wantPort     uint32
		wantProcess  string
	}{
		{name: "protocol and port", args: []string{"--protocol", "udp", "--port", "53"}, wantCount: 1, wantProtocol: "udp", wantPort: 53, wantProcess: "dns"},
		{name: "explicit zero port", args: []string{"--port", "0"}, wantCount: 1, wantProtocol: "tcp", wantPort: 0, wantProcess: "zero"},
		{name: "all protocols", args: []string{"--protocol", "all", "--port", "8080"}, wantCount: 1, wantProtocol: "tcp", wantPort: 8080, wantProcess: "server"},
		{name: "maximum accepted port", args: []string{"--port", "65535"}, wantCount: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"port", "list"}, tt.args...)
			args = append(args, "--json")
			stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err != nil {
				t.Fatal(err)
			}
			var result domain.Result[[]domain.Port]
			if err := json.Unmarshal([]byte(stdout), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Data) != tt.wantCount {
				t.Fatalf("ports = %#v, want count %d", result.Data, tt.wantCount)
			}
			if tt.wantCount == 1 {
				port := result.Data[0]
				if port.Protocol != tt.wantProtocol || port.LocalPort != tt.wantPort || port.Process != tt.wantProcess {
					t.Fatalf("port = %#v", port)
				}
			}
		})
	}
}

func TestPortListTableColumnsAndIPv6Endpoint(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports: []domain.Port{{
			Protocol: "tcp", LocalAddr: "::1", LocalPort: 8080, State: "LISTEN", PID: 10,
		}},
	}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "list")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	requireContains(t, stdout, "PROTOCOL", "LOCAL ENDPOINT", "PID", "PROCESS", "STATE", "tcp", "[::1]:8080", "10", "server", "LISTEN")
}

func TestPortQueryWithoutAListenerIsNotFound(t *testing.T) {
	for _, jsonMode := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", jsonMode), func(t *testing.T) {
			system := &fakeSystem{
				processes: []domain.Process{{PID: 10, Name: "server"}},
				ports: []domain.Port{
					{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10},
				},
			}
			args := []string{"port", "54321"}
			if jsonMode {
				args = append(args, "--json")
			}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err == nil {
				t.Fatal("want an error for a port nothing listens on")
			}
			if !strings.Contains(err.Error(), "no process holds port 54321") {
				t.Fatalf("error = %q, want it to name the port", err)
			}
			if code := ExitCode(err); code != 5 {
				t.Fatalf("exit code = %d, want 5", code)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q; want no table", stdout, stderr)
			}
			if system.portCalls != 1 {
				t.Fatalf("ListPorts calls = %d, want 1", system.portCalls)
			}
		})
	}
}

func TestPortQueryRefusesToSayNoListenerWhenTheScanWasIncomplete(t *testing.T) {
	// The port table was partially readable: the socket being asked about
	// may be one of the rows that were lost, so an empty answer is a failed
	// collection, not "nobody holds it".
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports:     []domain.Port{{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10}},
		portsErr:  fmt.Errorf("%w: listening socket table truncated", domain.ErrPartialResult),
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "54321")
	if err == nil {
		t.Fatal("an incomplete scan answered a port query with nothing")
	}
	if code := ExitCode(err); code != 6 {
		t.Fatalf("exit code = %d, want 6, not the not-found code", code)
	}
	if !strings.Contains(err.Error(), "not conclusive") {
		t.Fatalf("error = %q, want it to explain the empty answer", err)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want no table", stdout)
	}
}

func TestPortQueryKeepsAFilteredListEmptyWithoutAnError(t *testing.T) {
	system := &fakeSystem{ports: []domain.Port{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10},
	}}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "list", "--port", "54321")
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, stdout, "PROTOCOL", "LOCAL ENDPOINT", "PID", "PROCESS", "STATE")
}

func TestPartialWarningsGoToStderrInBothModes(t *testing.T) {
	for _, jsonMode := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", jsonMode), func(t *testing.T) {
			system := &fakeSystem{
				processes: []domain.Process{{PID: 10, Name: "server"}},
				listErr:   fmt.Errorf("%w: details unavailable", domain.ErrPartialResult),
			}
			args := []string{"process", "list"}
			if jsonMode {
				args = append(args, "--json")
			}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, args...)
			if err != nil {
				t.Fatal(err)
			}
			if stderr != "warning: partial result: details unavailable\n" {
				t.Fatalf("stderr = %q", stderr)
			}
			requireContains(t, stdout, "server")
			if jsonMode {
				var result domain.Result[[]domain.Process]
				if err := json.Unmarshal([]byte(stdout), &result); err != nil {
					t.Fatal(err)
				}
				if result.Complete || len(result.Data) != 1 || len(result.Warnings) != 1 {
					t.Fatalf("result = %#v", result)
				}
			}
		})
	}
}

func TestWriteWarningsPrefixesEveryWarning(t *testing.T) {
	var stderr bytes.Buffer
	writeWarnings(&stderr, []string{"first warning", "second warning"})
	if got, want := stderr.String(), "warning: first warning\nwarning: second warning\n"; got != want {
		t.Fatalf("stderr = %q, want %q", got, want)
	}
}

func TestCanceledContextReachesCommands(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, args := range [][]string{{"process", "list"}, {"port", "list"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
			stdout, stderr, err := executeWithContext(t, system, Options{Version: "test"}, ctx, args...)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestCommandTimeoutReachesServiceCalls(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		setHook func(*fakeSystem)
	}{
		{
			name: "process list",
			args: []string{"process", "list", "--timeout", "20ms"},
			setHook: func(system *fakeSystem) {
				system.onList = func(ctx context.Context) {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
			},
		},
		{
			name: "port list",
			args: []string{"port", "list", "--timeout", "20ms"},
			setHook: func(system *fakeSystem) {
				system.onPorts = func(ctx context.Context) {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
			tt.setHook(system)
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test", Timeout: time.Second}, tt.args...)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("error = %v, want context.DeadlineExceeded", err)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestFileOwnersJSONAndWarnings(t *testing.T) {
	system := &fakeSystem{
		files:     []domain.FileOwner{{PID: 9, Path: "/tmp/a", FD: "3"}},
		fileErr:   domain.ErrPartialResult,
		processes: []domain.Process{{PID: 9, Name: "demo"}},
	}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test", Timeout: time.Second}, "--json", "file", "owners", testFilePath)
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, stdout, `"complete": false`, `"process": "demo"`)
	requireContains(t, stderr, "partial result")
	if system.fileCalls != 1 || system.gotFilePath != testFilePath {
		t.Fatalf("file calls = %d, path = %q", system.fileCalls, system.gotFilePath)
	}
	var result domain.Result[[]domain.FileOwner]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || len(result.Warnings) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestFileListTableColumnsAndSorting(t *testing.T) {
	system := &fakeSystem{
		files: []domain.FileOwner{
			{PID: 9, Path: "/b", FD: "2", Access: "write"},
			{PID: 9, Path: "/a", FD: "10", Access: "read"},
			{PID: 9, Path: "/a", FD: "9", Access: "read-write"},
		},
		processes: []domain.Process{{PID: 9, Name: "nine"}},
	}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "file", "list", "9")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines = %#v", lines)
	}
	requireFields(t, lines[0], []string{"PID", "PROCESS", "PATH", "FD", "ACCESS"})
	checkRow := func(line, path, fd, access string) {
		t.Helper()
		requireFields(t, line, []string{"9", "nine", path, fd, access})
	}
	checkRow(lines[1], "/a", "9", "read-write")
	checkRow(lines[2], "/a", "10", "read")
	checkRow(lines[3], "/b", "2", "write")
	if system.processFileCalls != 1 || system.gotFilePID != 9 {
		t.Fatalf("process file calls = %d, PID = %d", system.processFileCalls, system.gotFilePID)
	}
}

func TestHandleListTableColumnsAndSorting(t *testing.T) {
	system := &fakeSystem{
		handles: []domain.Handle{
			{PID: 9, Type: "Event", HandleID: "20", Name: "b"},
			{PID: 9, Type: "File", HandleID: "10", Name: "z"},
			{PID: 1, Type: "File", HandleID: "1", Name: "a"},
			{PID: 9, Type: "File", HandleID: "30"},
		},
		processes: []domain.Process{{PID: 1, Name: "one"}, {PID: 9, Name: "nine"}},
	}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "handle", "list", "9")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("lines = %#v", lines)
	}
	requireFields(t, lines[0], []string{"PID", "PROCESS", "TYPE", "ID", "NAME"})
	requireFields(t, lines[1], []string{"1", "one", "File", "1", "a"})
	requireFields(t, lines[2], []string{"9", "nine", "File", "10", "z"})
	requireFields(t, lines[3], []string{"9", "nine", "Event", "20", "b"})
	requireFields(t, lines[4], []string{"9", "nine", "File", "30"})
	if system.handleCalls != 1 || system.gotHandlePID != 9 {
		t.Fatalf("handle calls = %d, PID = %d", system.handleCalls, system.gotHandlePID)
	}
}

func TestResourceCommandsValidateArgumentsWithoutProviderCalls(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "owners missing", args: []string{"file", "owners"}},
		{name: "owners extra", args: []string{"file", "owners", "/tmp/a", "/tmp/b"}},
		{name: "owners blank", args: []string{"file", "owners", "  \t "}},
		{name: "file list missing", args: []string{"file", "list"}},
		{name: "file list extra", args: []string{"file", "list", "9", "10"}},
		{name: "file list not a number", args: []string{"file", "list", "abc"}},
		{name: "file list zero", args: []string{"file", "list", "0"}},
		{name: "file list negative", args: []string{"file", "list", "--", "-1"}},
		{name: "file list overflow", args: []string{"file", "list", "2147483648"}},
		{name: "handle list missing", args: []string{"handle", "list"}},
		{name: "handle list extra", args: []string{"handle", "list", "9", "10"}},
		{name: "handle list not a number", args: []string{"handle", "list", "abc"}},
		{name: "handle list zero", args: []string{"handle", "list", "0"}},
		{name: "handle list negative", args: []string{"handle", "list", "--", "-1"}},
		{name: "handle list overflow", args: []string{"handle", "list", "2147483648"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 9, Name: "nine"}}}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, tt.args...)
			if err == nil {
				t.Fatal("expected argument error")
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
			if system.fileCalls != 0 || system.processFileCalls != 0 || system.handleCalls != 0 {
				t.Fatalf("provider calls = %d/%d/%d, want 0", system.fileCalls, system.processFileCalls, system.handleCalls)
			}
		})
	}
}

func TestParseResourcePIDRejectsNonPositiveAndOutOfRange(t *testing.T) {
	for _, value := range []string{"abc", "0", "-1", "2147483648"} {
		t.Run(value, func(t *testing.T) {
			pid, err := parseResourcePID(value)
			if err == nil || pid != 0 {
				t.Fatalf("parseResourcePID(%q) = %d, %v; want error and 0", value, pid, err)
			}
			if !strings.Contains(err.Error(), "invalid PID") {
				t.Fatalf("error = %q, want invalid PID", err)
			}
		})
	}
	if pid, err := parseResourcePID("9"); err != nil || pid != 9 {
		t.Fatalf("parseResourcePID(9) = %d, %v", pid, err)
	}
}

// The path is validated and scanned as the same trimmed value: scanning the
// padded text found nothing, because no process holds "  /etc/hosts  ".
func TestFileOwnersTrimsThePathAndWritesEmptyJSON(t *testing.T) {
	system := &fakeSystem{}
	path := "  " + testFilePath + "  "
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "file", "owners", path, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q", stderr)
	}
	if system.gotFilePath != strings.TrimSpace(path) {
		t.Fatalf("path = %q, want %q", system.gotFilePath, strings.TrimSpace(path))
	}
	if !strings.Contains(stdout, `"data": []`) {
		t.Fatalf("stdout = %q, want empty data array", stdout)
	}
	var result domain.Result[[]domain.FileOwner]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data == nil || len(result.Data) != 0 || !result.Complete {
		t.Fatalf("result = %#v", result)
	}
}

func TestFileOwnersRejectsAPathThatDoesNotExist(t *testing.T) {
	system := &fakeSystem{}
	path := filepath.Join(t.TempDir(), "not-there.yaml")
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "file", "owners", path)
	if err == nil {
		t.Fatal("want an error for a path that does not exist")
	}
	if !strings.Contains(err.Error(), "path does not exist") || !strings.Contains(err.Error(), path) {
		t.Fatalf("error = %q, want it to name the missing path", err)
	}
	if code := ExitCode(err); code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if system.fileCalls != 0 {
		t.Fatalf("file scan ran %d times for a missing path", system.fileCalls)
	}
	if stdout != "" || stderr != "" {
		t.Fatalf("stdout = %q, stderr = %q; want no table", stdout, stderr)
	}
}

func TestEmptyResourceTablesPrintOnlyHeaders(t *testing.T) {
	tests := []struct {
		args   []string
		header []string
	}{
		{args: []string{"file", "list", "9"}, header: []string{"PID", "PROCESS", "PATH", "FD", "ACCESS"}},
		{args: []string{"handle", "list", "9"}, header: []string{"PID", "PROCESS", "TYPE", "ID", "NAME"}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 9, Name: "nine"}}}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q", stderr)
			}
			if strings.Count(stdout, "\n") != 1 {
				t.Fatalf("stdout = %q, want one header line", stdout)
			}
			requireFields(t, strings.TrimSuffix(stdout, "\n"), tt.header)
		})
	}
}

func TestResourceGlobalFlagsWorkBeforeAndAfterSubcommands(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "json before file", args: []string{"--json", "file", "owners", testFilePath}},
		{name: "json after file owners", args: []string{"file", "owners", testFilePath, "--json"}},
		{name: "json between file commands", args: []string{"file", "--json", "owners", testFilePath}},
		{name: "timeout before file", args: []string{"--timeout", "2s", "file", "owners", testFilePath, "--json"}},
		{name: "timeout between file commands", args: []string{"file", "--timeout", "2s", "owners", testFilePath, "--json"}},
		{name: "timeout after file", args: []string{"file", "owners", testFilePath, "--timeout", "2s", "--json"}},
		{name: "json before handle", args: []string{"--json", "handle", "list", "9"}},
		{name: "timeout after handle", args: []string{"handle", "list", "9", "--timeout", "2s", "--json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{
				files:     []domain.FileOwner{{PID: 9, Path: "/tmp/a", FD: "3"}},
				handles:   []domain.Handle{{PID: 9, Type: "File", HandleID: "4", Name: "a"}},
				processes: []domain.Process{{PID: 9, Name: "nine"}},
			}
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test", Timeout: time.Second}, tt.args...)
			if err != nil {
				t.Fatal(err)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q", stderr)
			}
			if strings.Contains(strings.Join(tt.args, " "), "handle") {
				var result domain.Result[[]domain.Handle]
				if err := json.Unmarshal([]byte(stdout), &result); err != nil {
					t.Fatal(err)
				}
				if !result.Complete || len(result.Data) != 1 || result.Data[0].Process != "nine" {
					t.Fatalf("result = %#v", result)
				}
			} else {
				var result domain.Result[[]domain.FileOwner]
				if err := json.Unmarshal([]byte(stdout), &result); err != nil {
					t.Fatal(err)
				}
				if !result.Complete || len(result.Data) != 1 || result.Data[0].Process != "nine" {
					t.Fatalf("result = %#v", result)
				}
			}
			if strings.Contains(strings.Join(tt.args, " "), "2s") {
				var deadline time.Time
				if strings.Contains(strings.Join(tt.args, " "), "handle") {
					deadline = system.handleDeadline
				} else {
					deadline = system.fileDeadline
				}
				// The deadline is measured against a 2s flag; work done before
				// the provider call (the path check) may shave microseconds, so
				// only the window itself is asserted, not a 1s floor.
				remaining := time.Until(deadline)
				if remaining <= 0 || remaining > 2*time.Second {
					t.Fatalf("timeout remaining = %v, want within (0, 2s]", remaining)
				}
			}
		})
	}
}

func TestResourceCommandTimeoutReachesProviders(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		setup func(*fakeSystem)
	}{
		{
			name: "file owners",
			args: []string{"file", "owners", testFilePath, "--timeout", "20ms"},
			setup: func(system *fakeSystem) {
				system.onFindOwners = func(ctx context.Context) {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
			},
		},
		{
			name: "handle list",
			args: []string{"handle", "list", "9", "--timeout", "20ms"},
			setup: func(system *fakeSystem) {
				system.onHandles = func(ctx context.Context) {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{processes: []domain.Process{{PID: 9, Name: "nine"}}}
			tt.setup(system)
			stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test", Timeout: time.Second}, tt.args...)
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("error = %v, want context.DeadlineExceeded", err)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestExitCode(t *testing.T) {
	collection := errors.New("scan failed")
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", want: 0},
		{name: "permission", err: fmt.Errorf("wrapped: %w", domain.ErrPermissionDenied), want: 2},
		{name: "unsupported", err: fmt.Errorf("wrapped: %w", domain.ErrUnsupported), want: 3},
		{name: "canceled", err: context.Canceled, want: 4},
		{name: "deadline", err: fmt.Errorf("wrapped: %w", context.DeadlineExceeded), want: 4},
		{name: "process not found", err: fmt.Errorf("wrapped: %w", domain.ErrProcessNotFound), want: 5},
		{name: "port not found", err: fmt.Errorf("wrapped: %w", errNoListener), want: 5},
		{name: "other", err: collection, want: 1},
		{name: "collection", err: newCollectionError(collection), want: 6},
		{name: "collection sentinel", err: newCollectionError(fmt.Errorf("scan: %w", domain.ErrPermissionDenied)), want: 2},
		{name: "collection deadline", err: newCollectionError(context.DeadlineExceeded), want: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExitCode(tt.err); got != tt.want {
				t.Fatalf("ExitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestCollectionErrorPreservesCauseAndText(t *testing.T) {
	original := fmt.Errorf("scan failed: %w", domain.ErrPermissionDenied)
	wrapped := newCollectionError(original)
	if wrapped.Error() != original.Error() {
		t.Fatalf("error text = %q, want %q", wrapped.Error(), original.Error())
	}
	if !errors.Is(wrapped, domain.ErrPermissionDenied) {
		t.Fatalf("wrapped error lost sentinel: %v", wrapped)
	}
}

func TestResourceCommandErrorsMapThroughExitCode(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name   string
		system *fakeSystem
		ctx    context.Context
		args   []string
		want   int
	}{
		{name: "permission", system: &fakeSystem{fileErr: domain.ErrPermissionDenied}, args: []string{"file", "owners", testFilePath}, want: 2},
		{name: "unsupported", system: &fakeSystem{handleErr: domain.ErrUnsupported}, args: []string{"handle", "list", "9"}, want: 3},
		{name: "canceled", system: &fakeSystem{}, ctx: ctx, args: []string{"file", "owners", testFilePath}, want: 4},
		{name: "process not found", system: &fakeSystem{fileErr: domain.ErrProcessNotFound}, args: []string{"file", "owners", testFilePath}, want: 5},
		{name: "other collection", system: &fakeSystem{fileErr: errors.New("scan failed")}, args: []string{"file", "owners", testFilePath}, want: 6},
		{name: "argument", system: &fakeSystem{}, args: []string{"file", "list", "abc"}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := tt.ctx
			if base == nil {
				base = context.Background()
			}
			stdout, stderr, err := executeWithContext(t, tt.system, Options{Version: "test"}, base, tt.args...)
			if err == nil {
				t.Fatal("expected command error")
			}
			if got := ExitCode(err); got != tt.want {
				t.Fatalf("ExitCode(%v) = %d, want %d", err, got, tt.want)
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("stdout = %q, stderr = %q", stdout, stderr)
			}
		})
	}
}

func TestFormatEndpoint(t *testing.T) {
	tests := []struct {
		address string
		port    uint32
		want    string
	}{
		{address: "127.0.0.1", port: 8080, want: "127.0.0.1:8080"},
		{address: "::1", port: 8080, want: "[::1]:8080"},
		{address: "::", port: 80, want: "[::]:80"},
		{address: "0.0.0.0", port: 80, want: "0.0.0.0:80"},
		{address: "", port: 8080, want: ":8080"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if got := formatEndpoint(tt.address, tt.port); got != tt.want {
				t.Fatalf("endpoint = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWriteJSONReturnsWriterError(t *testing.T) {
	writeErr := errors.New("write failed")
	if err := writeJSON(failingWriter{err: writeErr}, map[string]string{"key": "value"}); !errors.Is(err, writeErr) {
		t.Fatalf("error = %v, want %v", err, writeErr)
	}
}

func TestResourceCommandOutputErrorsRemainExitOne(t *testing.T) {
	writeErr := errors.New("write failed")
	tests := []struct {
		name string
		args []string
	}{
		{name: "file list", args: []string{"file", "list", "9", "--json"}},
		{name: "handle list", args: []string{"handle", "list", "9", "--json"}},
		{name: "file owners", args: []string{"file", "owners", testFilePath, "--json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &fakeSystem{
				files:     []domain.FileOwner{{PID: 9, Path: "/tmp/a", FD: "3"}},
				handles:   []domain.Handle{{PID: 9, Type: "File", HandleID: "3", Name: "a"}},
				processes: []domain.Process{{PID: 9, Name: "nine"}},
			}
			command := NewRootCommand(app.NewContainerWithSystem(system), Options{Version: "test", Timeout: time.Second})
			command.SetOut(failingWriter{err: writeErr})
			command.SetErr(&bytes.Buffer{})
			command.SetArgs(tt.args)
			err := command.Execute()
			if !errors.Is(err, writeErr) {
				t.Fatalf("error = %v, want %v", err, writeErr)
			}
			if code := ExitCode(err); code != 1 {
				t.Fatalf("exit code = %d, want 1", code)
			}
		})
	}
}

func TestWriteResultReturnsOutputErrors(t *testing.T) {
	writeErr := errors.New("write failed")
	t.Run("json writer", func(t *testing.T) {
		command := &cobra.Command{}
		command.Flags().Bool("json", true, "")
		command.SetOut(failingWriter{err: writeErr})
		err := writeResult(command, domain.Result[string]{Data: "value"}, func(io.Writer, string) error {
			return errors.New("renderer must not run in JSON mode")
		})
		if !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want %v", err, writeErr)
		}
	})
	t.Run("table writer", func(t *testing.T) {
		command := &cobra.Command{}
		command.Flags().Bool("json", false, "")
		command.SetOut(failingWriter{err: writeErr})
		err := writeResult(command, domain.Result[string]{Data: "value"}, func(w io.Writer, value string) error {
			_, err := io.WriteString(w, value)
			return err
		})
		if !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want %v", err, writeErr)
		}
	})
	t.Run("renderer", func(t *testing.T) {
		command := &cobra.Command{}
		command.Flags().Bool("json", false, "")
		var stdout bytes.Buffer
		command.SetOut(&stdout)
		err := writeResult(command, domain.Result[string]{}, func(io.Writer, string) error {
			return writeErr
		})
		if !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want %v", err, writeErr)
		}
	})
	t.Run("warning writer", func(t *testing.T) {
		command := &cobra.Command{}
		command.Flags().Bool("json", false, "")
		var stdout bytes.Buffer
		command.SetOut(&stdout)
		command.SetErr(failingWriter{err: writeErr})
		err := writeResult(command, domain.Result[string]{Data: "value", Warnings: []string{"partial result"}}, func(w io.Writer, value string) error {
			_, err := io.WriteString(w, value)
			return err
		})
		if !errors.Is(err, writeErr) {
			t.Fatalf("error = %v, want %v", err, writeErr)
		}
	})
}

func TestProcessTableShowsUnknownForWithheldMetrics(t *testing.T) {
	process := domain.Process{
		PID: 1, Name: "launchd", Username: "root", Status: "sleep",
		MetricsUnknown: true,
	}
	var list bytes.Buffer
	if err := renderProcessList(&list, []domain.Process{process}); err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(list.String()), "\n")
	if len(rows) < 2 {
		t.Fatalf("list = %q, want a header and a row", list.String())
	}
	fields := strings.Fields(rows[1])
	if len(fields) < 8 {
		t.Fatalf("row = %q, want every column", rows[1])
	}
	// CPU%, RSS_BYTES and MEMORY% are the counters the platform withheld.
	for _, index := range []int{3, 4, 5} {
		if fields[index] != "unknown" {
			t.Errorf("column %d = %q, want unknown: %q", index, fields[index], rows[1])
		}
	}

	var info bytes.Buffer
	if err := renderProcessInfo(&info, &process); err != nil {
		t.Fatal(err)
	}
	// CPU%, RSS, memory%, threads, CPU time and the start time the platform
	// withheld: a zero time is reported as unknown, not as year 1.
	if got := strings.Count(info.String(), "unknown"); got != 6 {
		t.Errorf("info has %d unknown fields, want 6:\n%s", got, info.String())
	}
}

func TestAMistypedGroupCommandIsAnError(t *testing.T) {
	// A group with nothing to do answers a typo with an error, not with
	// its help page and exit 0, which a script would read as the command
	// having run.
	for _, group := range []string{"process", "network", "file", "handle"} {
		stdout, _, err := executeCommand(t, group, "bogus")
		if err == nil {
			t.Errorf("syskit %s bogus succeeded: %q", group, stdout)
			continue
		}
		if !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("syskit %s bogus: %v", group, err)
		}
	}
	// The bare group still explains itself, and still exits zero.
	for _, group := range []string{"process", "network", "file", "handle"} {
		stdout, _, err := executeCommand(t, group)
		if err != nil {
			t.Errorf("syskit %s: %v", group, err)
		}
		if !strings.Contains(stdout, group) {
			t.Errorf("syskit %s prints no help: %q", group, stdout)
		}
	}
}

// A collection that fails exits 6, whichever list was asked for: a script
// reads that code as "the scan failed", and must not see it as the usage
// error that exits 1.
func TestListCommandsReportAFailedCollectionAsExitSix(t *testing.T) {
	serviceErr := errors.New("scan failed")
	cases := []struct {
		name   string
		system *fakeSystem
		args   []string
	}{
		{"process list", &fakeSystem{listErr: serviceErr}, []string{"process", "list"}},
		{"process search", &fakeSystem{listErr: serviceErr}, []string{"process", "search", "node"}},
		{"process info", &fakeSystem{getErr: serviceErr, processes: []domain.Process{{PID: 10}}}, []string{"process", "info", "10"}},
		{"port list", &fakeSystem{portsErr: serviceErr}, []string{"port", "list"}},
		{"connections", &fakeSystem{connectionsErr: serviceErr}, []string{"network", "connections"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := executeWithSystem(t, tt.system, Options{Version: "test"}, tt.args...)
			if err == nil {
				t.Fatal("want the failed collection reported")
			}
			if code := ExitCode(err); code != 6 {
				t.Fatalf("exit code = %d, want 6: %v", code, err)
			}
		})
	}
}
