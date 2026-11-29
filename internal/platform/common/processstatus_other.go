//go:build !darwin

package common

import "context"

// processStatuses reports a table the caller should use instead of asking the
// platform per process. Only macOS has one here: elsewhere the per-process call
// is cheap, or there is no batch API worth the complexity.
func processStatuses(context.Context, int32, processHandle) ([]string, bool) {
	return nil, false
}
