//go:build !windows

package hostsfile

// confirmApply is the system prompt itself on these platforms: osascript asks
// for the administrator's password and pkexec names the program it runs.
func confirmApply(string, []byte) bool { return true }
