package domain

import "errors"

// Errors a termination reports. They are separate from a collection's
// errors because the caller acts differently on each: "not yours" is a
// boundary, "not running" is already done, "unsupported" is a platform
// with no such ability.
var (
	// ErrNotOwned reports a process this user may not end. SysKit does not
	// elevate itself to end someone else's process.
	ErrNotOwned = errors.New("process belongs to another user")
	// ErrUnsupportedTermination reports a platform with no way to ask a
	// process to exit.
	ErrUnsupportedTermination = errors.New("terminating processes is not supported here")
)

// TerminationKind is how firmly a process was asked to exit.
type TerminationKind string

const (
	// TerminateAsk sends the polite signal that lets a process save its
	// work and exit. This is what SysKit sends first, and all it sends on
	// its own.
	TerminateAsk TerminationKind = "SIGTERM"
	// TerminateForce kills the process without letting it clean up. A
	// person asks for this explicitly, after the polite request failed,
	// because it can corrupt the files the process was writing.
	TerminateForce TerminationKind = "SIGKILL"
)

// Termination records what was done to a process.
type Termination struct {
	PID     int32           `json:"pid"`
	Process string          `json:"process"`
	Kind    TerminationKind `json:"kind"`
}
