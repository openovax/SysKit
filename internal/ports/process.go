package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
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

// ProcessSummaryProvider lists processes with the fields a dashboard ranks
// them by: identity, name, executable, memory, CPU time and disk counters.
//
// A summary leaves out the detail a table of names, parents and owners
// reads - the command line, the parent PID, the user, the thread count and
// the state - and a platform that can read its fields in one pass reads no
// more than it needs. A provider that cannot answer summaries is asked for
// the whole list instead.
type ProcessSummaryProvider interface {
	ListProcessSummaries(context.Context) ([]domain.Process, error)
}

// ProcessTableProvider lists processes with the fields a table of names,
// parents, owners, state and the counters shows: everything a summary
// carries, plus the parent, user and state that the bulk record already
// holds, and without the command line and the thread count that no column
// displays.
//
// Those two fields are most of a scan's cost, and only a details card and
// a termination confirmation show them; they are read for one process when
// one is asked about. A table search reads command lines, so it asks for
// the whole list rather than this.
type ProcessTableProvider interface {
	ListProcessTable(context.Context) ([]domain.Process, error)
}
