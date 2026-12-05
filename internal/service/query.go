package service

import (
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

// Query is a search box's text, parsed once so that matching a thousand
// rows does not re-lowercase the same terms a thousand times.
//
// Terms are separated by spaces and must all match: "node 5173" finds what
// is both named node and involved with 5173. A term matches a field that
// contains it, ignoring case. An empty query matches everything, so a
// cleared search box shows every row rather than none.
type Query struct {
	raw   string
	terms []string
}

// ParseQuery prepares the text of a search box for matching.
func ParseQuery(raw string) Query {
	return Query{raw: raw, terms: strings.Fields(strings.ToLower(raw))}
}

// Empty reports whether the query constrains nothing.
func (q Query) Empty() bool { return len(q.terms) == 0 }

// String returns the text the query was parsed from, for a search box that
// shows it again.
func (q Query) String() string { return q.raw }

// Matches reports whether every term appears in at least one field. A term
// may match a different field than another term does, so "chrome 42" finds
// a process named chrome whose PID contains 42.
func (q Query) Matches(fields ...string) bool {
	if q.Empty() {
		return true
	}
	for _, term := range q.terms {
		matched := false
		for _, field := range fields {
			if strings.Contains(strings.ToLower(field), term) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// MatchProcess reports whether a process matches, over the fields a person
// searches by: name, executable, command line, user and PID.
func (q Query) MatchProcess(process domain.Process) bool {
	return q.Matches(
		process.Name,
		process.Executable,
		process.Cmdline,
		process.Username,
		strconv.FormatInt(int64(process.PID), 10),
	)
}

// MatchPort reports whether a port or connection matches, over its
// endpoint, protocol, state and owner.
func (q Query) MatchPort(protocol, localAddr string, localPort uint32, state string, pid int32, process string) bool {
	return q.Matches(
		protocol,
		localAddr,
		strconv.FormatUint(uint64(localPort), 10),
		state,
		strconv.FormatInt(int64(pid), 10),
		process,
	)
}

// MatchFile reports whether a file owner matches, over its path, owner,
// descriptor, access and PID.
func (q Query) MatchFile(owner domain.FileOwner) bool {
	return q.Matches(
		owner.Path,
		owner.Process,
		owner.FD,
		owner.Access,
		strconv.FormatInt(int64(owner.PID), 10),
	)
}

// MatchHandle reports whether a handle matches, over its type, name, ID
// and owner.
func (q Query) MatchHandle(handle domain.Handle) bool {
	return q.Matches(
		handle.Type,
		handle.Name,
		handle.HandleID,
		handle.Process,
		strconv.FormatInt(int64(handle.PID), 10),
	)
}

// FilterProcesses keeps the processes the query matches, in order.
func FilterProcesses(items []domain.Process, query Query) []domain.Process {
	return filterSlice(items, query.MatchProcess)
}

// FilterPortsByQuery keeps the ports the query matches, in order.
func FilterPortsByQuery(items []domain.Port, query Query) []domain.Port {
	return filterSlice(items, func(port domain.Port) bool {
		return query.MatchPort(port.Protocol, port.LocalAddr, port.LocalPort, port.State, port.PID, port.Process)
	})
}

// MatchConnection reports whether a connection matches, over both of its
// endpoints, protocol, state and PID. A search for a remote host or port has
// to look at the remote side: the local side alone made
// `connections --search example.com` return nothing.
func (q Query) MatchConnection(connection domain.Connection) bool {
	return q.Matches(
		connection.Protocol,
		connection.LocalAddr,
		strconv.FormatUint(uint64(connection.LocalPort), 10),
		connection.RemoteAddr,
		strconv.FormatUint(uint64(connection.RemotePort), 10),
		connection.State,
		strconv.FormatInt(int64(connection.PID), 10),
	)
}

// FilterConnections keeps the connections the query matches, in order.
func FilterConnections(items []domain.Connection, query Query) []domain.Connection {
	return filterSlice(items, query.MatchConnection)
}

// FilterFiles keeps the file owners the query matches, in order.
func FilterFiles(items []domain.FileOwner, query Query) []domain.FileOwner {
	return filterSlice(items, query.MatchFile)
}

// FilterHandles keeps the handles the query matches, in order.
func FilterHandles(items []domain.Handle, query Query) []domain.Handle {
	return filterSlice(items, query.MatchHandle)
}

func filterSlice[T any](items []T, keep func(T) bool) []T {
	filtered := make([]T, 0, len(items))
	for _, item := range items {
		if keep(item) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
