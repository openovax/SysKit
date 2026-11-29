//go:build !darwin

package common

func newConnectionSource() connectionSource {
	return gopsutilConnectionSource{}
}
