//go:build windows

package service

import (
	"os"

	"golang.org/x/sys/windows"
)

// elevated reports whether this process runs with UAC elevation.
func elevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// signalZero asks Windows whether this process may signal p. Windows has
// no signal 0, so the probe opens the process with the right termination
// needs and closes it again: the answer is the open's permission check,
// and nothing is delivered.
func signalZero(p *os.Process) error {
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}
