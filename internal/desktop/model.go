// Package desktop holds the state machine of the desktop app: what has
// been collected, what is shown, what is selected and what is searched
// for. It knows nothing about windows, so it can be tested as what it is,
// and so that the view code stays a function of this state.
package desktop

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// Tab is one page of the app.
type Tab int

const (
	TabOverview Tab = iota
	TabProcesses
	TabPorts
	TabNetwork
	// TabFiles answers both questions about resources a process holds:
	// which processes own a path, and what a process holds open. Handles
	// were a separate page that asked the second question in another
	// table; one page with a switch says it once.
	TabFiles
	// TabHosts edits the system hosts file. Its writes ask the system for
	// the privileges they need, which every other page never does.
	TabHosts
	// TabSSH lists the user's ssh keys and generates isolated ones for the
	// services they work with.
	TabSSH
	// TabSettings is the preferences page. It is last and apart from the
	// pages that inspect the machine: it configures the tool rather than
	// reporting on the system.
	TabSettings
)

// TabIDs are the sidebar's IDs, in the order they show. A tab's ID is also
// what the configuration file stores, so that a change of order does not
// change a saved preference.
var TabIDs = []string{"overview", "processes", "ports", "network", "files", "hosts", "ssh", "settings"}

// TabTitles are the sidebar's labels, in the same order as TabIDs.
var TabTitles = []string{"Overview", "Processes", "Ports", "Network", "Files", "Hosts", "SSH", "Settings"}

// ID of the tab, as the sidebar and the configuration know it.
func (t Tab) ID() string {
	if t < 0 || int(t) >= len(TabIDs) {
		return TabIDs[TabOverview]
	}
	return TabIDs[t]
}

// Title of the tab, for its heading.
func (t Tab) Title() string {
	if t < 0 || int(t) >= len(TabTitles) {
		return TabTitles[TabOverview]
	}
	return TabTitles[t]
}

// TabFromID maps a saved ID back to its tab, reporting false for an ID this
// build does not know.
func TabFromID(id string) (Tab, bool) {
	// A settings file that names "handles", from a build whose Files and
	// Handles pages were separate, opens the page that answers it.
	if id == "handles" {
		return TabFiles, true
	}
	for i, candidate := range TabIDs {
		if candidate == id {
			return Tab(i), true
		}
	}
	return TabOverview, false
}

// LoadState is how a section's last collection ended. The view tells a
// section that was never collected from one that failed: "not loaded yet"
// is not an error.
type LoadState string

const (
	StateIdle      LoadState = "idle"
	StateLoading   LoadState = "loading"
	StateReady     LoadState = "ready"
	StateFailed    LoadState = "failed"
	StateCancelled LoadState = "cancelled"
)

// Section is one collected dataset and the provenance of its last
// collection. It keeps the previous rows while a new collection runs, so a
// refresh does not blink the table empty.
type Section[T any] struct {
	Rows        []T
	State       LoadState
	Err         string
	Warnings    []string
	CollectedAt time.Time
	Complete    bool
	// Loaded is true once a collection succeeded, even an empty one, so
	// that the view can tell "no such rows" from "never asked".
	Loaded bool
	// Refreshing is true while a section that already holds rows collects
	// again: the view shows a small progress mark, not a blank table.
	Refreshing bool
}

// OverviewSection is the summary's section: one item rather than a list,
// with the same provenance, so the header can say the same thing about
// every page.
type OverviewSection struct {
	Data        domain.Overview
	State       LoadState
	Err         string
	Warnings    []string
	CollectedAt time.Time
	Complete    bool
	Loaded      bool
	// Refreshing is true while a summary that is already shown collects
	// again.
	Refreshing bool
}

// StartLoading marks the summary's collection as running, keeping the last
// summary shown.
func (s *OverviewSection) StartLoading() {
	if !s.Loaded {
		s.State = StateLoading
	}
	s.Refreshing = true
	s.Err = ""
}

// Apply replaces the summary with a successful collection.
func (s *OverviewSection) Apply(result domain.Result[domain.Overview]) {
	s.Data = result.Data
	s.State = StateReady
	s.Err = ""
	s.Warnings = append([]string(nil), result.Warnings...)
	s.CollectedAt = result.CollectedAt
	s.Complete = result.Complete
	s.Loaded = true
	s.Refreshing = false
}

// Fail records a failed collection of the summary.
func (s *OverviewSection) Fail(err error) {
	s.Refreshing = false
	s.State = StateFailed
	s.Err = errMessage(err)
	s.Warnings = nil
}

// Cancel records that the caller withdrew the summary's collection. A
// summary that already shows its figures keeps saying so: it still has the
// answer it had, and a withdrawn refresh is not a page that was cancelled.
func (s *OverviewSection) Cancel() {
	s.Refreshing = false
	if !s.Loaded {
		s.State = StateCancelled
		s.Err = ""
	}
}

