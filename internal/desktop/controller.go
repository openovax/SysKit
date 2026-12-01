package desktop

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
)

// Input errors the app reports to the person typing, not failures of the
// system it inspects.
var (
	// ErrInvalidPID reports a process ID that is not a positive integer.
	ErrInvalidPID = errors.New("invalid PID: must be a positive integer")
	// ErrNoPath reports a file query with no path.
	ErrNoPath = errors.New("no file path given")
)

// Controller runs collections for the model. It owns the goroutines and the
// cancellation, and knows nothing about windows: the app hands it a
// publisher that marshals an event to whatever thread draws.
//
// One collection per kind runs at a time. Asking again supersedes it: the
// older collection is cancelled and its answer dropped, so that a slow scan
// of an hour ago cannot replace a fresh one.
type Controller struct {
	services *app.Container
	publish  func(Event)
	timeout  time.Duration

	mu         sync.Mutex
	generation map[Kind]uint64
	cancel     map[Kind]context.CancelFunc
}

// NewController returns a controller over the shared services. publish is
// called from a worker goroutine once per event; it must be safe to call
// from any goroutine.
func NewController(services *app.Container, publish func(Event)) *Controller {
	if services == nil {
		panic("desktop: NewController without services")
	}
	if publish == nil {
		panic("desktop: NewController without a publisher")
	}
	return &Controller{
		services:   services,
		publish:    publish,
		timeout:    DefaultCollectionTimeout,
		generation: make(map[Kind]uint64),
		cancel:     make(map[Kind]context.CancelFunc),
	}
}

// Services returns the container the controller collects with. The view
// uses it for the actions that are not collections, such as ending a
// process, so that the whole app still shares one set of services.
func (c *Controller) Services() *app.Container { return c.services }

// DefaultCollectionTimeout bounds one collection. A scan that has not
// answered in this long is a scan the user would have given up on, and a
// status line saying so beats a spinner forever.
const DefaultCollectionTimeout = 15 * time.Second

// SetTimeout bounds each collection.
func (c *Controller) SetTimeout(timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timeout = timeout
}

// Refresh starts a collection of one kind and returns at once. The result
// arrives as an event.
//
// The context is the app's: cancelling it, as when the window closes, stops
// every collection in flight.
func (c *Controller) Refresh(ctx context.Context, kind Kind) {
	c.refresh(ctx, kind, FileQuery{}, "", "")
}

// RefreshProcesses collects the process table with the fields its columns
// show.
//
// A search reads command lines, which the table's periodic scan leaves
// out, so a page with search text asks for the whole list instead. The
// text is the one the caller shows, not the one collected with: the rows
// that land answer the question the person is typing.
func (c *Controller) RefreshProcesses(ctx context.Context, search string) {
	c.refresh(ctx, KindProcesses, FileQuery{}, "", search)
}

// RefreshProcessDetail reads one process in full, for the details card and
// the termination confirmation: the command line and thread count the
// table's list does not carry.
func (c *Controller) RefreshProcessDetail(ctx context.Context, pid string) {
	c.refresh(ctx, KindProcessDetail, FileQuery{}, pid, "")
}

// RefreshFiles collects the Files page's question: who owns a path, or
// what a process holds open.
func (c *Controller) RefreshFiles(ctx context.Context, query FileQuery) {
	c.refresh(ctx, KindFiles, query, "", "")
}

// RefreshHandles collects the handles of one process.
func (c *Controller) RefreshHandles(ctx context.Context, pid string) {
	c.refresh(ctx, KindHandles, FileQuery{}, pid, "")
}

// Cancel stops the collection of one kind, if one runs, and reports the
// withdrawal so that the page stops saying it is loading.
//
// The report is published here rather than by the collection's goroutine:
// cancelling is what makes that generation stale, and a stale collection
// publishes nothing, so the state would otherwise stay "loading" for a
// question nobody is asking any more.
func (c *Controller) Cancel(kind Kind) {
	c.mu.Lock()
	cancel, running := c.cancel[kind]
	var generation uint64
	if running {
		delete(c.cancel, kind)
		c.generation[kind]++
		generation = c.generation[kind]
	}
	c.mu.Unlock()
	if !running {
		return
	}
	cancel()
	c.publish(CancelledEvent{What: kind, Gen: generation})
}

