//go:build darwin

package common

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// nettopPath is where macOS keeps the per-process socket accounting tool.
const nettopPath = "/usr/bin/nettop"

// ProcessNetworkUsageProvider reads how many bytes each process has moved.
// nettop reports it without root and in about a tenth of a second, which is
// cheap enough for a page that collects every couple of seconds when asked
// to refresh.
type ProcessNetworkUsageProvider struct {
	run func(context.Context) ([]byte, error)
}

var _ ports.ProcessNetworkUsageProvider = (*ProcessNetworkUsageProvider)(nil)

func NewProcessNetworkUsageProvider() *ProcessNetworkUsageProvider {
	return &ProcessNetworkUsageProvider{run: runNettop}
}

func runNettop(ctx context.Context) ([]byte, error) {
	// -P per process, -L 1 one sample in CSV, -x no name resolution.
	return exec.CommandContext(ctx, nettopPath, "-P", "-L", "1", "-x").Output()
}

func (p *ProcessNetworkUsageProvider) ProcessNetworkUsage(ctx context.Context) ([]domain.ProcessNetworkUsage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	output, err := p.run(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("nettop: %w", err)
	}
	return parseNettop(string(output))
}

// parseNettop reads the per-process rows of nettop's CSV logging mode. The
// columns are time, name.pid, interface, state, bytes_in, bytes_out, then
// diagnostics this package does not need. The counters are cumulative per
// process, which is the same kind of total the disk ranking uses.
func parseNettop(output string) ([]domain.ProcessNetworkUsage, error) {
	var usage []domain.ProcessNetworkUsage
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if fields[0] == "time" {
			continue
		}
		if len(fields) < 6 {
			return nil, fmt.Errorf("nettop: unexpected row %q", line)
		}
		pid, err := parseNettopPID(fields[1])
		if err != nil {
			return nil, fmt.Errorf("nettop: row %q: %w", line, err)
		}
		recv, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("nettop: row %q: received bytes: %w", line, err)
		}
		send, err := strconv.ParseUint(fields[5], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("nettop: row %q: sent bytes: %w", line, err)
		}
		if pid <= 0 {
			continue
		}
		usage = append(usage, domain.ProcessNetworkUsage{PID: pid, RecvBytes: recv, SendBytes: send})
	}
	return usage, nil
}

// parseNettopPID reads the PID from nettop's "name.pid" field. The name is
// truncated and may itself contain dots, so the PID is what follows the
// last one.
func parseNettopPID(field string) (int32, error) {
	dot := strings.LastIndexByte(field, '.')
	if dot < 0 || dot == len(field)-1 {
		return 0, fmt.Errorf("no pid in %q", field)
	}
	pid, err := strconv.ParseInt(field[dot+1:], 10, 32)
	if err != nil {
		return 0, fmt.Errorf("pid in %q: %w", field, err)
	}
	return int32(pid), nil
}
