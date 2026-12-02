package service

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

func TestTunnelArgsNamesTheForward(t *testing.T) {
	local := domain.SSHTunnel{
		Kind: "local", BindHost: "127.0.0.1", BindPort: "8080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
		User: "dev", Port: "2222", KeyPath: "/keys/id",
	}
	args, err := tunnelArgs(local)
	if err != nil {
		t.Fatalf("tunnelArgs: %v", err)
	}
	line := strings.Join(args, " ")
	for _, want := range []string{
		"-N", "-L 127.0.0.1:8080:localhost:80", "-p 2222", "-i /keys/id", "dev@example.com",
		"ExitOnForwardFailure=yes", "BatchMode=yes", "ConnectTimeout=10",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("args %q lack %q", line, want)
		}
	}
	remote, err := tunnelArgs(domain.SSHTunnel{
		Kind: "remote", BindPort: "9000", TargetHost: "localhost", TargetPort: "3000", Host: "h",
	})
	if err != nil || !strings.Contains(strings.Join(remote, " "), "-R 127.0.0.1:9000:localhost:3000") {
		t.Fatalf("remote args = %v, %v", remote, err)
	}
	dynamic, err := tunnelArgs(domain.SSHTunnel{Kind: "dynamic", BindPort: "1080", Host: "h"})
	if err != nil || !strings.Contains(strings.Join(dynamic, " "), "-D 127.0.0.1:1080") {
		t.Fatalf("dynamic args = %v, %v", dynamic, err)
	}
}

func TestTunnelArgsBracketAnIPv6Bind(t *testing.T) {
	args, err := tunnelArgs(domain.SSHTunnel{
		Kind: domain.TunnelKindLocal, BindHost: "::1", BindPort: "8080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("tunnelArgs: %v", err)
	}
	if line := strings.Join(args, " "); !strings.Contains(line, "-L [::1]:8080:localhost:80") {
		t.Fatalf("args %q lack the bracketed bind", line)
	}
}

func TestTunnelCommandLineQuotesEveryArgument(t *testing.T) {
	line, err := CommandLine(domain.SSHTunnel{
		Kind: domain.TunnelKindLocal, BindHost: "127.0.0.1", BindPort: "8080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com", User: "dev",
	})
	if err != nil {
		t.Fatalf("CommandLine: %v", err)
	}
	if !strings.HasPrefix(line, "ssh ") || !strings.Contains(line, "'dev@example.com'") {
		t.Fatalf("command = %q, want every argument quoted", line)
	}
}

func TestTunnelRetargetsAKeyName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.yaml")
	manager := NewTunnelManager(path)
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "web", Kind: domain.TunnelKindLocal, BindPort: "8080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
		KeyPath: "/keys/old",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.RetargetKey(preset.KeyPath, "/keys/new"); err != nil {
		t.Fatalf("RetargetKey: %v", err)
	}
	if got := manager.Presets()[0].KeyPath; got != "/keys/new" {
		t.Fatalf("key path = %q, want the new name", got)
	}
	reloaded := NewTunnelManager(path)
	if got := reloaded.Presets()[0].KeyPath; got != "/keys/new" {
		t.Fatalf("stored key path = %q, want the new name", got)
	}
}

func TestTunnelFileThatDoesNotParseIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.yaml")
	if err := os.WriteFile(path, []byte("tunnels: [ not yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewTunnelManager(path)
	if presets := manager.Presets(); len(presets) != 0 {
		t.Fatalf("presets = %+v, want none from a file that does not parse", presets)
	}
	backups, err := filepath.Glob(path + ".broken-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want the unreadable file kept", backups, err)
	}
	if data := readFile(t, backups[0]); string(data) != "tunnels: [ not yaml" {
		t.Fatalf("the kept file = %q, want the original", data)
	}
}

