package cli

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

// The M5 commands: CSV output, the summaries, the environment check and
// the two ways to ask about a port.

func TestCSVOutputHasAHeaderAndTheRowsOfTheTable(t *testing.T) {
	stdout, stderr, err := executeCommand(t, "process", "list", "--csv")
	if err != nil {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}
	records, err := csv.NewReader(strings.NewReader(stdout)).ReadAll()
	if err != nil {
		t.Fatalf("the output is not CSV: %v\n%s", err, stdout)
	}
	if len(records) < 2 {
		t.Fatalf("%d records, want a header and one row:\n%s", len(records), stdout)
	}
	if records[0][0] != "PID" || records[0][2] != "NAME" {
		t.Errorf("header %q, want PID and NAME near the front", records[0])
	}
	if records[1][0] != "10" || records[1][2] != "server" {
		t.Errorf("row %q, want PID 10 named server", records[1])
	}
}

func TestCSVAndJSONTogetherAreRefused(t *testing.T) {
	stdout, _, err := executeCommand(t, "process", "list", "--csv", "--json")
	if err == nil {
		t.Fatal("two output formats were accepted")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing", stdout)
	}
}

func TestCSVIsAvailableForEveryListCommand(t *testing.T) {
	// The path must exist on every machine that runs the suite; /tmp/x
	// existed only on the developer's, so the command failed elsewhere.
	path := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	commands := [][]string{
		{"process", "list"},
		{"port", "list"},
		{"network", "connections"},
		{"file", "owners", path},
		{"file", "list", "10"},
		{"handle", "list", "10"},
	}
	for _, args := range commands {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			withCSV := append(append([]string(nil), args...), "--csv")
			stdout, stderr, err := executeCommand(t, withCSV...)
			if err != nil {
				t.Fatalf("err = %v, stderr = %q", err, stderr)
			}
			records, err := csv.NewReader(strings.NewReader(stdout)).ReadAll()
			if err != nil {
				t.Fatalf("not CSV: %v\n%s", err, stdout)
			}
			if len(records) == 0 || len(records[0]) == 0 {
				t.Fatalf("no header:\n%s", stdout)
			}
		})
	}
}

func TestCSVIsRefusedWhereThereAreNoRows(t *testing.T) {
	for _, args := range [][]string{
		{"process", "info", "10"},
		{"version"},
		{"overview"},
		{"doctor"},
	} {
		name := strings.Join(args, " ")
		t.Run(name, func(t *testing.T) {
			if _, _, err := executeCommand(t, append(args, "--csv")...); err == nil {
				t.Fatalf("%s accepted --csv", name)
			}
		})
	}
}

func TestCSVIsRefusedBeforeTheCollectionRuns(t *testing.T) {
	// process info can be slow on a busy machine, and the flag is known to
	// be wrong before the read starts: the validator must answer without
	// touching the provider.
	system := &fakeSystem{processes: []domain.Process{{PID: 10, Name: "server"}}}
	_, _, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "info", "10", "--csv")
	if err == nil || !strings.Contains(err.Error(), "csv") {
		t.Fatalf("error = %v, want a --csv refusal", err)
	}
	if system.getCalls != 0 {
		t.Fatalf("GetProcess calls = %d, want the flag refused before the read", system.getCalls)
	}
	_, _, err = executeWithSystem(t, system, Options{Version: "test"}, "overview", "--csv")
	if err == nil {
		t.Fatal("overview accepted --csv")
	}
	if system.listCalls != 0 {
		t.Fatalf("ListProcesses calls = %d, want none", system.listCalls)
	}
}

func TestOverviewSummarizesOnePass(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{
			{PID: 10, Name: "server", MemoryRSS: 100},
			{PID: 11, Name: "worker", MemoryRSS: 300},
		},
		ports: []domain.Port{
			{Protocol: "tcp", LocalPort: 8080, State: "LISTEN", PID: 10},
			{Protocol: "tcp", LocalPort: 9090, State: "ESTABLISHED", PID: 10},
			{Protocol: "udp", LocalPort: 5353, PID: 11},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "overview", "--json")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	var result domain.Result[domain.Overview]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	data := result.Data
	if data.Processes != 2 {
		t.Errorf("%d processes, want 2", data.Processes)
	}
	if data.TCPPorts != 2 || data.ListeningPorts != 1 {
		t.Errorf("%d tcp ports with %d listening, want 2 and 1", data.TCPPorts, data.ListeningPorts)
	}
	if data.UDPPorts != 1 {
		t.Errorf("%d udp ports, want 1", data.UDPPorts)
	}
	if len(data.TopMemoryProcesses) != 2 || data.TopMemoryProcesses[0].Name != "worker" {
		t.Errorf("top memory %+v, want worker first", data.TopMemoryProcesses)
	}
}

