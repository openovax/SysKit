package desktop

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// fakeSystem is a platform adapter under the test's control: it can block,
// fail, or answer, and it counts the calls that reached it.
type fakeSystem struct {
	mu sync.Mutex

	processes   []domain.Process
	ports       []domain.Port
	connections []domain.Connection
	files       []domain.FileOwner
	handles     []domain.Handle

	processErr error
	portErr    error
	fileErr    error
	handleErr  error

	// processGate, when set, holds ListProcesses until it is closed.
	processGate chan struct{}

	processCalls  int
	tableCalls    int
	summaryCalls  int
	portCalls     int
	fileCalls     int
	handleCalls   int
	lastFilePath  string
	lastFilePID   int32
	lastHandlePID int32
}

func (s *fakeSystem) ListProcesses(ctx context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	s.processCalls++
	gate := s.processGate
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.processErr != nil {
		return nil, s.processErr
	}
	return append([]domain.Process(nil), s.processes...), nil
}

// ListProcessTable is the columns read the process page collects through:
// the same rows as the full read, without the command line and the thread
// count that no column shows.
func (s *fakeSystem) ListProcessTable(ctx context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	s.tableCalls++
	gate := s.processGate
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.processErr != nil {
		return nil, s.processErr
	}
	return append([]domain.Process(nil), s.processes...), nil
}

// ListProcessSummaries is the ranking-fields read, which the ports page's
// tree and the overview collect through when the platform offers it.
func (s *fakeSystem) ListProcessSummaries(context.Context) ([]domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.summaryCalls++
	return append([]domain.Process(nil), s.processes...), nil
}

func (s *fakeSystem) GetProcess(_ context.Context, pid int32) (*domain.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, process := range s.processes {
		if process.PID == pid {
			copied := process
			return &copied, nil
		}
	}
	return nil, domain.ErrProcessNotFound
}

func (s *fakeSystem) KillProcess(context.Context, int32) error { return domain.ErrUnsupported }

func (s *fakeSystem) TerminateProcess(context.Context, int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

func (s *fakeSystem) ListPorts(context.Context) ([]domain.Port, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.portCalls++
	if s.portErr != nil {
		return nil, s.portErr
	}
	return append([]domain.Port(nil), s.ports...), nil
}

func (s *fakeSystem) ListConnections(context.Context) ([]domain.Connection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.Connection(nil), s.connections...), nil
}

func (s *fakeSystem) FindFileOwners(_ context.Context, path string) ([]domain.FileOwner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileCalls++
	s.lastFilePath = path
	if s.fileErr != nil {
		return nil, s.fileErr
	}
	return append([]domain.FileOwner(nil), s.files...), nil
}

func (s *fakeSystem) FindProcessFiles(_ context.Context, pid int32) ([]domain.FileOwner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileCalls++
	s.lastFilePID = pid
	if s.fileErr != nil {
		return nil, s.fileErr
	}
	return append([]domain.FileOwner(nil), s.files...), nil
}

// The counters and inputs below are read by tests while a collection may
// still be running, so they are read under the same lock the collectors
// write them with.

// processScanCount is every read of the process list, whichever fields it
// asked for: what a test that only cares that the page collected reads.
func (s *fakeSystem) processScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processCalls + s.tableCalls
}

func (s *fakeSystem) fullScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processCalls
}

func (s *fakeSystem) tableScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tableCalls
}

func (s *fakeSystem) summaryScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summaryCalls
}

func (s *fakeSystem) portScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.portCalls
}

func (s *fakeSystem) fileScan() (path string, pid int32, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastFilePath, s.lastFilePID, s.fileCalls
}

func (s *fakeSystem) handleScan() (pid int32, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastHandlePID, s.handleCalls
}

func (s *fakeSystem) setProcessErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processErr = err
}

func (s *fakeSystem) setGate(gate chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processGate = gate
}

func (s *fakeSystem) ListProcessHandles(_ context.Context, pid int32) ([]domain.Handle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handleCalls++
	s.lastHandlePID = pid
	if s.handleErr != nil {
		return nil, s.handleErr
	}
	return append([]domain.Handle(nil), s.handles...), nil
}

var _ ports.System = (*fakeSystem)(nil)

