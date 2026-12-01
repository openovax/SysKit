package common

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// HostsPath is the system hosts file. The system directory comes from the
// system itself, not from an environment variable: the elevated helper is
// launched with a caller-chosen environment, and a path read from it could be
// pointed at a file of the caller's choosing.
func HostsPath() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil || dir == "" {
		dir = `C:\Windows\System32`
	}
	return filepath.Join(dir, "drivers", "etc", "hosts")
}