// A summary whose every section failed has nothing to say: printing a page
// of zeros would state the machine is idle when the truth is unread, so the
// command fails like any other collection.
func TestOverviewWithEverySectionDownIsACollectionFailure(t *testing.T) {
	system := &fakeSystem{
		listErr:        domain.ErrPermissionDenied,
		portsErr:       domain.ErrPermissionDenied,
		connectionsErr: domain.ErrPermissionDenied,
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "overview")
	if err == nil {
		t.Fatal("an empty summary from three failed sections was accepted")
	}
	if code := ExitCode(err); code != 6 {
		t.Fatalf("exit code = %d, want 6", code)
	}
	if !strings.Contains(err.Error(), "no data") {
		t.Fatalf("error = %q, want it to say the summary had no data", err)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want no page of zeros", stdout)
	}
}

func TestOverviewTableRanksCPUAboveMemory(t *testing.T) {
	system := &fakeSystem{processes: []domain.Process{
		{PID: 10, Name: "idle", CPUPercent: 0.5, CPUTimeSeconds: 12},
		{PID: 11, Name: "busy", CPUPercent: 42, CPUTimeSeconds: 300},
	}}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "overview")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	requireContains(t, stdout, "CPU_SECONDS", "busy", "idle")
	// The busiest process must be printed before the idle one; the memory
	// table below repeats the names, so compare their first appearance.
	if strings.Index(stdout, "busy") > strings.Index(stdout, "idle") {
		t.Errorf("busy is ranked below idle:\n%s", stdout)
	}
}

func TestOverviewSurvivesAFailingSection(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		portsErr:  domain.ErrPermissionDenied,
	}
	stdout, stderr, err := executeWithSystem(t, system, Options{Version: "test"}, "overview", "--json")
	if err != nil {
		t.Fatalf("a failing section failed the whole summary: %v", err)
	}
	var result domain.Result[domain.Overview]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if result.Complete {
		t.Error("partial summary reported as complete")
	}
	if result.Data.Processes != 1 {
		t.Errorf("%d processes, want the ones that could be read", result.Data.Processes)
	}
	if !strings.Contains(stderr, "warning:") {
		t.Errorf("stderr = %q, want a warning", stderr)
	}
}

func TestOverviewReportsApplicationsForDiskAndNetwork(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{
			{PID: 10, Name: "Google Chrome", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", DiskReadBytes: 1 << 20},
			{PID: 11, Name: "Google Chrome Helper", Executable: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome Helper", DiskReadBytes: 2 << 20},
			{PID: 20, Name: "node", Executable: "/usr/local/bin/node", DiskWriteBytes: 1 << 20},
		},
		networkUsage: []domain.ProcessNetworkUsage{
			{PID: 10, RecvBytes: 5 << 20},
			{PID: 11, SendBytes: 3 << 20},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "overview")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	// The helpers count under the bundle they run from, and the network
	// table joins the per-process counters to the same application.
	requireContains(t, stdout,
		"APP", "PROCESSES", "READ_BYTES", "WRITE_BYTES", "RECV_BYTES", "SEND_BYTES",
		"Google Chrome", "node")
}

func TestDoctorReportsEveryCapability(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports:     []domain.Port{{Protocol: "tcp", LocalPort: 8080}},
		// The probe reads this process's own descriptors, so the failure
		// it reports is the one that listing a process's files returns.
		processFileErr: domain.ErrPermissionDenied,
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	var report domain.DoctorReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if report.Platform == "" || report.Arch == "" {
		t.Errorf("report without a platform: %+v", report)
	}
	if len(report.Checks) < 4 {
		t.Fatalf("%d checks, want at least 4: %+v", len(report.Checks), report.Checks)
	}
	status := make(map[string]domain.CapabilityStatus, len(report.Checks))
	for _, check := range report.Checks {
		status[check.Name] = check.Status
	}
	if status["process scan"] != domain.CapabilityOK {
		t.Errorf("process scan %q, want ok", status["process scan"])
	}
	if status["file scan"] != domain.CapabilityDenied {
		t.Errorf("file scan %q, want denied: a refused probe must say so", status["file scan"])
	}
}

func TestDoctorTableNamesTheProblem(t *testing.T) {
	system := &fakeSystem{processFileErr: domain.ErrPermissionDenied}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "doctor")
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	requireContains(t, stdout, "SysKit environment check", "CAPABILITY", "file scan", "denied")
}

func TestPortNumberFindsItsOwner(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10},
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 9090, PID: 10},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "8080", "--json")
	if err != nil {
		t.Fatalf("port 8080: %v", err)
	}
	var result domain.Result[[]domain.Port]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Data) != 1 || result.Data[0].LocalPort != 8080 {
		t.Fatalf("result %+v, want only port 8080", result.Data)
	}
	if result.Data[0].Process != "server" {
		t.Errorf("process %q, want the owner's name", result.Data[0].Process)
	}
}