// recorder collects published events, so a test can wait for one.
type recorder struct {
	mu     sync.Mutex
	events []Event
	notify chan struct{}
}

func newRecorder() *recorder {
	return &recorder{notify: make(chan struct{}, 64)}
}

func (r *recorder) publish(event Event) {
	r.mu.Lock()
	r.events = append(r.events, event)
	r.mu.Unlock()
	select {
	case r.notify <- struct{}{}:
	default:
	}
}

func (r *recorder) all() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

// mark is the number of events published so far: a test waits for what
// comes after it, so an earlier answer cannot satisfy a later question.
func (r *recorder) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

// waitFor waits until an event after from matches the predicate.
func (r *recorder) waitFor(t *testing.T, from int, describe string, match func(Event) bool) Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		events := r.all()
		for _, event := range events[min(from, len(events)):] {
			if match(event) {
				return event
			}
		}
		select {
		case <-r.notify:
		case <-deadline:
			t.Fatalf("no %s event after %d; got %d events: %v", describe, from, len(events), events)
		}
	}
}

func newTestController(t *testing.T) (*Controller, *fakeSystem, *recorder) {
	t.Helper()
	system := &fakeSystem{
		processes: testProcesses(),
		ports:     []domain.Port{{Protocol: "tcp", LocalAddr: "127.0.0.1", LocalPort: 8080, PID: 10, Process: "node"}},
	}
	recorder := newRecorder()
	controller := NewController(app.NewContainerWithSystem(system), recorder.publish)
	controller.SetTimeout(500 * time.Millisecond)
	return controller, system, recorder
}

// isLoaded matches the event that carries a collected result, which is
// neither its start nor its failure.
func isLoaded(kind Kind) func(Event) bool {
	return func(event Event) bool {
		switch event.(type) {
		case OverviewLoadedEvent, ProcessesLoadedEvent, PortsLoadedEvent,
			ConnectionsLoadedEvent, FilesLoadedEvent, HandlesLoadedEvent:
			return event.Kind() == kind
		}
		return false
	}
}

func TestRefreshPublishesStartedThenTheResult(t *testing.T) {
	controller, _, recorder := newTestController(t)
	controller.Refresh(context.Background(), KindProcesses)

	loaded, ok := recorder.waitFor(t, 0, "processes loaded", isLoaded(KindProcesses)).(ProcessesLoadedEvent)
	if !ok {
		t.Fatal("the loaded event is not a ProcessesLoadedEvent")
	}
	if len(loaded.Result.Data) != 3 {
		t.Errorf("%d rows, want 3", len(loaded.Result.Data))
	}
	events := recorder.all()
	if _, ok := events[0].(StartedEvent); !ok {
		t.Errorf("first event is %T, want StartedEvent first", events[0])
	}
}

func TestAPortsRefreshReadsTheProcessesOnceAndCarriesThem(t *testing.T) {
	controller, system, recorder := newTestController(t)
	controller.Refresh(context.Background(), KindPorts)

	loaded, ok := recorder.waitFor(t, 0, "ports loaded", isLoaded(KindPorts)).(PortsLoadedEvent)
	if !ok {
		t.Fatal("the loaded event is not a PortsLoadedEvent")
	}
	// The tree names and groups the owners, so the process summary travels
	// with the ports: a second collection for the same list would read the
	// machine twice.
	if loaded.Processes == nil {
		t.Fatal("the ports answer carries no process list for the tree")
	}
	if got := len(loaded.Processes.Data); got != 3 {
		t.Errorf("%d processes with the ports, want 3", got)
	}
	if loaded.ProcessesGen == 0 {
		t.Error("the carried list has no generation to order it by")
	}
	if got := system.summaryScanCount(); got != 1 {
		t.Errorf("%d summary scans for one ports refresh, want 1", got)
	}
	if got := system.processScanCount(); got != 0 {
		t.Errorf("%d full scans for a ports refresh, want none", got)
	}
}

