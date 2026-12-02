//go:build darwin

package common

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"
)

const representativeLsofOutput = `p101
cserver
f3
PTCP
n127.0.0.1:8080
TST=LISTEN
TQR=0
TQS=0
f4
PTCP
n127.0.0.1:50000->127.0.0.1:8080
TST=ESTABLISHED
f5
PUDP
n*:*
f6
PTCP
n[::]:8443
TST=LISTEN
f7
PUDP
n[::1]:5353->[2001:db8::1]:5353
xignored
p202
cclient
f8
PTCP
n[::1]:50001->[2001:db8::1]:443
TST=ESTABLISHED
f9u
PUDP
n127.0.0.1:5353
`

func installFakeLsof(t *testing.T, stdout, stderr string, exitCode int) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
printf '%s' "$SYSKIT_TEST_LSOF_STDOUT"
printf '%s' "$SYSKIT_TEST_LSOF_STDERR" >&2
exit "$SYSKIT_TEST_LSOF_EXIT"
`
	if err := os.WriteFile(filepath.Join(dir, "lsof"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SYSKIT_TEST_LSOF_STDOUT", stdout)
	t.Setenv("SYSKIT_TEST_LSOF_STDERR", stderr)
	t.Setenv("SYSKIT_TEST_LSOF_EXIT", fmt.Sprint(exitCode))
}

// lsof can warn (a stale mount, say) and still list what it could: the
// warning is not a reason to drop the whole table.
func TestDarwinNetworkProviderKeepsOutputBehindAWarning(t *testing.T) {
	installFakeLsof(t, representativeLsofOutput, "lsof: WARNING: can't stat() stale mount\n", 0)
	connections, err := NewNetworkProvider().ListConnections(context.Background())
	if err != nil {
		t.Fatalf("connections: %v", err)
	}
	if len(connections) == 0 {
		t.Fatal("the listed connections were dropped for a warning")
	}
}

func TestDarwinNetworkProviderPreservesLsofFailures(t *testing.T) {
	tests := []struct {
		name     string
		stdout   string
		stderr   string
		exitCode int
		wantText string
	}{
		{
			name:     "permission failure with stderr",
			stderr:   "lsof: permission denied\n",
			exitCode: 1,
			wantText: "lsof: permission denied",
		},
		{
			name:     "non-zero exit without stderr",
			exitCode: 2,
			wantText: "exit status 2",
		},
		{
			name:     "partial output with non-zero exit",
			stdout:   representativeLsofOutput,
			exitCode: 1,
			wantText: "exit status 1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installFakeLsof(t, tt.stdout, tt.stderr, tt.exitCode)
			connections, err := NewNetworkProvider().ListConnections(context.Background())
			if err == nil {
				t.Fatalf("connections = %#v, want command error", connections)
			}
			if connections != nil {
				t.Fatalf("connections = %#v, want nil on command error", connections)
			}
			if !strings.Contains(err.Error(), tt.wantText) {
				t.Fatalf("error = %q, want text %q", err, tt.wantText)
			}
		})
	}
}

func TestDarwinNetworkProviderParsesLsofFieldOutput(t *testing.T) {
	installFakeLsof(t, representativeLsofOutput, "", 0)
	connections, err := NewNetworkProvider().ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The listeners and the unbound UDP sockets belong to the port list;
	// what is left are connections with a peer.
	if len(connections) != 3 {
		t.Fatalf("connections = %#v, want 3 connected sockets", connections)
	}
	if connections[0].LocalAddr != "127.0.0.1" || connections[0].LocalPort != 50000 || connections[0].State != "ESTABLISHED" {
		t.Fatalf("first connection = %#v, want parsed IPv4 ESTABLISHED socket", connections[0])
	}
	if connections[1].Protocol != "udp" || connections[1].RemotePort != 5353 {
		t.Fatalf("second connection = %#v, want parsed connected UDP socket", connections[1])
	}
	if connections[2].Protocol != "tcp" || connections[2].PID != 202 || connections[2].RemotePort != 443 {
		t.Fatalf("last connection = %#v, want parsed IPv6 ESTABLISHED socket", connections[2])
	}
}

func TestDarwinNetworkProviderRejectsMalformedLsofOutput(t *testing.T) {
	installFakeLsof(t, representativeLsofOutput+"fbad\n", "", 0)
	connections, err := NewNetworkProvider().ListConnections(context.Background())
	if err == nil {
		t.Fatalf("connections = %#v, want malformed-output error", connections)
	}
	if connections != nil {
		t.Fatalf("connections = %#v, want nil on malformed output", connections)
	}
}

func TestDarwinNetworkProviderAcceptsEmptyLsofNoMatch(t *testing.T) {
	installFakeLsof(t, "", "", 1)
	connections, err := NewNetworkProvider().ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(connections) != 0 {
		t.Fatalf("connections = %#v, want empty success", connections)
	}
}

func TestDarwinNetworkProviderPropagatesMissingLsof(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	connections, err := NewNetworkProvider().ListConnections(context.Background())
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("error = %v, want exec.ErrNotFound", err)
	}
	if connections != nil {
		t.Fatalf("connections = %#v, want nil on missing command", connections)
	}
}

type lsofTestExitError struct {
	code int
}

func (e lsofTestExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

func (e lsofTestExitError) ExitCode() int {
	return e.code
}

type lsofCommandResult struct {
	stdout []byte
	stderr []byte
	err    error
}

func lsofSourceReturning(result lsofCommandResult) lsofConnectionSource {
	return lsofConnectionSource{command: func(context.Context, string, ...string) ([]byte, []byte, error) {
		return result.stdout, result.stderr, result.err
	}}
}

func TestLsofConnectionSourceParsesFieldOutput(t *testing.T) {
	source := lsofSourceReturning(lsofCommandResult{stdout: []byte(representativeLsofOutput)})
	stats, err := source.ConnectionsWithContext(context.Background(), "inet")
	if err != nil {
		t.Fatal(err)
	}
	want := []gnet.ConnectionStat{
		{Fd: 3, Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "LISTEN", Pid: 101},
		{Fd: 4, Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 50000}, Raddr: gnet.Addr{IP: "127.0.0.1", Port: 8080}, Status: "ESTABLISHED", Pid: 101},
		{Fd: 5, Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "*", Port: 0}, Pid: 101},
		{Fd: 6, Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "::", Port: 8443}, Status: "LISTEN", Pid: 101},
		{Fd: 7, Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "::1", Port: 5353}, Raddr: gnet.Addr{IP: "2001:db8::1", Port: 5353}, Pid: 101},
		{Fd: 8, Family: uint32(syscall.AF_INET6), Type: uint32(syscall.SOCK_STREAM), Laddr: gnet.Addr{IP: "::1", Port: 50001}, Raddr: gnet.Addr{IP: "2001:db8::1", Port: 443}, Status: "ESTABLISHED", Pid: 202},
		{Fd: 9, Family: uint32(syscall.AF_INET), Type: uint32(syscall.SOCK_DGRAM), Laddr: gnet.Addr{IP: "127.0.0.1", Port: 5353}, Pid: 202},
	}
	if !reflect.DeepEqual(stats, want) {
		t.Fatalf("stats = %#v, want %#v", stats, want)
	}
}

func TestLsofConnectionSourceRejectsMalformedFieldOutput(t *testing.T) {
	tests := []struct {
		name   string
		output string
	}{
		{name: "invalid PID", output: "pnot-a-pid\n"},
		{name: "descriptor before process", output: "f3\nPTCP\nn127.0.0.1:8080\nTST=LISTEN\n"},
		{name: "invalid descriptor", output: "p101\nfnot-a-number\n"},
		{name: "missing protocol", output: "p101\nf3\nn127.0.0.1:8080\nTST=LISTEN\n"},
		{name: "unknown protocol", output: "p101\nf3\nPICMP\nn127.0.0.1:8080\n"},
		{name: "missing name", output: "p101\nf3\nPTCP\nTST=LISTEN\n"},
		{name: "invalid local address", output: "p101\nf3\nPTCP\nnnot-an-address\nTST=LISTEN\n"},
		{name: "invalid local port", output: "p101\nf3\nPTCP\nn127.0.0.1:70000\nTST=LISTEN\n"},
		{name: "invalid remote address", output: "p101\nf3\nPTCP\nn127.0.0.1:50000->broken\nTST=ESTABLISHED\n"},
		{name: "empty TCP state", output: "p101\nf3\nPTCP\nn127.0.0.1:8080\nTST=\n"},
		{name: "missing TCP state", output: "p101\nf3\nPTCP\nn127.0.0.1:8080\n"},
		{name: "malformed record after valid socket", output: representativeLsofOutput + "fbad\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := lsofSourceReturning(lsofCommandResult{stdout: []byte(tt.output)})
			stats, err := source.ConnectionsWithContext(context.Background(), "inet")
			if err == nil {
				t.Fatalf("stats = %#v, want malformed-output error", stats)
			}
			if stats != nil {
				t.Fatalf("stats = %#v, want nil on malformed output", stats)
			}
		})
	}
}

func TestLsofConnectionSourceUsesContextAwareInternetCommand(t *testing.T) {
	ctx := context.Background()
	var gotName string
	var gotArgs []string
	source := lsofConnectionSource{command: func(gotCtx context.Context, name string, args ...string) ([]byte, []byte, error) {
		if gotCtx != ctx {
			t.Error("command did not receive the source context")
		}
		gotName = name
		gotArgs = append([]string(nil), args...)
		return nil, nil, nil
	}}

	if _, err := source.ConnectionsWithContext(ctx, "inet"); err != nil {
		t.Fatal(err)
	}
	if gotName != "lsof" {
		t.Fatalf("command = %q, want lsof", gotName)
	}
	wantArgs := []string{"-a", "-nP", "-iTCP", "-iUDP", "-FpcPnT"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("args = %#v, want %#v", gotArgs, wantArgs)
	}
}

func TestLsofConnectionSourcePropagatesCommandNotFound(t *testing.T) {
	source := lsofSourceReturning(lsofCommandResult{err: exec.ErrNotFound})
	stats, err := source.ConnectionsWithContext(context.Background(), "inet")
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("error = %v, want exec.ErrNotFound", err)
	}
	if stats != nil {
		t.Fatalf("stats = %#v, want nil on missing command", stats)
	}
}

func TestLsofConnectionSourcePropagatesPermissionErrorAndStderr(t *testing.T) {
	source := lsofSourceReturning(lsofCommandResult{
		stderr: []byte(" \nlsof: permission denied\n"),
		err:    fmt.Errorf("start lsof: %w", os.ErrPermission),
	})
	stats, err := source.ConnectionsWithContext(context.Background(), "inet")
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("error = %v, want os.ErrPermission", err)
	}
	if !strings.Contains(err.Error(), "lsof: permission denied") {
		t.Fatalf("error = %q, want trimmed stderr", err)
	}
	if stats != nil {
		t.Fatalf("stats = %#v, want nil on permission error", stats)
	}
}

func TestLsofConnectionSourceRejectsNonZeroExit(t *testing.T) {
	tests := []struct {
		name   string
		result lsofCommandResult
	}{
		{name: "exit two", result: lsofCommandResult{err: lsofTestExitError{code: 2}}},
		{name: "exit one with partial output", result: lsofCommandResult{stdout: []byte(representativeLsofOutput), err: lsofTestExitError{code: 1}}},
		{name: "exit one with whitespace output", result: lsofCommandResult{stdout: []byte("\n"), err: lsofTestExitError{code: 1}}},
		{name: "exit one with whitespace stderr", result: lsofCommandResult{stderr: []byte("\n"), err: lsofTestExitError{code: 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := lsofSourceReturning(tt.result)
			stats, err := source.ConnectionsWithContext(context.Background(), "inet")
			if err == nil {
				t.Fatalf("stats = %#v, want non-zero-exit error", stats)
			}
			var exitErr interface{ ExitCode() int }
			if !errors.As(err, &exitErr) {
				t.Fatalf("error = %v, want wrapped exit error", err)
			}
			if stats != nil {
				t.Fatalf("stats = %#v, want nil on non-zero exit", stats)
			}
		})
	}
}

func TestLsofConnectionSourceAcceptsEmptyExitOne(t *testing.T) {
	source := lsofSourceReturning(lsofCommandResult{err: lsofTestExitError{code: 1}})
	stats, err := source.ConnectionsWithContext(context.Background(), "inet")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 0 {
		t.Fatalf("stats = %#v, want empty no-match success", stats)
	}
}

// A warning on stderr does not fail a listing lsof completed: the output
// is the answer, and the warning is not.
func TestLsofConnectionSourceIgnoresStderrOnSuccessfulExit(t *testing.T) {
	source := lsofSourceReturning(lsofCommandResult{stderr: []byte("lsof: warning\n")})
	stats, err := source.ConnectionsWithContext(context.Background(), "inet")
	if err != nil {
		t.Fatalf("error = %v, want none for a successful listing with a warning", err)
	}
	if len(stats) != 0 {
		t.Fatalf("stats = %#v, want none", stats)
	}
}

func TestLsofConnectionSourcePropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	source := lsofConnectionSource{command: func(context.Context, string, ...string) ([]byte, []byte, error) {
		cancel()
		return []byte("partial output"), nil, lsofTestExitError{code: -1}
	}}

	stats, err := source.ConnectionsWithContext(ctx, "inet")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("context error = %v, want context.Canceled", ctx.Err())
	}
	if stats != nil {
		t.Fatalf("stats = %#v, want nil on cancellation", stats)
	}
}

func TestLsofConnectionSourceSkipsCanceledCommand(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	source := lsofConnectionSource{command: func(context.Context, string, ...string) ([]byte, []byte, error) {
		calls++
		return nil, nil, nil
	}}

	stats, err := source.ConnectionsWithContext(ctx, "inet")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("command calls = %d, want 0", calls)
	}
	if stats != nil {
		t.Fatalf("stats = %#v, want nil on cancellation", stats)
	}
}
