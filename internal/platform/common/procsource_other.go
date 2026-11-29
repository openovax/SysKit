//go:build !darwin

package common

func newProcessSource() processSource {
	return gopsutilProcessSource{}
}
