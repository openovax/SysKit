package desktop

import "github.com/openovax/syskit/internal/domain"

// Kind is one thing the app collects. Each kind collects on its own: asking
// for ports never waits for processes, and a failure of one is not a
// failure of the other.
type Kind int

const (
	KindOverview Kind = iota
	KindProcesses
	// KindProcessDetail is one process read in full, for the details card
	// and the termination confirmation: the command line and thread count
	// the periodic table scan leaves out.
	KindProcessDetail
	KindPorts
	KindConnections
	KindFiles
	KindHandles
)

// String names the kind in a status line.
func (k Kind) String() string {
	switch k {
	case KindOverview:
		return "overview"
	case KindProcesses:
		return "processes"
	case KindProcessDetail:
		return "process detail"
	case KindPorts:
		return "ports"
	case KindConnections:
		return "connections"
	case KindFiles:
		return "files"
	case KindHandles:
		return "handles"
	default:
		return "unknown"
	}
}

// Event is one step of a collection, published from a worker goroutine and
// applied on the UI thread. A generation lets both ends drop the answer to
// a question that was withdrawn, so a slow collection cannot overwrite the
// result of a newer one.
type Event interface {
	// Kind is what the event is about.
	Kind() Kind
	// Generation is the collection the event belongs to.
	Generation() uint64
}

// StartedEvent reports that a collection began.
type StartedEvent struct {
	What Kind
	Gen  uint64
}

func (e StartedEvent) Kind() Kind         { return e.What }
func (e StartedEvent) Generation() uint64 { return e.Gen }

// OverviewLoadedEvent carries a collected summary.
type OverviewLoadedEvent struct {
	Gen    uint64
	Result domain.Result[domain.Overview]
}

func (e OverviewLoadedEvent) Kind() Kind         { return KindOverview }
func (e OverviewLoadedEvent) Generation() uint64 { return e.Gen }

// ProcessesLoadedEvent carries a collected process list.
//
// Connections counts the connections each process holds, keyed by PID, so the
// table shows the count without a collection of its own. It is nil when the
// connection read failed, which the column reports as unknown rather than as
// none.
type ProcessesLoadedEvent struct {
	Gen         uint64
	Result      domain.Result[[]domain.Process]
	Connections map[int32]int
}

func (e ProcessesLoadedEvent) Kind() Kind         { return KindProcesses }
func (e ProcessesLoadedEvent) Generation() uint64 { return e.Gen }

// ProcessDetailLoadedEvent carries one process read in full: the command
// line and thread count, the fields the table's periodic list leaves out.
type ProcessDetailLoadedEvent struct {
	Gen    uint64
	Result domain.Result[*domain.Process]
}

func (e ProcessDetailLoadedEvent) Kind() Kind         { return KindProcessDetail }
func (e ProcessDetailLoadedEvent) Generation() uint64 { return e.Gen }

// PortsLoadedEvent carries a collected port list.
//
// Processes is the process summary the port owners were named from,
// delivered with the ports so that the page that groups ports by program
// reads the system once per refresh. It is nil when that read failed, in
// which case the section keeps the rows it had. ProcessesGen orders it
// against the processes section's own collections.
type PortsLoadedEvent struct {
	Gen          uint64
	Result       domain.Result[[]domain.Port]
	Processes    *domain.Result[[]domain.Process]
	ProcessesGen uint64
}

func (e PortsLoadedEvent) Kind() Kind         { return KindPorts }
func (e PortsLoadedEvent) Generation() uint64 { return e.Gen }

// ConnectionsLoadedEvent carries a collected connection list.
type ConnectionsLoadedEvent struct {
	Gen    uint64
	Result domain.Result[[]domain.Connection]
}

func (e ConnectionsLoadedEvent) Kind() Kind         { return KindConnections }
func (e ConnectionsLoadedEvent) Generation() uint64 { return e.Gen }

// FilesLoadedEvent carries a collected file-owner list.
type FilesLoadedEvent struct {
	Gen    uint64
	Result domain.Result[[]domain.FileOwner]
}

func (e FilesLoadedEvent) Kind() Kind         { return KindFiles }
func (e FilesLoadedEvent) Generation() uint64 { return e.Gen }

