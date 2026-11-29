//go:build unix

package common

import (
	"errors"
	"os"
	"syscall"

	"github.com/openovax/syskit/internal/domain"
)

// signalProcess sends the signal a termination kind asks for. A polite
// termination is SIGTERM, which a process may handle to save its work; a
// forced one is SIGKILL, which it cannot.
func signalProcess(pid int32, kind domain.TerminationKind) error {
	signal := syscall.SIGTERM
	if kind == domain.TerminateForce {
		signal = syscall.SIGKILL
	}
	return syscall.Kill(int(pid), signal)
}

// mapSignalError turns the kernel's refusal into the app's vocabulary.
func mapSignalError(pid int32, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.ESRCH):
		return domain.ErrProcessNotFound
	case errors.Is(err, syscall.EPERM):
		return domain.ErrNotOwned
	case errors.Is(err, os.ErrPermission):
		return domain.ErrNotOwned
	default:
		return err
	}
}