// StartLoading marks a collection as running, keeping the rows it had.
func (s *Section[T]) StartLoading() {
	// Only a section with nothing yet says it is loading: one that already
	// holds rows stays ready while it collects again, so a page with data
	// does not read as clearing itself on every refresh.
	if !s.Loaded && len(s.Rows) == 0 {
		s.State = StateLoading
	}
	s.Refreshing = true
	s.Err = ""
}

// Apply replaces the rows with a successful collection.
func (s *Section[T]) Apply(result domain.Result[[]T]) {
	s.Rows = result.Data
	s.State = StateReady
	s.Err = ""
	s.Warnings = append([]string(nil), result.Warnings...)
	s.CollectedAt = result.CollectedAt
	s.Complete = result.Complete
	s.Loaded = true
	s.Refreshing = false
}

// Fail records a failed collection, keeping the rows it had: a stale table
// with a visible error beats an empty one.
func (s *Section[T]) Fail(err error) {
	s.Refreshing = false
	s.State = StateFailed
	s.Err = errMessage(err)
	s.Warnings = nil
}

// Cancel records that the caller withdrew the collection. A section that
// already shows rows keeps saying so: the rows are still the answer it
// has, and a withdrawn refresh is not a page that was cancelled.
func (s *Section[T]) Cancel() {
	s.Refreshing = false
	if !s.Loaded {
		s.State = StateCancelled
		s.Err = ""
	}
}

// SortOrder is which column a table sorts by and in which direction. The
// zero value sorts by nothing, leaving the collection's own order.
type SortOrder struct {
	Column     string
	Descending bool
}

// Toggle flips the order of a click on a column: a new column sorts
// ascending, the same column reverses.
func (o SortOrder) Toggle(column string) SortOrder {
	if o.Column == column {
		return SortOrder{Column: column, Descending: !o.Descending}
	}
	return SortOrder{Column: column}
}

// FileQueryMode says which of the two file questions the Files page asks.
type FileQueryMode int

const (
	// FileQueryOwners asks which processes hold a path open.
	FileQueryOwners FileQueryMode = iota
	// FileQueryProcess asks which files a process holds open.
	FileQueryProcess
)

// FileQuery is what the Files page is asked to collect. It is not part of
// the search box: a search filters rows that were collected, while this
// decides what to collect, because collecting is the expensive part.
type FileQuery struct {
	Mode FileQueryMode
	Path string
	PID  string
}

// keyedRow is a row with its table key, which the view needs and the
// selection does not.
type keyedRow[T any] struct {
	Key      string
	Identity string
	Row      T
}

// uniqueKeys names every row: its identity, plus a suffix where the
// platform reported the same item twice, so that a table never sees two
// rows with one key.
func uniqueKeys[T any](rows []T, identity func(T) string) []keyedRow[T] {
	seen := make(map[string]int, len(rows))
	keyed := make([]keyedRow[T], len(rows))
	for i, row := range rows {
		base := identity(row)
		seen[base]++
		key := base
		if n := seen[base]; n > 1 {
			key = base + "#" + strconv.Itoa(n)
		}
		keyed[i] = keyedRow[T]{Key: key, Identity: base, Row: row}
	}
	return keyed
}

// Model is the whole state of the app. Only the UI thread touches it, with
// one exception: Apply is safe from a collector's goroutine, because the
// app publishes events through it.
type Model struct {
	mu sync.Mutex

	tab    Tab
	search string

	autoRefresh     bool
	refreshInterval time.Duration

	processes   Section[domain.Process]
	ports       Section[domain.Port]
	connections Section[domain.Connection]
	files       Section[domain.FileOwner]
	handles     Section[domain.Handle]
	overview    OverviewSection

	// processesSummary marks the held process list as collected with the
	// ranking fields only, which is enough for the ports page's tree but
	// not for the process page's columns.
	processesSummary bool

	// processConnections counts the connections each held process owns, from
	// the collection that landed with the list. Nil means the connection read
	// failed with that list, which the column shows as unknown.
	processConnections map[int32]int

	// processDetails holds the full reads made on demand for the details
	// card and the termination confirmation, keyed by process identity.
	// They are dropped whenever a list lands: a PID reused by another
	// program must not answer with an older read.
	processDetails map[string]domain.Process
	// processDetailAsked is the identity the view asked a full read for
	// since the last list, so that a frame that has not seen the answer
	// does not ask again.
	processDetailAsked string

	fileQuery FileQuery
	handlePID string

	selectedProcess    string
	selectedPort       string
	selectedConnection string
	selectedFile       string
	selectedHandle     string

	processSort SortOrder
	portSort    SortOrder
	fileSort    SortOrder
	handleSort  SortOrder

	// applied is the newest generation applied per kind. Publishing is
	// asynchronous, so a superseded collection can arrive after the one that
	// replaced it; an event older than what is already applied is dropped
	// rather than overwriting newer rows with older ones.
	applied map[Kind]uint64
}