func TestTheProcessPageReadsTheTableUnlessItSearches(t *testing.T) {
	controller, system, recorder := newTestController(t)

	// The table's columns read names, parents, owners and counters, not
	// command lines, so the periodic read skips the two fields only a
	// details card and a confirmation show.
	controller.RefreshProcesses(context.Background(), "")
	recorder.waitFor(t, 0, "table loaded", isLoaded(KindProcesses))
	if got := system.tableScanCount(); got != 1 {
		t.Errorf("%d table reads for a plain refresh, want 1", got)
	}
	if got := system.fullScanCount(); got != 0 {
		t.Errorf("%d full reads for a plain refresh, want none", got)
	}

	// A search matches the command line, which the table's read leaves out:
	// the page with text asks for the whole list.
	from := recorder.mark()
	controller.RefreshProcesses(context.Background(), "node")
	recorder.waitFor(t, from, "search loaded", isLoaded(KindProcesses))
	if got := system.fullScanCount(); got != 1 {
		t.Errorf("%d full reads for a search, want 1", got)
	}
	if got := system.tableScanCount(); got != 1 {
		t.Errorf("%d table reads after a search, want the one before it", got)
	}
}

func TestAProcessDetailReadAnswersWithTheWholeProcess(t *testing.T) {
	controller, system, recorder := newTestController(t)
	system.mu.Lock()
	system.processes[0].Cmdline = "node --inspect server.js"
	system.mu.Unlock()

	controller.RefreshProcessDetail(context.Background(), "10")
	event, ok := recorder.waitFor(t, 0, "process detail", func(e Event) bool {
		_, ok := e.(ProcessDetailLoadedEvent)
		return ok
	}).(ProcessDetailLoadedEvent)
	if !ok {
		t.Fatal("the published event is not a ProcessDetailLoadedEvent")
	}
	if event.Result.Data == nil || event.Result.Data.PID != 10 {
		t.Fatalf("detail = %#v, want PID 10", event.Result.Data)
	}
	// The read is the one that carries the fields the table leaves out.
	if event.Result.Data.Cmdline != "node --inspect server.js" {
		t.Errorf("cmdline = %q, want the full read's", event.Result.Data.Cmdline)
	}
}

func TestAProcessDetailReadOfANonsensePIDFails(t *testing.T) {
	controller, _, recorder := newTestController(t)
	controller.RefreshProcessDetail(context.Background(), "nonsense")
	event := recorder.waitFor(t, 0, "invalid pid failure", func(e Event) bool {
		failed, ok := e.(FailedEvent)
		return ok && failed.What == KindProcessDetail
	}).(FailedEvent)
	if !errors.Is(event.Err, ErrInvalidPID) {
		t.Errorf("error %v, want ErrInvalidPID", event.Err)
	}
}

func TestApplyOfACollectedEventFillsTheModel(t *testing.T) {
	controller, _, recorder := newTestController(t)
	model := NewModel()
	controller.Refresh(context.Background(), KindPorts)
	event := recorder.waitFor(t, 0, "ports loaded", isLoaded(KindPorts))

	model.Apply(event)
	rows := model.PortRows()
	if len(rows) != 1 || rows[0].Port.LocalPort != 8080 {
		t.Fatalf("rows %+v, want the collected port", rows)
	}
	if section := model.Ports(); section.State != StateReady || !section.Loaded {
		t.Errorf("state %q loaded %v, want ready and loaded", section.State, section.Loaded)
	}
}

// A Model built as a field rather than by NewModel still takes events: the
// generation table is made on first use.
func TestAZeroModelAppliesAnEvent(t *testing.T) {
	var model Model
	model.Apply(ProcessesLoadedEvent{
		Gen:    1,
		Result: domain.Result[[]domain.Process]{Complete: true, Data: []domain.Process{{PID: 10, Name: "node"}}},
	})
	if got := model.Processes(); got.State != StateReady {
		t.Fatalf("state %q, want ready", got.State)
	}
}

func TestANewerRefreshSupersedesAnOlderOne(t *testing.T) {
	controller, system, recorder := newTestController(t)
	gate := make(chan struct{})
	system.mu.Lock()
	system.processGate = gate
	system.mu.Unlock()

	controller.Refresh(context.Background(), KindProcesses)
	recorder.waitFor(t, 0, "first started", func(e Event) bool {
		started, ok := e.(StartedEvent)
		return ok && started.What == KindProcesses
	})

	// Release the platform and ask again: the first collection is
	// cancelled, so only the second answer is published.
	system.mu.Lock()
	system.processGate = nil
	system.mu.Unlock()
	close(gate)
	from := recorder.mark()
	controller.Refresh(context.Background(), KindProcesses)

	loaded := recorder.waitFor(t, from, "processes loaded", isLoaded(KindProcesses)).(ProcessesLoadedEvent)
	// Everything published after the second request carries its
	// generation: the superseded collection says nothing.
	time.Sleep(100 * time.Millisecond)
	for _, event := range recorder.all()[from:] {
		if event.Generation() != loaded.Gen {
			t.Errorf("published %T of generation %d, want only generation %d",
				event, event.Generation(), loaded.Gen)
		}
	}
}

