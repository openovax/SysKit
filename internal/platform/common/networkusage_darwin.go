//go:build darwin

package common

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

const (
	// nettopPath is where macOS keeps the per-process socket accounting tool.
	nettopPath = "/usr/bin/nettop"
	// nettopTimeout bounds a tool that may wait on the system's accounting
	// tables. The caller's deadline may be the desktop's two-second refresh,
	// and a nettop that hangs must not hold that goroutine forever.
	nettopTimeout = 5 * time.Second
)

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
	ctx, cancel := context.WithTimeout(ctx, nettopTimeout)
	defer cancel()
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
	rows := 0
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if fields[0] == "time" {
			continue
		}
		rows++
		// One unreadable row is not a reason to lose every process's
		// counters: nettop's logging format carries diagnostics this parser
		// does not use, and a truncated name or a new column would otherwise
		// blank the whole network ranking.
		if len(fields) < 6 {
			continue
		}
		pid, err := parseNettopPID(fields[1])
		if err != nil || pid <= 0 {
			continue
		}
		recv, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			continue
		}
		send, err := strconv.ParseUint(fields[5], 10, 64)
		if err != nil {
			continue
		}
		usage = append(usage, domain.ProcessNetworkUsage{PID: pid, RecvBytes: recv, SendBytes: send})
	}
	// Rows that were all unreadable mean the format moved, not that no
	// process moved traffic: an empty ranking with no error would read as
	// the latter and hide the failed measurement.
	if rows > 0 && len(usage) == 0 {
		return nil, fmt.Errorf("nettop: none of the %d rows could be read", rows)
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