// NewModel returns a model with the defaults the app starts with: the
// overview, no search, and refresh only when asked.
func NewModel() *Model {
	return &Model{
		tab:             TabOverview,
		refreshInterval: DefaultRefreshInterval,
		fileQuery:       FileQuery{Mode: FileQueryOwners},
		applied:         make(map[Kind]uint64),
	}
}

// DefaultRefreshInterval is how often live data collects.
//
// Two seconds, from the measured cost of a collection rather than from
// taste: one overview scan of a 650-process machine costs about 320 ms of
// CPU, so a one-second period would hold a third of a core for as long as
// the window is watched. A person can still ask for one second, and then
// the price is the one the settings page states.
const DefaultRefreshInterval = 2 * time.Second

// Tab returns the page shown.
func (m *Model) Tab() Tab {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tab
}

// SetTab switches the page. It does not collect: the view asks the
// controller for what the new page needs.
func (m *Model) SetTab(tab Tab) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tab = tab
}

// Search returns the text of the search box.
func (m *Model) Search() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.search
}

// SetSearch changes the search text. It only filters what is already
// collected, so typing never starts a collection.
func (m *Model) SetSearch(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.search = text
}

// AutoRefresh reports whether periodic collection is on, and how often.
func (m *Model) AutoRefresh() (bool, time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.autoRefresh, m.refreshInterval
}

// SetAutoRefresh turns periodic collection on or off. It starts from the
// settings file, on by default, and stays a choice: a system tool that
// scans every second whether or not anyone is watching is the load it
// exists to find.
func (m *Model) SetAutoRefresh(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.autoRefresh = on
}

// SetRefreshInterval sets the period of auto-refresh, ignoring a value
// below a safe floor.
func (m *Model) SetRefreshInterval(interval time.Duration) {
	if interval < MinRefreshInterval {
		interval = MinRefreshInterval
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refreshInterval = interval
}

// MinRefreshInterval is the shortest period auto-refresh accepts: below it
// the collection itself would dominate what it measures.
const MinRefreshInterval = 500 * time.Millisecond

// FileQuery returns what the Files page was last asked to collect.
func (m *Model) FileQuery() FileQuery {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fileQuery
}

// SetFileQuery records what the Files page should collect next.
func (m *Model) SetFileQuery(query FileQuery) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fileQuery = query
}

// HandlePID returns the process the Handles page was last asked about.
func (m *Model) HandlePID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.handlePID
}

// SetHandlePID records the process the Handles page should collect next.
func (m *Model) SetHandlePID(pid string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlePID = pid
}

// Section snapshots, for the view and for tests.

func (m *Model) Processes() Section[domain.Process] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.processes
}

// ProcessesSummary reports whether the held process list carries only the
// ranking fields, as the ports page's tree collects it.
func (m *Model) ProcessesSummary() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.processesSummary
}

// ProcessDetail returns the full read of a process, when one was made since
// the list it belongs to was collected.
func (m *Model) ProcessDetail(identity string) (domain.Process, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	process, ok := m.processDetails[identity]
	return process, ok
}

// NeedsProcessDetail reports whether the view should ask for a process's
// full read, and records the question so that the frames drawn before the
// answer lands do not ask again. A list has to be collected since the last
// question for it to be asked anew: its fields belong to that list.
func (m *Model) NeedsProcessDetail(identity string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if identity == "" {
		return false
	}
	if _, ok := m.processDetails[identity]; ok {
		return false
	}
	if m.processDetailAsked == identity {
		return false
	}
	m.processDetailAsked = identity
	return true
}

func (m *Model) Ports() Section[domain.Port] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ports
}

func (m *Model) Connections() Section[domain.Connection] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connections
}

func (m *Model) Files() Section[domain.FileOwner] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.files
}

func (m *Model) Handles() Section[domain.Handle] {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.handles
}

func (m *Model) Overview() OverviewSection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.overview
}

// errMessage renders an error for a status line, keeping the empty string
// for no error.
func errMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// isCancelled reports whether an error is a withdrawn collection rather
// than a failure worth showing in red.
func isCancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// trimmedSearch lowercases the search text for the service's matching,
// which parses it itself.
func trimmedSearch(text string) string { return strings.TrimSpace(text) }

// query parses the search text once for a page.
func (m *Model) query() service.Query { return service.ParseQuery(m.search) }
