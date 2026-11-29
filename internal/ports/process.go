package ports

import (
	"context"

	"syskit/internal/domain"
)

type ProcessProvider interface {
	ListProcesses(context.Context) ([]domain.Process, error)
	GetProcess(context.Context, int32) (*domain.Process, error)
	KillProcess(context.Context, int32) error
	// TerminateProcess asks a process to exit, politely for
	// domain.TerminateAsk and without letting it clean up for
	// domain.TerminateForce.
	//
	// It does not check who owns the process: that is a policy decision the
	// service makes, once, for every platform, so that the rule cannot
	// drift between them.
	TerminateProcess(context.Context, int32, domain.TerminationKind) error
}
