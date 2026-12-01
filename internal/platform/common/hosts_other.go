//go:build !windows

package common

// HostsPath is the system hosts file.
func HostsPath() string {
	return "/etc/hosts"
}
