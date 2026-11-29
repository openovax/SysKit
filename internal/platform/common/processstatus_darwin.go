//go:build darwin

package common

import "context"

// processStatuses reads the state from the table one `ps` fills, which is what
// keeps a scan proportional to its work rather than to the number of processes
// times the cost of a subprocess.
func processStatuses(ctx context.Context, pid int32, _ processHandle) ([]string, bool) {
	return processState(ctx, pid)
}