// CancelAll stops every collection, as a window that is closing does.
func (c *Controller) CancelAll() {
	c.mu.Lock()
	cancelled := make(map[Kind]uint64, len(c.cancel))
	cancelFns := make([]context.CancelFunc, 0, len(c.cancel))
	for kind := range c.cancel {
		cancelFns = append(cancelFns, c.cancel[kind])
		delete(c.cancel, kind)
		c.generation[kind]++
		cancelled[kind] = c.generation[kind]
	}
	c.mu.Unlock()
	for _, cancel := range cancelFns {
		cancel()
	}
	for kind, generation := range cancelled {
		c.publish(CancelledEvent{What: kind, Gen: generation})
	}
}

// supersedeLocked starts a new generation for a kind and cancels the
// collection that was running, reporting whether there was one. The
// caller holds the lock.
func (c *Controller) supersedeLocked(kind Kind) (uint64, bool) {
	cancel, running := c.cancel[kind]
	if running {
		cancel()
		delete(c.cancel, kind)
	}
	c.generation[kind]++
	return c.generation[kind], running
}

// current reports whether a generation is still the newest for its kind,
// which decides whether its answer may be published.
func (c *Controller) current(kind Kind, generation uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation[kind] == generation
}

// finish forgets a collection's cancel function once it ends, so that a
// later Cancel does not cancel nothing twice.
func (c *Controller) finish(kind Kind, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation[kind] != generation {
		return
	}
	delete(c.cancel, kind)
}

func (c *Controller) refresh(parent context.Context, kind Kind, file FileQuery, pid, search string) {
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return
	}

	c.mu.Lock()
	generation, _ := c.supersedeLocked(kind)
	// The ports collection reads the process list to name the port owners,
	// so it supersedes the processes section too: the summary it carries is
	// the newest answer, and an older full read of the page must not land
	// after it. The generation orders that answer against the section's own
	// collections.
	processesGeneration, processesRunning := uint64(0), false
	if kind == KindPorts {
		processesGeneration, processesRunning = c.supersedeLocked(KindProcesses)
	}
	timeout := c.timeout
	ctx, cancel := context.WithTimeout(parent, timeout)
	c.cancel[kind] = cancel
	c.mu.Unlock()

	c.publish(StartedEvent{What: kind, Gen: generation})
	if processesRunning {
		// The processes collection this read replaces is withdrawn, and a
		// superseded worker publishes nothing: saying so on its behalf is
		// what lets the page stop waiting for an answer that will not come.
		c.publish(CancelledEvent{What: KindProcesses, Gen: processesGeneration})
	}

	go func() {
		defer c.finish(kind, generation)
		defer cancel()

		event := c.collect(ctx, kind, generation, processesGeneration, file, pid, search)
		if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(ctxErr, context.Canceled) {
			// The deadline that ended the collection is the reason to
			// report, even when the collector returned its own error.
			event = FailedEvent{What: kind, Gen: generation, Err: ctxErr}
		}
		if !c.current(kind, generation) {
			return
		}
		if ports, ok := event.(PortsLoadedEvent); ok && ports.Processes != nil {
			if !c.current(KindProcesses, ports.ProcessesGen) {
				// A newer processes collection answered while this one ran;
				// the ports still apply, the older summary does not.
				ports.Processes = nil
				event = ports
			}
		}
		c.publish(event)
	}()
}