func TestTunnelSaveTrimsItsFields(t *testing.T) {
	manager := NewTunnelManager("")
	preset, err := manager.Save(domain.SSHTunnel{
		Name: " web ", Kind: domain.TunnelKindLocal, BindHost: " 127.0.0.1 ",
		BindPort: " 8080 ", TargetHost: " localhost ", TargetPort: " 80 ",
		Host: " example.com ", User: " dev ", Port: " 22 ",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if preset.Name != "web" || preset.BindHost != "127.0.0.1" || preset.BindPort != "8080" ||
		preset.TargetHost != "localhost" || preset.TargetPort != "80" ||
		preset.Host != "example.com" || preset.User != "dev" || preset.Port != "22" {
		t.Fatalf("preset was stored untrimmed: %+v", preset)
	}
}

func TestTunnelSaveRefusesAPortThatIsNotOne(t *testing.T) {
	manager := NewTunnelManager("")
	for _, preset := range []domain.SSHTunnel{
		{Name: "bad-bind", Kind: domain.TunnelKindLocal, BindPort: "eighty", TargetHost: "localhost", TargetPort: "80", Host: "example.com"},
		{Name: "bad-target", Kind: domain.TunnelKindLocal, BindPort: "8080", TargetHost: "localhost", TargetPort: "http", Host: "example.com"},
		{Name: "bad-ssh", Kind: domain.TunnelKindDynamic, BindPort: "1080", Port: "22222x", Host: "example.com"},
	} {
		if _, err := manager.Save(preset); err == nil {
			t.Errorf("preset %q was saved with an invalid port: %+v", preset.Name, preset)
		}
	}
}

func TestTunnelSaveRefusesAnOptionSpelledAsAnAddress(t *testing.T) {
	manager := NewTunnelManager("")
	for _, preset := range []domain.SSHTunnel{
		{Name: "bad-host", Kind: domain.TunnelKindLocal, BindPort: "8080", TargetHost: "localhost", TargetPort: "80", Host: "-oProxyCommand=x"},
		{Name: "bad-user", Kind: domain.TunnelKindLocal, BindPort: "8080", TargetHost: "localhost", TargetPort: "80", Host: "example.com", User: "-oProxyCommand=x"},
		{Name: "bad-bindaddr", Kind: domain.TunnelKindLocal, BindHost: "127.0.0.1 extra", BindPort: "8080", TargetHost: "localhost", TargetPort: "80", Host: "example.com"},
		{Name: "bad-target-host", Kind: domain.TunnelKindLocal, BindPort: "8080", TargetHost: "local host", TargetPort: "80", Host: "example.com"},
	} {
		if _, err := manager.Save(preset); err == nil {
			t.Errorf("preset %q was saved with an address ssh would read as an option: %+v", preset.Name, preset)
		}
	}
}

func TestTunnelPresetsSurviveAReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.yaml")
	manager := NewTunnelManager(path)
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "web", Kind: "local", BindPort: "8080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if preset.ID == "" || preset.BindHost != "127.0.0.1" {
		t.Fatalf("preset = %+v, want an id and a loopback bind", preset)
	}
	reloaded := NewTunnelManager(path)
	presets := reloaded.Presets()
	if len(presets) != 1 || presets[0].Name != "web" || presets[0].TargetPort != "80" {
		t.Fatalf("presets after reload = %+v", presets)
	}
	data := string(readFile(t, path))
	if !strings.Contains(data, "tunnels:") || !strings.Contains(data, "name: web") {
		t.Fatalf("the state file does not read as written: %q", data)
	}
}