func TestCancelStopsACollectionAndSaysSo(t *testing.T) {
	controller, system, recorder := newTestController(t)
	gate := make(chan struct{})
	system.mu.Lock()
	system.processGate = gate
	system.mu.Unlock()
	defer close(gate)

	controller.Refresh(context.Background(), KindProcesses)
	recorder.waitFor(t, 0, "started", func(e Event) bool { return e.Kind() == KindProcesses })
	from := recorder.mark()
	controller.Cancel(KindProcesses)

	event := recorder.waitFor(t, from, "cancelled", func(e Event) bool {
		cancelled, ok := e.(CancelledEvent)
		return ok && cancelled.What == KindProcesses
	})
	if event.Generation() == 0 {
		t.Error("the cancelled event has no generation")
	}

	model := NewModel()
	model.Apply(event)
	if section := model.Processes(); section.State != StateCancelled {
		t.Errorf("state %q, want cancelled", section.State)
	}
}

func TestTimeoutIsReportedAsAFailure(t *testing.T) {
	controller, system, recorder := newTestController(t)
	controller.SetTimeout(50 * time.Millisecond)
	gate := make(chan struct{})
	system.setGate(gate)
	defer close(gate)

	controller.Refresh(context.Background(), KindProcesses)
	event := recorder.waitFor(t, 0, "failure", func(e Event) bool {
		_, ok := e.(FailedEvent)
		return ok
	}).(FailedEvent)
	if !errors.Is(event.Err, context.DeadlineExceeded) {
		t.Errorf("error %v, want a deadline", event.Err)
	}
}

func TestPlatformFailureIsReported(t *testing.T) {
	controller, system, recorder := newTestController(t)
	system.setProcessErr(domain.ErrPermissionDenied)

	controller.Refresh(context.Background(), KindProcesses)
	event := recorder.waitFor(t, 0, "failure", func(e Event) bool {
		failed, ok := e.(FailedEvent)
		return ok && failed.What == KindProcesses
	}).(FailedEvent)
	if !errors.Is(event.Err, domain.ErrPermissionDenied) {
		t.Errorf("error %v, want permission denied", event.Err)
	}
}

func TestFileQueryValidatesItsInput(t *testing.T) {
	controller, system, recorder := newTestController(t)
	controller.SetTimeout(time.Second)

	controller.RefreshFiles(context.Background(), FileQuery{Mode: FileQueryOwners, Path: "   "})
	event := recorder.waitFor(t, 0, "blank path failure", func(e Event) bool {
		_, ok := e.(FailedEvent)
		return ok
	}).(FailedEvent)
	if !errors.Is(event.Err, ErrNoPath) {
		t.Errorf("error %v, want ErrNoPath", event.Err)
	}
	if _, _, calls := system.fileScan(); calls != 0 {
		t.Errorf("%d file scans for a blank path, want none", calls)
	}

	from := recorder.mark()
	controller.RefreshHandles(context.Background(), "nonsense")
	event = recorder.waitFor(t, from, "invalid pid failure", func(e Event) bool {
		failed, ok := e.(FailedEvent)
		return ok && failed.What == KindHandles
	}).(FailedEvent)
	if !errors.Is(event.Err, ErrInvalidPID) {
		t.Errorf("error %v, want ErrInvalidPID", event.Err)
	}
}

