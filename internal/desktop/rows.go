package desktop

import (
	"slices"
	"strconv"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// A row pairs a collected item with two names: Identity, which is what the
// item is (a PID, an endpoint) and what the selection follows, and Key,
// which the table uses and which is unique among the rows. The two differ
// only when the platform reports the same entry twice, as a duplicated UDP
// socket: the rows are distinct to the table and one item to a person.

// ProcessRow is one row of the Processes table.
type ProcessRow struct {
	Key      string
	Identity string
	Process  domain.Process
	// Connections is how many connections the process owns, and
	// ConnectionsKnown says whether the list carrying this row also carried
	// that count. A failed connection read leaves the column unknown rather
	// than showing a zero it did not measure.
	Connections      int
	ConnectionsKnown bool
}

// PortRow is one row of the Ports table.
type PortRow struct {
	Key      string
	Identity string
	Port     domain.Port
}

// ConnectionRow is one row of the Network table.
type ConnectionRow struct {
	Key        string
	Identity   string
	Connection domain.Connection
}

// FileRow is one row of the Files table.
type FileRow struct {
	Key      string
	Identity string
	Owner    domain.FileOwner
}

// HandleRow is one row of the Handles table.
type HandleRow struct {
	Key      string
	Identity string
	Handle   domain.Handle
}

// ProcessRows returns the processes the search matches, sorted.
func (m *Model) ProcessRows() []ProcessRow {
	m.mu.Lock()
	rows := m.processes.Rows
	m.mu.Unlock()
	return m.ProcessRowsFrom(rows)
}

// ProcessRowsFrom returns the supplied processes the search matches, sorted
// like the table. It is for a caller that collected them itself: the CSV
// export reads command lines, which the periodic table list leaves out, so
// it collects a full list and shows it the way the table is ordered.
func (m *Model) ProcessRowsFrom(rows []domain.Process) []ProcessRow {
	m.mu.Lock()
	query := m.query()
	order := m.processOrder()
	connections := m.processConnections
	m.mu.Unlock()

	keyed := uniqueKeys(service.FilterProcesses(rows, query), processIdentity)
	sortKeyed(keyed, order, func(a, b domain.Process, column string) (bool, bool) {
		return processLess(a, b, column, connections)
	})
	out := make([]ProcessRow, len(keyed))
	for i, row := range keyed {
		out[i] = ProcessRow{
			Key:              row.Key,
			Identity:         row.Identity,
			Process:          row.Row,
			Connections:      connections[row.Row.PID],
			ConnectionsKnown: connections != nil,
		}
	}
	return out
}

// PortRows returns the ports the search matches, sorted.
func (m *Model) PortRows() []PortRow {
	m.mu.Lock()
	query := m.query()
	order := m.portSort
	rows := m.ports.Rows
	m.mu.Unlock()

	keyed := uniqueKeys(service.FilterPortsByQuery(rows, query), portIdentity)
	sortKeyed(keyed, order, func(a, b domain.Port, column string) (bool, bool) {
		switch column {
		case "port":
			return a.LocalPort < b.LocalPort, true
		case "protocol":
			return a.Protocol < b.Protocol, true
		case "pid":
			return a.PID < b.PID, true
		case "process":
			return a.Process < b.Process, true
		}
		return false, false
	})
	out := make([]PortRow, len(keyed))
	for i, row := range keyed {
		out[i] = PortRow{Key: row.Key, Identity: row.Identity, Port: row.Row}
	}
	return out
}

// ConnectionRows returns the connections the search matches, sorted by
// local port, which is how a person looks for one.
func (m *Model) ConnectionRows() []ConnectionRow {
	m.mu.Lock()
	query := m.query()
	rows := m.connections.Rows
	m.mu.Unlock()

	keyed := uniqueKeys(service.FilterConnections(rows, query), connectionIdentity)
	slices.SortStableFunc(keyed, func(a, b keyedRow[domain.Connection]) int {
		if a.Row.LocalPort != b.Row.LocalPort {
			return compareUint32(a.Row.LocalPort, b.Row.LocalPort)
		}
		return compareString(a.Row.RemoteAddr, b.Row.RemoteAddr)
	})
	out := make([]ConnectionRow, len(keyed))
	for i, row := range keyed {
		out[i] = ConnectionRow{Key: row.Key, Identity: row.Identity, Connection: row.Row}
	}
	return out
}

// FileRows returns the file owners the search matches, sorted.
func (m *Model) FileRows() []FileRow {
	m.mu.Lock()
	query := m.query()
	order := m.fileSort
	rows := m.files.Rows
	m.mu.Unlock()

	keyed := uniqueKeys(service.FilterFiles(rows, query), fileIdentity)
	sortKeyed(keyed, order, func(a, b domain.FileOwner, column string) (bool, bool) {
		switch column {
		case "pid":
			return a.PID < b.PID, true
		case "path":
			return a.Path < b.Path, true
		case "process":
			return a.Process < b.Process, true
		}
		return false, false
	})
	out := make([]FileRow, len(keyed))
	for i, row := range keyed {
		out[i] = FileRow{Key: row.Key, Identity: row.Identity, Owner: row.Row}
	}
	return out
}

// HandleRows returns the handles the search matches, sorted.
func (m *Model) HandleRows() []HandleRow {
	m.mu.Lock()
	query := m.query()
	order := m.handleSort
	rows := m.handles.Rows
	m.mu.Unlock()

	keyed := uniqueKeys(service.FilterHandles(rows, query), handleIdentity)
	sortKeyed(keyed, order, func(a, b domain.Handle, column string) (bool, bool) {
		switch column {
		case "pid":
			return a.PID < b.PID, true
		case "type":
			return a.Type < b.Type, true
		case "name":
			return a.Name < b.Name, true
		}
		return false, false
	})
	out := make([]HandleRow, len(keyed))
	for i, row := range keyed {
		out[i] = HandleRow{Key: row.Key, Identity: row.Identity, Handle: row.Row}
	}
	return out
}

// The identities. Each is stable across a refresh for the same item, which
// is what makes a selection worth keeping.

func processIdentity(p domain.Process) string {
	return strconv.FormatInt(int64(p.PID), 10)
}

func portIdentity(p domain.Port) string {
	return p.Protocol + "|" + p.LocalAddr + ":" + strconv.FormatUint(uint64(p.LocalPort), 10) +
		"|" + p.RemoteAddr + ":" + strconv.FormatUint(uint64(p.RemotePort), 10) +
		"|" + p.State + "|" + strconv.FormatInt(int64(p.PID), 10)
}

func connectionIdentity(c domain.Connection) string {
	return c.Protocol + "|" + c.LocalAddr + ":" + strconv.FormatUint(uint64(c.LocalPort), 10) +
		"|" + c.RemoteAddr + ":" + strconv.FormatUint(uint64(c.RemotePort), 10) +
		"|" + c.State + "|" + strconv.FormatInt(int64(c.PID), 10)
}

func fileIdentity(f domain.FileOwner) string {
	return strconv.FormatInt(int64(f.PID), 10) + "|" + f.FD + "|" + f.Path
}

func handleIdentity(h domain.Handle) string {
	return strconv.FormatInt(int64(h.PID), 10) + "|" + h.HandleID + "|" + h.Type
}

// processLess orders two processes by a column, and reports whether the
// column is one the table sorts by. Ties by CPU fall back to memory, so the
// default order reads the way a person ranks a machine: CPU first, and of two
// processes using as much CPU, the one holding more memory is heavier.
func processLess(a, b domain.Process, column string, connections map[int32]int) (bool, bool) {
	switch column {
	case "pid":
		return a.PID < b.PID, true
	case "name":
		return a.Name < b.Name, true
	case "cpu":
		if a.CPUPercent == b.CPUPercent {
			return a.MemoryRSS < b.MemoryRSS, true
		}
		return a.CPUPercent < b.CPUPercent, true
	case "memory":
		return a.MemoryRSS < b.MemoryRSS, true
	case "disk_read":
		return a.DiskReadRate < b.DiskReadRate, true
	case "disk_write":
		return a.DiskWriteRate < b.DiskWriteRate, true
	case "connections":
		return connections[a.PID] < connections[b.PID], true
	}
	return false, false
}

// sortKeyed sorts rows by a column, when the column is one the table sorts
// by. An unknown column keeps the collected order, which is the order the
// service chose.
func sortKeyed[T any](rows []keyedRow[T], order SortOrder, compare func(a, b T, column string) (bool, bool)) {
	if order.Column == "" || len(rows) < 2 {
		return
	}
	if _, known := compare(rows[0].Row, rows[0].Row, order.Column); !known {
		return
	}
	slices.SortStableFunc(rows, func(a, b keyedRow[T]) int {
		if less, _ := compare(a.Row, b.Row, order.Column); less {
			if order.Descending {
				return 1
			}
			return -1
		}
		if greater, _ := compare(b.Row, a.Row, order.Column); greater {
			if order.Descending {
				return -1
			}
			return 1
		}
		return 0
	})
}

func compareUint32(a, b uint32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func compareString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
