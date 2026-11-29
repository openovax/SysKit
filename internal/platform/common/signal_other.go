//go:build !unix && !windows

package common

import (
	"github.com/openovax/syskit/internal/domain"
)

// signalProcess reports that this platform cannot end a process.
func signalProcess(int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

func mapSignalError(int32, error) error {
	return domain.ErrUnsupportedTermination
}