// collect asks the services for one kind and returns the event to publish.
// It never returns nil. processesGeneration orders the process summary the
// ports collection carries; it is zero for every other kind. search is the
// process page's search text, which decides whether the list has to carry
// command lines.
func (c *Controller) collect(ctx context.Context, kind Kind, generation, processesGeneration uint64, file FileQuery, pid, search string) Event {
	switch kind {
	case KindOverview:
		result, err := c.services.Overview.Overview(ctx)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return OverviewLoadedEvent{Gen: generation, Result: result}

	case KindProcesses:
		read := c.services.Processes.ListProcessTable
		if strings.TrimSpace(search) != "" {
			// A search matches the command line, which the table's scan
			// leaves out: a page with text asks for the whole list.
			read = c.services.Processes.ListProcesses
		}
		result, err := read(ctx)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		// The table's network column counts each process's connections, so
		// the list travels with that count. A failed connection read costs the
		// column its number, not the rows: the count is nil and the column
		// says unknown.
		var connections map[int32]int
		if listed, connErr := c.services.Network.ListConnections(ctx); connErr == nil {
			connections = countConnections(listed.Data)
		}
		return ProcessesLoadedEvent{Gen: generation, Result: result, Connections: connections}

	case KindProcessDetail:
		parsed, parseErr := parsePID(pid)
		if parseErr != nil {
			return FailedEvent{What: kind, Gen: generation, Err: parseErr}
		}
		result, err := c.services.Processes.GetProcess(ctx, parsed)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return ProcessDetailLoadedEvent{Gen: generation, Result: result}

	case KindPorts:
		both, err := c.services.Network.ListPortsWithProcesses(ctx)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return PortsLoadedEvent{
			Gen:          generation,
			Result:       both.Ports,
			Processes:    both.Processes,
			ProcessesGen: processesGeneration,
		}

	case KindConnections:
		result, err := c.services.Network.ListConnections(ctx)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return ConnectionsLoadedEvent{Gen: generation, Result: result}

	case KindFiles:
		if file.Mode == FileQueryProcess {
			parsed, parseErr := parsePID(file.PID)
			if parseErr != nil {
				return FailedEvent{What: kind, Gen: generation, Err: parseErr}
			}
			result, err := c.services.Files.ListProcessFiles(ctx, parsed)
			if err != nil {
				return c.failure(kind, generation, err)
			}
			return FilesLoadedEvent{Gen: generation, Result: result}
		}
		if strings.TrimSpace(file.Path) == "" {
			return FailedEvent{What: kind, Gen: generation, Err: ErrNoPath}
		}
		result, err := c.services.Files.FindOwners(ctx, file.Path)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return FilesLoadedEvent{Gen: generation, Result: result}

	case KindHandles:
		parsed, parseErr := parsePID(pid)
		if parseErr != nil {
			return FailedEvent{What: kind, Gen: generation, Err: parseErr}
		}
		result, err := c.services.Handles.ListProcessHandles(ctx, parsed)
		if err != nil {
			return c.failure(kind, generation, err)
		}
		return HandlesLoadedEvent{Gen: generation, Result: result}

	default:
		return FailedEvent{What: kind, Gen: generation, Err: domain.ErrUnsupported}
	}
}

// failure turns a collection error into the event that reports it, keeping
// a withdrawal distinct from a failure.
func (c *Controller) failure(kind Kind, generation uint64, err error) Event {
	if isCancelled(err) {
		return CancelledEvent{What: kind, Gen: generation}
	}
	return FailedEvent{What: kind, Gen: generation, Err: err}
}

// countConnections counts the connections each process owns, by PID.
func countConnections(connections []domain.Connection) map[int32]int {
	counts := make(map[int32]int, len(connections))
	for _, connection := range connections {
		if connection.PID > 0 {
			counts[connection.PID]++
		}
	}
	return counts
}

// parsePID reads a process ID typed into the app, with the same rule the
// CLI applies: a positive int32.
func parsePID(text string) (int32, error) {
	value, err := strconv.ParseInt(text, 10, 32)
	if err != nil || value <= 0 {
		return 0, ErrInvalidPID
	}
	return int32(value), nil
}
