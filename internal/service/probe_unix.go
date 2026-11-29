//go:build unix

package service

import (
	"os"
	"syscall"
)

// elevated reports whether this process runs with the privileges that let
// it read every process on the machine.
func elevated() bool {
	return os.Geteuid() == 0
}

// signalZero asks the kernel whether this process may signal p. Signal 0
// checks permission and delivers nothing, so the probe cannot disturb the
// process it asks about.
func signalZero(p *os.Process) error {
	return p.Signal(syscall.Signal(0))
}