func TestPortWithoutArgumentsListsEverything(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports: []domain.Port{
			{Protocol: "tcp", LocalPort: 8080, PID: 10},
			{Protocol: "udp", LocalPort: 5353, PID: 10},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "--json")
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	var result domain.Result[[]domain.Port]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Data) != 2 {
		t.Errorf("%d ports, want both", len(result.Data))
	}
}

func TestPortRejectsANumberOutOfRange(t *testing.T) {
	for _, value := range []string{"0x10", "70000", "-1", "http"} {
		if _, _, err := executeCommand(t, "port", value); err == nil {
			t.Errorf("port %q was accepted", value)
		}
	}
}

func TestNetworkConnectionsListsConnections(t *testing.T) {
	system := &fakeSystem{connections: []domain.Connection{
		{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 5555, RemoteAddr: "10.0.0.1", RemotePort: 443, State: "ESTABLISHED", PID: 10},
	}}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "network", "connections", "--json")
	if err != nil {
		t.Fatalf("network connections: %v", err)
	}
	var result domain.Result[[]domain.Connection]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Data) == 0 {
		t.Error("no connections from a system that reports one")
	}
}

func TestSearchFlagsFilterWithoutCollectingTwice(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{
			{PID: 10, Name: "node"},
			{PID: 20, Name: "postgres"},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "list", "--name", "node", "--json")
	if err != nil {
		t.Fatalf("process list --name: %v", err)
	}
	var result domain.Result[[]domain.Process]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Data) != 1 || result.Data[0].Name != "node" {
		t.Fatalf("result %+v, want only node", result.Data)
	}
	if system.listCalls != 1 {
		t.Errorf("%d scans, want 1: filtering is not another scan", system.listCalls)
	}
}

func TestProcessSearchFindsByEveryField(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{
			{PID: 10, Name: "node", Username: "dev", Cmdline: "node server.js --port 3000"},
			{PID: 20, Name: "postgres", Username: "database"},
		},
	}
	for _, term := range []string{"node", "dev", "server.js", "20"} {
		stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "process", "search", term, "--json")
		if err != nil {
			t.Fatalf("search %q: %v", term, err)
		}
		var result domain.Result[[]domain.Process]
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatalf("parse: %v", err)
		}
		if len(result.Data) != 1 {
			t.Errorf("search %q found %d processes, want 1", term, len(result.Data))
		}
	}
}

func TestPortListSearchesItsFields(t *testing.T) {
	system := &fakeSystem{
		processes: []domain.Process{{PID: 10, Name: "server"}},
		ports: []domain.Port{
			{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10},
			{Protocol: "udp", LocalAddr: "0.0.0.0", LocalPort: 5353, PID: 10},
		},
	}
	stdout, _, err := executeWithSystem(t, system, Options{Version: "test"}, "port", "list", "--search", "udp", "--json")
	if err != nil {
		t.Fatalf("port list --search: %v", err)
	}
	var result domain.Result[[]domain.Port]
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(result.Data) != 1 || result.Data[0].Protocol != "udp" {
		t.Fatalf("result %+v, want only the udp port", result.Data)
	}
}