func TestFileQueriesReachTheRightProvider(t *testing.T) {
	controller, system, recorder := newTestController(t)
	controller.SetTimeout(time.Second)

	from := recorder.mark()
	controller.RefreshFiles(context.Background(), FileQuery{Mode: FileQueryOwners, Path: "/tmp/x"})
	recorder.waitFor(t, from, "owners", isLoaded(KindFiles))
	if path, _, _ := system.fileScan(); path != "/tmp/x" {
		t.Errorf("scanned %q, want /tmp/x", path)
	}

	from = recorder.mark()
	controller.RefreshFiles(context.Background(), FileQuery{Mode: FileQueryProcess, PID: "42"})
	recorder.waitFor(t, from, "process files", isLoaded(KindFiles))
	if _, pid, _ := system.fileScan(); pid != 42 {
		t.Errorf("scanned PID %d, want 42", pid)
	}

	from = recorder.mark()
	controller.RefreshHandles(context.Background(), "42")
	recorder.waitFor(t, from, "handles", isLoaded(KindHandles))
	if pid, _ := system.handleScan(); pid != 42 {
		t.Errorf("handles of PID %d, want 42", pid)
	}
}

func TestOverviewCollectsOnce(t *testing.T) {
	controller, system, recorder := newTestController(t)
	controller.SetTimeout(time.Second)
	controller.Refresh(context.Background(), KindOverview)

	event := recorder.waitFor(t, 0, "overview", isLoaded(KindOverview)).(OverviewLoadedEvent)
	if event.Result.Data.Processes != 3 {
		t.Errorf("%d processes, want 3", event.Result.Data.Processes)
	}
	if calls := system.portScanCount(); calls != 1 {
		t.Errorf("%d port scans, want 1", calls)
	}
}

func TestCancelAllStopsEveryCollection(t *testing.T) {
	controller, system, recorder := newTestController(t)
	gate := make(chan struct{})
	system.setGate(gate)
	defer close(gate)

	// Two kinds that run apart: a ports collection supersedes the process
	// read it carries, so pairing it with processes would leave one
	// collection, not two.
	controller.Refresh(context.Background(), KindProcesses)
	controller.Refresh(context.Background(), KindOverview)
	from := recorder.mark()
	controller.CancelAll()

	for _, kind := range []Kind{KindProcesses, KindOverview} {
		recorder.waitFor(t, from, kind.String()+" cancelled", func(e Event) bool {
			cancelled, ok := e.(CancelledEvent)
			return ok && cancelled.What == kind
		})
	}
}

func TestCancelledParentPublishesNothing(t *testing.T) {
	controller, _, recorder := newTestController(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	controller.Refresh(ctx, KindProcesses)

	time.Sleep(100 * time.Millisecond)
	for _, event := range recorder.all() {
		t.Errorf("event %T published for a cancelled caller", event)
	}
}

// A ports read supersedes the processes collection it carries, and a
// superseded worker publishes nothing. When the ports read itself fails,
// nothing else would ever end that collection: the processes section kept
// saying it was refreshing, and the page's clock skipped every tick,
// waiting for an answer that would never come.
func TestAPortsReadReleasesTheProcessesItReplaced(t *testing.T) {
	controller, system, recorder := newTestController(t)

	model := NewModel()
	model.Apply(ProcessesLoadedEvent{Gen: 1, Result: domain.Result[[]domain.Process]{
		Data: testProcesses(), Complete: true, CollectedAt: time.Now(),
	}})

	// A processes read that will not finish on its own.
	gate := make(chan struct{})
	defer close(gate)
	system.setGate(gate)
	system.mu.Lock()
	system.portErr = errors.New("ports unavailable")
	system.mu.Unlock()

	from := recorder.mark()
	controller.Refresh(context.Background(), KindProcesses)
	started := recorder.waitFor(t, from, "the processes read to start", func(e Event) bool {
		s, ok := e.(StartedEvent)
		return ok && s.What == KindProcesses
	})
	model.Apply(started)
	if !model.Processes().Refreshing {
		t.Fatal("a refresh of a loaded section does not read as in flight")
	}

	from = recorder.mark()
	controller.Refresh(context.Background(), KindPorts)
	recorder.waitFor(t, from, "the ports read to fail", func(e Event) bool {
		f, ok := e.(FailedEvent)
		return ok && f.What == KindPorts
	})
	for _, event := range recorder.all() {
		model.Apply(event)
	}

	if model.Processes().Refreshing {
		t.Fatal("the withdrawn processes read still reads as in flight")
	}
	if got := model.Processes().State; got != StateReady {
		t.Errorf("section state %q, want ready: its rows were not taken away", got)
	}
}
