package export

import (
	"strconv"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

// The resource specs. One definition serves the CLI's --csv and the
// desktop's export, so a file written from either opens with the same
// headers in the same order. Headers are the JSON field names in capitals,
// which makes a column name greppable across every output format.

func pidCell(pid int32) string { return strconv.FormatInt(int64(pid), 10) }

func portCell(port uint32) string { return strconv.FormatUint(uint64(port), 10) }

func floatCell(value float64) string { return strconv.FormatFloat(value, 'f', 2, 64) }

func timeCell(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Format(time.RFC3339)
}

// Processes is the process table's columns.
func Processes() Spec[domain.Process] {
	return Spec[domain.Process]{Columns: []Column[domain.Process]{
		{Header: "PID", Value: func(p domain.Process) string { return pidCell(p.PID) }},
		{Header: "PPID", Value: func(p domain.Process) string { return pidCell(p.PPID) }},
		{Header: "NAME", Value: func(p domain.Process) string { return p.Name }},
		{Header: "USERNAME", Value: func(p domain.Process) string { return p.Username }},
		{Header: "CPU_PERCENT", Value: func(p domain.Process) string {
			if p.MetricsUnknown {
				return ""
			}
			return floatCell(p.CPUPercent)
		}},
		{Header: "MEMORY_RSS", Value: func(p domain.Process) string {
			if p.MetricsUnknown {
				return ""
			}
			return strconv.FormatUint(p.MemoryRSS, 10)
		}},
		{Header: "MEMORY_PERCENT", Value: func(p domain.Process) string {
			if p.MetricsUnknown {
				return ""
			}
			return floatCell(float64(p.MemoryPercent))
		}},
		{Header: "THREADS", Value: func(p domain.Process) string {
			if p.MetricsUnknown {
				return ""
			}
			return strconv.FormatInt(int64(p.Threads), 10)
		}},
		{Header: "STATUS", Value: func(p domain.Process) string { return p.Status }},
		{Header: "START_TIME", Value: func(p domain.Process) string { return timeCell(p.StartTime) }},
		{Header: "EXECUTABLE", Value: func(p domain.Process) string { return p.Executable }},
		{Header: "CMDLINE", Value: func(p domain.Process) string { return p.Cmdline }},
	}}
}

// Ports is the port table's columns.
func Ports() Spec[domain.Port] {
	return Spec[domain.Port]{Columns: []Column[domain.Port]{
		{Header: "PROTOCOL", Value: func(p domain.Port) string { return p.Protocol }},
		{Header: "LOCAL_ADDR", Value: func(p domain.Port) string { return p.LocalAddr }},
		{Header: "LOCAL_PORT", Value: func(p domain.Port) string { return portCell(p.LocalPort) }},
		{Header: "REMOTE_ADDR", Value: func(p domain.Port) string { return p.RemoteAddr }},
		{Header: "REMOTE_PORT", Value: func(p domain.Port) string { return portCell(p.RemotePort) }},
		{Header: "STATE", Value: func(p domain.Port) string { return p.State }},
		{Header: "PID", Value: func(p domain.Port) string { return pidCell(p.PID) }},
		{Header: "PROCESS", Value: func(p domain.Port) string { return p.Process }},
	}}
}

// Connections is the network table's columns.
func Connections() Spec[domain.Connection] {
	return Spec[domain.Connection]{Columns: []Column[domain.Connection]{
		{Header: "PROTOCOL", Value: func(c domain.Connection) string { return c.Protocol }},
		{Header: "LOCAL_ADDR", Value: func(c domain.Connection) string { return c.LocalAddr }},
		{Header: "LOCAL_PORT", Value: func(c domain.Connection) string { return portCell(c.LocalPort) }},
		{Header: "REMOTE_ADDR", Value: func(c domain.Connection) string { return c.RemoteAddr }},
		{Header: "REMOTE_PORT", Value: func(c domain.Connection) string { return portCell(c.RemotePort) }},
		{Header: "STATE", Value: func(c domain.Connection) string { return c.State }},
		{Header: "PID", Value: func(c domain.Connection) string { return pidCell(c.PID) }},
	}}
}

// Files is the file-owner table's columns.
func Files() Spec[domain.FileOwner] {
	return Spec[domain.FileOwner]{Columns: []Column[domain.FileOwner]{
		{Header: "PID", Value: func(f domain.FileOwner) string { return pidCell(f.PID) }},
		{Header: "PROCESS", Value: func(f domain.FileOwner) string { return f.Process }},
		{Header: "PATH", Value: func(f domain.FileOwner) string { return f.Path }},
		{Header: "FD", Value: func(f domain.FileOwner) string { return f.FD }},
		{Header: "ACCESS", Value: func(f domain.FileOwner) string { return f.Access }},
		{Header: "LOCK_STATE", Value: func(f domain.FileOwner) string { return f.LockState }},
	}}
}

// Handles is the handle table's columns.
func Handles() Spec[domain.Handle] {
	return Spec[domain.Handle]{Columns: []Column[domain.Handle]{
		{Header: "PID", Value: func(h domain.Handle) string { return pidCell(h.PID) }},
		{Header: "PROCESS", Value: func(h domain.Handle) string { return h.Process }},
		{Header: "TYPE", Value: func(h domain.Handle) string { return h.Type }},
		{Header: "HANDLE_ID", Value: func(h domain.Handle) string { return h.HandleID }},
		{Header: "NAME", Value: func(h domain.Handle) string { return h.Name }},
	}}
}