// HandlesLoadedEvent carries a collected handle list.
type HandlesLoadedEvent struct {
	Gen    uint64
	Result domain.Result[[]domain.Handle]
}

func (e HandlesLoadedEvent) Kind() Kind         { return KindHandles }
func (e HandlesLoadedEvent) Generation() uint64 { return e.Gen }

// FailedEvent reports a collection that failed. The section keeps what it
// had, so a failed refresh shows stale rows with a visible error.
type FailedEvent struct {
	What Kind
	Gen  uint64
	Err  error
}

func (e FailedEvent) Kind() Kind         { return e.What }
func (e FailedEvent) Generation() uint64 { return e.Gen }

// CancelledEvent reports a collection the caller withdrew, as a tab switch
// or a newer request does.
type CancelledEvent struct {
	What Kind
	Gen  uint64
}

func (e CancelledEvent) Kind() Kind         { return e.What }
func (e CancelledEvent) Generation() uint64 { return e.Gen }

// Apply folds an event into the state. It is the only method a worker's
// goroutine calls, through a publisher that marshals to the UI thread.
func (m *Model) Apply(event Event) {
	if event == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.applied == nil {
		m.applied = make(map[Kind]uint64)
	}

	// A collection's steps are ordered by generation: one a newer
	// collection superseded may still be in flight, and applying it would
	// put older rows on screen as the current answer. A generation of zero
	// is a step that carries none, which is applied as it comes.
	if generation := event.Generation(); generation != 0 {
		kind := event.Kind()
		if generation < m.applied[kind] {
			return
		}
		m.applied[kind] = generation
	}

	switch e := event.(type) {
	case StartedEvent:
		m.startLoading(e.What)
	case OverviewLoadedEvent:
		m.overview.Apply(e.Result)
	case ProcessesLoadedEvent:
		m.applyProcesses(e.Result, 0, false, e.Connections)
	case ProcessDetailLoadedEvent:
		m.applyProcessDetail(e.Result)
	case PortsLoadedEvent:
		if e.Processes != nil {
			m.applyProcesses(*e.Processes, e.ProcessesGen, true, nil)
		}
		m.ports.Apply(e.Result)
		m.prunePortSelection()
	case ConnectionsLoadedEvent:
		m.connections.Apply(e.Result)
		m.pruneConnectionSelection()
	case FilesLoadedEvent:
		m.files.Apply(e.Result)
		m.pruneFileSelection()
	case HandlesLoadedEvent:
		m.handles.Apply(e.Result)
		m.pruneHandleSelection()
	case FailedEvent:
		m.fail(e.What, e.Err)
	case CancelledEvent:
		m.cancel(e.What)
	}
}

// applyProcesses installs a process list, either the processes section's own
// collection or the summary the ports collection carried. A generation of
// zero means the event's kind ordered it already; the embedded summary is
// ordered here against the section's own collections.
func (m *Model) applyProcesses(result domain.Result[[]domain.Process], generation uint64, summary bool, connections map[int32]int) {
	if generation != 0 {
		if generation < m.applied[KindProcesses] {
			return
		}
		m.applied[KindProcesses] = generation
	}
	// The ports collection carries a summary: identity, name and counters,
	// but no owner, parent, state or command line. Replacing a table with it
	// blanked those columns until the next full read; the newer counters are
	// applied onto the richer rows instead, and a process that appeared
	// since that read keeps what the summary could tell.
	if summary && !m.processesSummary && len(m.processes.Rows) > 0 {
		result.Data = mergeProcessSummaries(result.Data, m.processes.Rows)
		summary = false
	}
	m.processes.Apply(result)
	m.processesSummary = summary
	m.processConnections = connections
	// A list is the newest answer for every process it holds: the full reads
	// kept for the card and the confirmation describe rows that just
	// replaced them, and a PID reused by another program would answer with
	// the old command line.
	m.processDetails = nil
	m.processDetailAsked = ""
	m.pruneProcessSelection()
}