func TestTunnelPresetNamesAreUnique(t *testing.T) {
	manager := NewTunnelManager("")
	if _, err := manager.Save(domain.SSHTunnel{Name: "web", Kind: "dynamic", BindPort: "1080", Host: "h"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := manager.Save(domain.SSHTunnel{Name: "WEB", Kind: "dynamic", BindPort: "1081", Host: "h"}); !errors.Is(err, domain.ErrTunnelNameTaken) {
		t.Fatalf("err = %v, want the duplicate refused", err)
	}
}

func TestTunnelStartRefusesAPortInUse(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := fmt.Sprintf("%d", listener.Addr().(*net.TCPAddr).Port)
	manager := NewTunnelManager("")
	manager.command = tunnelHelper
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "taken", Kind: "local", BindPort: port,
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); !errors.Is(err, domain.ErrTunnelPortInUse) {
		t.Fatalf("err = %v, want the port refused", err)
	}
}

func TestTunnelStartAndStopSupervisesTheProcess(t *testing.T) {
	manager := NewTunnelManager("")
	manager.command = tunnelHelper
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "web", Kind: "dynamic", BindHost: "127.0.0.1", BindPort: freeTunnelPort(t), Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitTunnelState(t, manager, preset.ID, true)
	if err := manager.Stop(preset.ID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	waitTunnelState(t, manager, preset.ID, false)
	// A start straight after a stop starts, rather than finding the old
	// process's slot still taken.
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start after Stop: %v", err)
	}
	waitTunnelState(t, manager, preset.ID, true)
	if err := manager.Stop(preset.ID); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	waitTunnelState(t, manager, preset.ID, false)
}

func TestTunnelSaveWhileRunningIsRefused(t *testing.T) {
	manager := NewTunnelManager("")
	manager.command = tunnelHelper
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "web", Kind: "dynamic", BindHost: "127.0.0.1", BindPort: freeTunnelPort(t), Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer manager.StopAll()
	waitTunnelState(t, manager, preset.ID, true)
	preset.Name = "web2"
	if _, err := manager.Save(preset); !errors.Is(err, domain.ErrTunnelRunning) {
		t.Fatalf("Save while running: err = %v, want it refused", err)
	}
	if err := manager.Delete(preset.ID); !errors.Is(err, domain.ErrTunnelRunning) {
		t.Fatalf("Delete while running: err = %v, want it refused", err)
	}
}

func TestTunnelLogKeepsTheLastLines(t *testing.T) {
	manager := NewTunnelManager("")
	manager.command = tunnelHelperTalking
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "chatty", Kind: "dynamic", BindHost: "127.0.0.1", BindPort: freeTunnelPort(t), Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer manager.StopAll()
	deadline := time.Now().Add(2 * time.Second)
	for {
		statuses := manager.Statuses()
		if len(statuses) == 1 && len(statuses[0].Log) > 0 {
			if !strings.Contains(statuses[0].Log[0], "tunnel-ready") {
				t.Fatalf("log = %v", statuses[0].Log)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the log stayed empty: %+v", statuses)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestIsLoopback(t *testing.T) {
	for host, want := range map[string]bool{
		"": true, "127.0.0.1": true, "localhost": true, "::1": true,
		"0.0.0.0": false, "192.168.1.2": false,
	} {
		if got := isLoopback(host); got != want {
			t.Errorf("isLoopback(%q) = %v, want %v", host, got, want)
		}
	}
}

// TestTunnelHelperProcess is the fake ssh the manager starts in tests.
func TestTunnelHelperProcess(t *testing.T) {
	if os.Getenv("SYSKIT_TUNNEL_HELPER") != "1" {
		return
	}
	if os.Getenv("SYSKIT_TUNNEL_SAY") == "1" {
		fmt.Fprintln(os.Stderr, "tunnel-ready")
	}
	if os.Getenv("SYSKIT_TUNNEL_DENY") == "1" {
		fmt.Fprintln(os.Stderr, "root@example.com: Permission denied (publickey,password).")
		os.Exit(255)
	}
	if os.Getenv("SYSKIT_TUNNEL_HOSTKEY") == "1" {
		fmt.Fprintln(os.Stderr, "Host key verification failed.")
		os.Exit(255)
	}
	time.Sleep(30 * time.Second)
}

func tunnelHelper(string, []string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=TestTunnelHelperProcess", "--")
	cmd.Env = append(os.Environ(), "SYSKIT_TUNNEL_HELPER=1")
	return cmd
}

func tunnelHelperTalking(string, []string) *exec.Cmd {
	cmd := tunnelHelper("", nil)
	cmd.Env = append(cmd.Env, "SYSKIT_TUNNEL_SAY=1")
	return cmd
}

func tunnelHelperDenied(string, []string) *exec.Cmd {
	cmd := tunnelHelper("", nil)
	cmd.Env = append(cmd.Env, "SYSKIT_TUNNEL_DENY=1")
	return cmd
}

func tunnelHelperUnrecorded(string, []string) *exec.Cmd {
	cmd := tunnelHelper("", nil)
	cmd.Env = append(cmd.Env, "SYSKIT_TUNNEL_HOSTKEY=1")
	return cmd
}

func TestTunnelReportsAnUnrecordedHostKey(t *testing.T) {
	manager := NewTunnelManager("")
	manager.command = tunnelHelperUnrecorded
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "unrecorded", Kind: domain.TunnelKindRemote, BindHost: "127.0.0.1", BindPort: "9999",
		TargetHost: "localhost", TargetPort: "8888", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, status := range manager.Statuses() {
			if status.ID != preset.ID || !status.HostKeyFailed {
				continue
			}
			if status.AuthFailed {
				t.Fatalf("a host key failure was reported as a login refusal: %+v", status)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the host key failure was never named: %+v", manager.Statuses())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// A refused login is reported as such, so the page can point at
// passwordless setup instead of a stopped process.
func TestTunnelReportsARefusedLogin(t *testing.T) {
	manager := NewTunnelManager("")
	manager.command = tunnelHelperDenied
	preset, err := manager.Save(domain.SSHTunnel{
		Name: "denied", Kind: "remote", BindHost: "127.0.0.1", BindPort: "9999",
		TargetHost: "localhost", TargetPort: "8888", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := manager.Start(preset); err != nil {
		t.Fatalf("Start: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, status := range manager.Statuses() {
			if status.ID != preset.ID || !status.AuthFailed {
				continue
			}
			if len(status.Log) == 0 || !strings.Contains(status.Log[len(status.Log)-1], "Permission denied") {
				t.Fatalf("the stderr line is missing: %+v", status.Log)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the refusal was never named: %+v", manager.Statuses())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// waitTunnelState waits until the preset's process is (or is no longer)
// running.
func waitTunnelState(t *testing.T, manager *TunnelManager, id string, running bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		for _, status := range manager.Statuses() {
			if status.ID == id && status.Running == running {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("tunnel %s did not become running=%v: %+v", id, running, manager.Statuses())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// freeTunnelPort is a loopback port nothing holds right now.
func freeTunnelPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprintf("%d", listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	return port
}
