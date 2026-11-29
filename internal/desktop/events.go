package desktop

import "syskit/internal/domain"

// Kind is one thing the app collects. Each kind collects on its own: asking
// for ports never waits for processes, and a failure of one is not a
// failure of the other.
type Kind int

const (
	KindOverview Kind = iota
	KindProcesses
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
type ProcessesLoadedEvent struct {
	Gen    uint64
	Result domain.Result[[]domain.Process]
}

func (e ProcessesLoadedEvent) Kind() Kind         { return KindProcesses }
func (e ProcessesLoadedEvent) Generation() uint64 { return e.Gen }

// PortsLoadedEvent carries a collected port list.
type PortsLoadedEvent struct {
	Gen    uint64
	Result domain.Result[[]domain.Port]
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
		m.processes.Apply(e.Result)
		m.pruneProcessSelection()
	case PortsLoadedEvent:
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