// mergeProcessSummaries keeps the fields the summary scan does not read.
// The summary is authoritative for which processes exist and for their
// counters; the row it updates keeps the owner, parent, state and command
// line it was read with. A name that differs means the PID now belongs to
// another program, and none of that describes it.
func mergeProcessSummaries(incoming, current []domain.Process) []domain.Process {
	byPID := make(map[int32]domain.Process, len(current))
	for _, row := range current {
		byPID[row.PID] = row
	}
	merged := make([]domain.Process, len(incoming))
	for i, row := range incoming {
		if old, ok := byPID[row.PID]; ok && old.Name == row.Name {
			row.PPID = old.PPID
			row.Cmdline = old.Cmdline
			row.Username = old.Username
			row.Threads = old.Threads
			row.Status = old.Status
			row.StartTime = old.StartTime
		}
		merged[i] = row
	}
	return merged
}

// applyProcessDetail keeps a full read for the row it belongs to. A process
// that vanished has no row to describe, which the list's next collection
// shows; the failure needs no place on the page.
func (m *Model) applyProcessDetail(result domain.Result[*domain.Process]) {
	if result.Data == nil {
		return
	}
	process := *result.Data
	identity := processIdentity(process)
	// A detail read can land after the list that asked for it was replaced.
	// The read describes a row only while that row, same process and same
	// start, is still in the list; a PID reuse would otherwise leave an old
	// program's details under an identity the page no longer shows.
	inList := false
	for _, row := range m.processes.Rows {
		if processIdentity(row) == identity {
			inList = true
			break
		}
	}
	if !inList {
		return
	}
	if m.processDetails == nil {
		m.processDetails = make(map[string]domain.Process)
	}
	m.processDetails[identity] = process
}

func (m *Model) startLoading(kind Kind) {
	switch kind {
	case KindOverview:
		m.overview.StartLoading()
	case KindProcesses:
		m.processes.StartLoading()
	case KindPorts:
		m.ports.StartLoading()
	case KindConnections:
		m.connections.StartLoading()
	case KindFiles:
		m.files.StartLoading()
	case KindHandles:
		m.handles.StartLoading()
	}
}

func (m *Model) fail(kind Kind, err error) {
	switch kind {
	case KindOverview:
		m.overview.Fail(err)
	case KindProcesses:
		m.processes.Fail(err)
	case KindPorts:
		m.ports.Fail(err)
	case KindConnections:
		m.connections.Fail(err)
	case KindFiles:
		m.files.Fail(err)
	case KindHandles:
		m.handles.Fail(err)
	}
}

func (m *Model) cancel(kind Kind) {
	switch kind {
	case KindOverview:
		m.overview.Cancel()
	case KindProcesses:
		m.processes.Cancel()
	case KindPorts:
		m.ports.Cancel()
	case KindConnections:
		m.connections.Cancel()
	case KindFiles:
		m.files.Cancel()
	case KindHandles:
		m.handles.Cancel()
	}
}

// Pruning keeps a selection honest after a refresh: an item that no longer
// exists clears the selection, so the details panel never describes a row
// that is not there.

func (m *Model) pruneProcessSelection() {
	if m.selectedProcess == "" {
		return
	}
	for _, process := range m.processes.Rows {
		if processIdentity(process) == m.selectedProcess {
			return
		}
	}
	m.selectedProcess = ""
}

func (m *Model) prunePortSelection() {
	if m.selectedPort == "" {
		return
	}
	for _, port := range m.ports.Rows {
		if portIdentity(port) == m.selectedPort {
			return
		}
	}
	m.selectedPort = ""
}

func (m *Model) pruneConnectionSelection() {
	if m.selectedConnection == "" {
		return
	}
	for _, connection := range m.connections.Rows {
		if connectionIdentity(connection) == m.selectedConnection {
			return
		}
	}
	m.selectedConnection = ""
}

func (m *Model) pruneFileSelection() {
	if m.selectedFile == "" {
		return
	}
	for _, owner := range m.files.Rows {
		if fileIdentity(owner) == m.selectedFile {
			return
		}
	}
	m.selectedFile = ""
}

func (m *Model) pruneHandleSelection() {
	if m.selectedHandle == "" {
		return
	}
	for _, handle := range m.handles.Rows {
		if handleIdentity(handle) == m.selectedHandle {
			return
		}
	}
	m.selectedHandle = ""
}
