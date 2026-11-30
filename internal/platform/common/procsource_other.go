//go:build !darwin && !windows

package common

func newProcessSource() processSource {
	return gopsutilProcessSource{}
}
