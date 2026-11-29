//go:build windows

package common

import (
	"errors"

	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
)

// signalProcess ends a process on Windows.
//
// Windows has no polite signal: a console program would take
// CTRL_BREAK_EVENT, but a windowed one only ends when it closes its own
// window, which needs a message loop SysKit does not own. So both kinds
// call TerminateProcess, and the service tells the person that the polite
// request is not available here rather than pretending it was.
func signalProcess(pid int32, kind domain.TerminationKind) error {
	if kind == domain.TerminateAsk {
		return domain.ErrUnsupportedTermination
	}
	handle, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	return windows.TerminateProcess(handle, 1)
}

func mapSignalError(pid int32, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_INVALID_PARAMETER):
		return domain.ErrProcessNotFound
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return domain.ErrNotOwned
	default:
		return err
	}
}
