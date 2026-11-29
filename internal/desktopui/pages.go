package desktopui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"syskit/internal/desktop"
	"syskit/internal/domain"
	"syskit/internal/i18n"
	"syskit/internal/service"
)

// The pages. Each builds from the model's rows, which are already filtered
// and sorted, and reports a click back as a change of selection, of query
// or, for a termination, as a confirmation to open.

// ---------------------------------------------------------------- overview

func (a *App) overviewPage(c *ui.Context, p palette) {
	s := a.strings
	section := a.Model.Overview()
	if !section.Loaded && section.State != desktop.StateLoading {
		a.emptyState(c, p, s.Pages.Overview, s.Overview.Hint)
		return
	}
	if section.State == desktop.StateLoading && !section.Loaded {
		a.skeletonCards(c, p, 4)
		return
	}

	data := section.Data
	ui.Column(c).Gap(metrics.Gap).Children(func() {
		// Four cards of one size: equal basis, one height, one line of
		// label, one of value, one of detail.
		ui.Row(c).Gap(metrics.Gap).Children(func() {
			a.statCard(c, p, s.Overview.Processes, strconv.Itoa(data.Processes), "")
			a.statCard(c, p, s.Overview.TCPPorts, strconv.Itoa(data.TCPPorts),
				fmt.Sprintf("%d %s", data.ListeningPorts, s.Overview.Listening))
			a.statCard(c, p, s.Overview.UDPPorts, strconv.Itoa(data.UDPPorts), "")
			a.statCard(c, p, s.Overview.Connections,
				strconv.Itoa(data.TCPConnections+data.UDPConnections),
				fmt.Sprintf("%d tcp · %d udp", data.TCPConnections, data.UDPConnections))
		})

		// The rankings in two rows: what the machine computes with above,
		// what it moves below. Reading them in one row of three made a
		// comparison across unrelated measures.
		ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
			a.rankCard(c, p, s.Overview.TopCPU, data.TopCPUProcesses, rankCPU)
			a.rankCard(c, p, s.Overview.TopMemory, data.TopMemoryProcesses, rankMemory)
		})
		ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
			a.rankCard(c, p, s.Overview.TopDisk, data.TopDiskProcesses, rankDisk)
			// Per-process network counters are not available on every
			// platform through a portable API, so this card reports that
			// rather than showing a number it did not measure.
			a.notMeasuredCard(c, p, s.Overview.TopNetwork, s.Overview.NetworkNotMeasured)
		})
	})
}

// rankKind is what a ranking card measures, which decides how a row reads.
type rankKind int

const (
	rankCPU rankKind = iota
	rankMemory
	rankDisk
)

// rankCard lists the processes a measure puts first.
//
// The cards share their row equally, whatever each holds: a card sized to
// its content made a row of ragged widths.
func (a *App) rankCard(c *ui.Context, p palette, title string, processes []domain.Process, kind rankKind) {
	s := a.strings
	ui.Column(c).Grow(1).Basis(0).Children(func() {
		card(c, p, func() {
			sectionTitle(c, p, title)
			if len(processes) == 0 {
				// Nothing to report for this measure, which is not the same
				// as no memory being reported: say which it is.
				caption(c, p, s.Overview.NothingRanked)
				return
			}
			ui.Column(c).Gap(2).Children(func() {
				for _, process := range processes {
					ui.Row(c).Padding(6, 8).Gap(8).Radius(6).
						AlignItems(ui.Center).Children(func() {
						name := ui.Text(c, process.Name).FontSize(12).Grow(1).SingleLine()
						// The whole name, and the PID to copy: a process row
						// is read here to be acted on elsewhere.
						a.hoverCard(c, p, name, "rank:"+title+":"+process.Name+":"+
							strconv.FormatInt(int64(process.PID), 10), process.Name, process.Name)
						a.copyButton(c, p, strconv.FormatInt(int64(process.PID), 10), s.Tables.PID)
						ui.Text(c, a.measureValue(process, kind)).FontSize(11).
							TextColor(p.muted()).Shrink(0)
					})
				}
			})
		})
	})
}

// measureValue is what a ranked row reports: the numbers the ranking used,
// formatted as a person reads them.
func (a *App) measureValue(process domain.Process, kind rankKind) string {
	if process.MetricsUnknown && (kind == rankCPU || kind == rankMemory) {
		return "—"
	}
	switch kind {
	case rankCPU:
		return fmt.Sprintf("%.1f %%", process.CPUPercent)
	case rankMemory:
		return formatBytes(process.MemoryRSS)
	case rankDisk:
		return formatRate(process.DiskReadRate) + " ↓ " + formatRate(process.DiskWriteRate) + " ↑"
	}
	return ""
}

// metricOrDash keeps a counter the platform withheld out of the table: a
// dash, not a zero that reads as a measurement.
func metricOrDash(unknown bool, value string) string {
	if unknown {
		return "—"
	}
	return value
}

// notMeasuredCard is a card for a measure this build cannot read, which says
// so instead of showing a number it did not measure.
func (a *App) notMeasuredCard(c *ui.Context, p palette, title, reason string) {
	ui.Column(c).Grow(1).Basis(0).Children(func() {
		card(c, p, func() {
			sectionTitle(c, p, title)
			caption(c, p, reason)
		})
	})
}

// formatRate renders a bytes-per-second rate.
func formatRate(bytes float64) string {
	if bytes <= 0 {
		return "0 B/s"
	}
	return formatBytes(uint64(bytes)) + "/s"
}

// statCard is one card of the summary row.
//
// Every card is the same height, detail line or not: the report was that
// they were uneven, because a card grew with its detail and its neighbours
// did not. A fixed height and a fixed number of lines keep the row even, and
// an empty detail is drawn as an empty line rather than left out.
func (a *App) statCard(c *ui.Context, p palette, title, value, detail string) {
	ui.Column(c).Grow(1).Basis(0).Height(statCardHeight).
		Padding(metrics.CardPadding).Gap(2).Justify(ui.Center).
		Radius(metrics.CardRadius).Background(p.surface()).
		Border(1, p.hairline()).Children(func() {
		ui.Text(c, title).FontSize(12).TextColor(p.muted()).SingleLine()
		ui.Text(c, value).FontSize(26).Bold().SingleLine()
		ui.Text(c, detailOr(detail)).FontSize(11).TextColor(p.muted()).SingleLine()
	})
}

// statCardHeight is the height of every summary card: three lines and the
// padding around them.
const statCardHeight = 104

// detailOr keeps the detail line in the layout when there is no detail, so
// that a card without one is as tall as a card with one.
func detailOr(detail string) string {
	if detail == "" {
		return " "
	}
	return detail
}

// skeletonCards draws the shape of the summary while the first collection
// runs, so that a slow scan shows progress rather than an empty window.
func (a *App) skeletonCards(c *ui.Context, p palette, count int) {
	ui.Row(c).Gap(10).Children(func() {
		for i := 0; i < count; i++ {
			ui.Column(c).Grow(1).Padding(metrics.CardPadding).Gap(8).
				Radius(metrics.CardRadius).Background(p.surface()).
				Border(1, p.hairline()).Children(func() {
				skeletonBar(c, p, 70, 11)
				skeletonBar(c, p, 54, 22)
			})
		}
	})
}

// skeletonBar is one placeholder line.
func skeletonBar(c *ui.Context, p palette, width, height float32) {
	ui.Row(c).Width(width).Height(height).Radius(6).
		Background(p.text().Alpha(0.09))
}

// --------------------------------------------------------------- processes

func (a *App) processesPage(c *ui.Context, p palette) {
	s := a.strings
	rows := a.Model.ProcessRows()
	a.searchBar(c, p, s.Chrome.SearchHint)

	if len(rows) == 0 {
		a.emptyForRows(c, p, s.Pages.Processes, a.Model.Processes().Loaded, a.Model.Processes().Complete)
		return
	}

	selected := indexOf(rows, a.Model.SelectedProcessIdentity(), func(r desktop.ProcessRow) string { return r.Identity })
	a.processesTable.RowHeight = metrics.RowHeight
	a.processesTable.Key = func(i int) any { return rows[i].Key }
	a.processesTable.Label = func(i int) string { return rows[i].Process.Name }
	a.processesTable.Selected = &selected
	order := desktopSort(a.Model.ProcessSort())
	a.processesTable.Sort = &order

	columns := []ui.TableColumn{
		{Title: s.Tables.PID, ID: "pid", Width: 96, Sortable: true},
		{Title: s.Tables.PPID, ID: "ppid", Width: 70},
		{Title: s.Tables.Name, ID: "name", Sortable: true},
		{Title: s.Tables.CPU, ID: "cpu", Width: 78, Align: ui.End, Sortable: true},
		{Title: s.Tables.Memory, ID: "memory", Width: 96, Align: ui.End, Sortable: true},
		{Title: s.Tables.User, ID: "user", Width: 130},
		{Title: s.Tables.Status, ID: "status", Width: 84},
		// Ending a process is the action a process page is opened for half
		// the time; the details panel had it, the table did not.
		{Title: "", ID: "actions", Width: 88, Fixed: true},
	}
	ui.Table(c, &a.processesTable, columns, len(rows), func(row, col int) {
		process := rows[row].Process
		switch col {
		case 0:
			a.copyableText(c, p, strconv.FormatInt(int64(process.PID), 10), s.Tables.PID)
		case 1:
			ui.Text(c, strconv.FormatInt(int64(process.PPID), 10)).SingleLine()
		case 2:
			a.copyableText(c, p, process.Name, s.Tables.Name)
		case 3:
			ui.Text(c, metricOrDash(process.MetricsUnknown, fmt.Sprintf("%.1f", process.CPUPercent))).SingleLine()
		case 4:
			ui.Text(c, metricOrDash(process.MetricsUnknown, formatBytes(process.MemoryRSS))).SingleLine()
		case 5:
			ui.Text(c, process.Username).SingleLine()
		case 6:
			// The platform reports a state in its own words; the reader
			// gets theirs.
			ui.Text(c, s.ProcessStateName(process.Status)).SingleLine()
		case 7:
			if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
				Tooltip(s.Details.KillHint).Clicked() {
				row := rows[row]
				a.pending = append(a.pending, func() { a.openKill(row) })
			}
		}
	}).Grow(1)

	a.applyTableSort(desktop.KindProcesses, order, a.Model.ProcessSort())
	if selected >= 0 && selected < len(rows) && rows[selected].Identity != a.Model.SelectedProcessIdentity() {
		a.Model.SelectProcess(rows[selected].Identity)
	}
	if selected < 0 {
		a.Model.SelectProcess("")
	}

	// The inspector closes: it takes the room of several rows, and a person
	// reading a long table wants it gone without deselecting the row. A
	// closed inspector leaves a way to bring it back.
	if chosen, ok := a.Model.SelectedProcess(); ok {
		if a.detailsOpen {
			a.processDetails(c, p, chosen)
		} else if ui.Button(c, s.Details.Show).FontSize(12).
			Radius(metrics.ControlRadius).Clicked() {
			a.detailsOpen = true
		}
	}
}

func (a *App) processDetails(c *ui.Context, p palette, chosen desktop.ProcessRow) {
	s := a.strings
	process := chosen.Process
	fields := [][2]string{
		{s.Tables.PID, strconv.FormatInt(int64(process.PID), 10)},
		{s.Details.ParentPID, strconv.FormatInt(int64(process.PPID), 10)},
		{s.Tables.Executable, process.Executable},
		{s.Tables.Cmdline, process.Cmdline},
		{s.Tables.User, process.Username},
		{s.Tables.Memory, metricOrDash(process.MetricsUnknown, formatBytes(process.MemoryRSS))},
		{s.Tables.Threads, metricOrDash(process.MetricsUnknown, strconv.FormatInt(int64(process.Threads), 10))},
		{s.Tables.Status, s.ProcessStateName(process.Status)},
		{s.Tables.Started, formatTime(process.StartTime)},
	}
	card(c, p, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			sectionTitle(c, p, s.Details.Title)
			ui.Spacer(c)
			// The destructive action sits apart and opens a confirmation:
			// it is never one click from a table row.
			if ui.Button(c, s.Details.Kill).FontSize(12).Radius(metrics.ControlRadius).
				Tooltip(s.Details.KillHint).Clicked() {
				a.openKill(chosen)
			}
			if ui.Button(c, "").Label(s.Details.Hide).Tooltip(s.Details.Hide).
				Padding(2, 6).Radius(6).Children(func() {
				ui.Text(c, "×").FontSize(14).TextColor(p.muted())
			}).Clicked() {
				a.detailsOpen = false
			}
		})
		for _, field := range fields {
			// The values here are the long ones: a command line, a path, an
			// executable. Each is read whole and copied.
			a.copyableField(c, p, field[0], field[1])
		}
	})
}

// ------------------------------------------------------------------- ports

func (a *App) portsPage(c *ui.Context, p palette) {
	s := a.strings
	a.searchBar(c, p, s.Chrome.SearchHint)

	ports := a.Model.Ports().Rows
	if len(ports) == 0 {
		a.emptyForRows(c, p, s.Pages.Ports, a.Model.Ports().Loaded, a.Model.Ports().Complete)
		return
	}

	// One tree, three levels: the program, the processes it runs, and the
	// ports each holds. Grouping by program alone hid which helper owned a
	// socket; grouping by process alone repeated the program's name on
	// every row. There is no reason to choose between them.
	// The tree is derived from the ports and processes, which change only
	// when a collection lands or the search does. It is built then and kept;
	// building it in every frame made the outline walk every row again for
	// each pointer move, which is what the page cost.
	processes := a.Model.Processes().Rows
	search := a.Model.Search()
	if a.portTreeCache.stale(ports, processes, search) {
		tree := service.BuildPortTree(
			service.FilterPortsByQuery(ports, service.ParseQuery(search)),
			processes,
		)
		a.openFoldersOnce(tree)
		a.portTreeCache.store(tree, ports, processes, search)
		// A new tree invalidates the rows the outline kept: its keys and the
		// order of its children may both differ.
		a.portsGeneration++
		a.portsTree.Generation = a.portsGeneration
	}

	tree := a.portTreeCache.tree
	if tree.Total == 0 {
		a.emptyForRows(c, p, s.Pages.Ports, true, a.Model.Ports().Complete)
		return
	}
	byKey := a.portTreeCache.byKey
	roots := make([]string, len(tree.Roots))
	for i, node := range tree.Roots {
		roots[i] = node.Key
	}
	a.portsTree.List.RowHeight = metrics.RowHeight

	children := func(key string) []string {
		node, ok := byKey[key]
		if !ok || len(node.Children) == 0 {
			// nil, not an empty slice: MyGo draws an expansion arrow for
			// every item children answers with a slice for, even an empty
			// one, and a port has nothing to expand.
			return nil
		}
		keys := make([]string, len(node.Children))
		for i, child := range node.Children {
			keys[i] = child.Key
		}
		return keys
	}

	columns := []ui.TableColumn{
		{Title: s.Tables.Name, ID: "name"},
		{Title: s.Tables.Port, ID: "port", Width: 90, Align: ui.End},
		{Title: s.Tables.Protocol, ID: "protocol", Width: 130},
		{Title: s.Tables.State, ID: "state", Width: 100},
		{Title: "", ID: "actions", Width: 112, Fixed: true},
	}
	ui.OutlineTable(c, &a.portsTree, columns, roots, children, func(key string, col int) {
		node, ok := byKey[key]
		if !ok {
			return
		}
		switch col {
		case 0:
			a.portNameCell(c, p, node)
		case 1:
			if node.IsLeaf() {
				port := strconv.FormatUint(uint64(node.Port.LocalPort), 10)
				a.copyableText(c, p, port, s.Tables.Port)
			}
		case 2:
			if node.IsLeaf() {
				ui.Text(c, strings.ToUpper(node.Port.Protocol)).SingleLine()
			}
		case 3:
			if node.IsLeaf() {
				ui.Text(c, node.Port.State).SingleLine()
			}
		case 4:
			// Every level carries the action its own size calls for: a port's
			// row ends the process holding it, a process's row ends that
			// process, and an application's row ends all of its processes,
			// after a confirmation that says how many.
			a.portKillCell(c, p, node)
		}
	}).Grow(1)
}

// portKillCell draws the action of a port-tree row.
func (a *App) portKillCell(c *ui.Context, p palette, node service.PortNode) {
	s := a.strings
	switch node.Kind {
	case service.NodePort:
		if node.Port.PID == 0 {
			return
		}
		pid := node.Port.PID
		if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
			Tooltip(s.Details.KillHint).Clicked() {
			a.pending = append(a.pending, func() { a.openKillPID(pid) })
		}
	case service.NodeProcess:
		if node.PID == 0 {
			return
		}
		pid := node.PID
		if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
			Tooltip(s.Details.KillHint).Clicked() {
			a.pending = append(a.pending, func() { a.openKillPID(pid) })
		}
	case service.NodeApplication:
		pids := processPIDs(node)
		if len(pids) == 0 {
			return
		}
		if ui.Button(c, s.Kill.ConfirmAllShort).FontSize(11).Radius(6).
			Tooltip(s.Kill.GroupTitle).Clicked() {
			label := nodeLabel(s, node)
			a.pending = append(a.pending, func() { a.openKillGroup(label, pids) })
		}
	}
}

// processPIDs collects the PIDs at and below a row.
func processPIDs(node service.PortNode) []int32 {
	seen := make(map[int32]bool)
	var walk func(n service.PortNode)
	walk = func(n service.PortNode) {
		if n.Kind == service.NodePort {
			if n.Port != nil && n.Port.PID != 0 {
				seen[n.Port.PID] = true
			}
		} else if n.PID != 0 {
			seen[n.PID] = true
		}
		for _, child := range n.Children {
			walk(child)
		}
	}
	walk(node)
	pids := make([]int32, 0, len(seen))
	for pid := range seen {
		pids = append(pids, pid)
	}
	sortPIDs(pids)
	return pids
}

// portNameCell draws the first column: a program with its port count, a
// process with its PID, or a port's address.
func (a *App) portNameCell(c *ui.Context, p palette, node service.PortNode) {
	s := a.strings
	switch node.Kind {
	case service.NodeApplication:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconApp).Size(13, 13).TextColor(p.muted())
			label := nodeLabel(s, node)
			ui.Text(c, label).SingleLine()
			a.copyButton(c, p, label, s.Tables.Name)
			ui.Text(c, portCount(s, node.Ports)).FontSize(11).TextColor(p.muted())
		})
	case service.NodeProcess:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconProcess).Size(13, 13).TextColor(p.muted())
			ui.Text(c, node.Label).SingleLine()
			a.copyButton(c, p, strconv.FormatInt(int64(node.PID), 10), s.Tables.PID)
			detail := portCount(s, node.Ports)
			if node.Ports == 0 {
				// An application's helper often holds no socket. Showing it
				// with no ports is the point: the page says what the
				// application runs, not only what it listens on.
				detail = s.Ports.NoPortsForProcess
			}
			ui.Text(c, detail).FontSize(11).TextColor(p.muted())
		})
	default:
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			label := endpointLabel(s, node)
			ui.Text(c, label).SingleLine()
			a.copyButton(c, p, label, s.Tables.Local)
		})
	}
}

// nodeLabel is a row's name, translated: a program's own name, the words
// for a wildcard or loopback address, or the fact that nobody could be
// identified.
func nodeLabel(s *i18n.Strings, node service.PortNode) string {
	if !node.IsLeaf() {
		if node.Label == "" {
			return s.Ports.UnknownOwner
		}
		return node.Label
	}
	switch node.Address {
	case service.AddressAll:
		return s.Ports.AllInterfaces
	case service.AddressLocal:
		return s.Ports.Localhost
	case service.AddressInterface:
		return node.Interface
	default:
		return s.Ports.UnknownOwner
	}
}

// endpointLabel names a port the way lsof and netstat do: the address and
// the port together, which is the identity of a socket.
//
// A column of "All interfaces" told a person nothing about which port was
// which, and repeated the wildcard down the page. The address with its port
// is one readable endpoint, and the port column keeps the number for sorting.
func endpointLabel(s *i18n.Strings, node service.PortNode) string {
	if node.Port == nil {
		return ""
	}
	port := strconv.FormatUint(uint64(node.Port.LocalPort), 10)
	var address string
	switch node.Address {
	case service.AddressAll:
		address = "*"
	case service.AddressLocal:
		address = "127.0.0.1"
	default:
		address = node.Interface
	}
	return address + ":" + port
}

// portCount says how many ports a folder holds, in the reader's language.
func portCount(s *i18n.Strings, count int) string {
	noun := s.Ports.Ports
	if count == 1 {
		noun = s.Ports.Port
	}
	return fmt.Sprintf("%d %s", count, noun)
}

// openFoldersOnce opens each group the first time it appears, and leaves it
// alone afterwards.
//
// Opening every group on every frame made closing one impossible: the next
// frame reopened it, which is why a click on a parent looked like nothing
// happened. A key is opened once; whether it stays open is the person's.
func (a *App) openFoldersOnce(tree service.PortTree) {
	var walk func(nodes []service.PortNode)
	walk = func(nodes []service.PortNode) {
		for _, node := range nodes {
			if node.Kind != service.NodePort {
				if !a.openedGroups[node.Key] {
					a.openedGroups[node.Key] = true
					a.portsTree.Open.Add(node.Key)
				}
			}
			walk(node.Children)
		}
	}
	walk(tree.Roots)
}

// indexNodes flattens a tree into a lookup, so that building a row does not
// search the tree it is drawing.
func indexNodes(tree service.PortTree) map[string]service.PortNode {
	byKey := make(map[string]service.PortNode, tree.Total*2)
	var walk func(nodes []service.PortNode)
	walk = func(nodes []service.PortNode) {
		for _, node := range nodes {
			byKey[node.Key] = node
			walk(node.Children)
		}
	}
	walk(tree.Roots)
	return byKey
}

// ----------------------------------------------------------------- network

func (a *App) networkPage(c *ui.Context, p palette) {
	s := a.strings
	rows := a.Model.ConnectionRows()
	a.searchBar(c, p, s.Chrome.SearchHint)
	if len(rows) == 0 {
		a.emptyForRows(c, p, s.Pages.Network, a.Model.Connections().Loaded, a.Model.Connections().Complete)
		return
	}

	selected := indexOf(rows, a.Model.SelectedConnectionIdentity(), func(r desktop.ConnectionRow) string { return r.Identity })
	a.networkTable.RowHeight = metrics.RowHeight
	a.networkTable.Key = func(i int) any { return rows[i].Key }
	a.networkTable.Label = func(i int) string { return rows[i].Connection.RemoteAddr }
	a.networkTable.Selected = &selected

	// Local and Remote both share the room left, so a listener with no
	// remote endpoint does not leave one column holding all the empty
	// space and the rest crammed at the right edge.
	columns := []ui.TableColumn{
		{Title: s.Tables.Protocol, ID: "protocol", Width: 90},
		{Title: s.Tables.Local, ID: "local"},
		{Title: s.Tables.Remote, ID: "remote"},
		{Title: s.Tables.State, ID: "state", Width: 130},
		{Title: s.Tables.PID, ID: "pid", Width: 84, Align: ui.End},
	}
	ui.Table(c, &a.networkTable, columns, len(rows), func(row, col int) {
		connection := rows[row].Connection
		switch col {
		case 0:
			ui.Text(c, connection.Protocol).SingleLine()
		case 1:
			address := formatEndpoint(connection.LocalAddr, connection.LocalPort)
			a.copyableText(c, p, address, s.Tables.Local)
		case 2:
			address := formatEndpoint(connection.RemoteAddr, connection.RemotePort)
			if address != "" {
				a.copyableText(c, p, address, s.Tables.Remote)
			}
		case 3:
			ui.Text(c, connection.State).SingleLine()
		case 4:
			ui.Text(c, strconv.FormatInt(int64(connection.PID), 10)).SingleLine()
		}
	}).Grow(1)

	if selected >= 0 && selected < len(rows) && rows[selected].Identity != a.Model.SelectedConnectionIdentity() {
		a.Model.SelectConnection(rows[selected].Identity)
	}
	if selected < 0 {
		a.Model.SelectConnection("")
	}
}

// ------------------------------------------------------------------- files
func (a *App) filesPage(c *ui.Context, p palette) {
	s := a.strings
	// One page answers three questions about what processes hold: who owns a
	// path, which files a process has open, and which handles it holds. They
	// were two pages and two tables; the switch says which answer is asked
	// for, and the table below shows it.
	card(c, p, func() {
		segmented(c, p, &a.fileMode, s.Pages.Files,
			s.Files.ByPath, s.Files.ByProcess, s.Files.ByHandle)
		switch a.fileMode {
		case fileModeProcess:
			a.pidQuestion(c, p, &a.filePID, s.Files.Find, func(pid string) {
				a.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryProcess, PID: pid})
				a.pending = append(a.pending, a.refreshFiles)
			})
		case fileModeHandle:
			a.pidQuestion(c, p, &a.handlePID, s.Handles.Load, func(pid string) {
				a.Model.SetHandlePID(pid)
				a.pending = append(a.pending, a.refreshHandles)
			})
		default:
			a.pathQuestion(c, p)
		}
	})

	if a.fileMode == fileModeHandle {
		a.handlesTableForPage(c, p)
		return
	}
	a.filesTableForPage(c, p)
}

// Which question the merged page asks.
const (
	fileModeOwners = iota
	fileModeProcess
	fileModeHandle
)

// pidQuestion draws a question about one process.
func (a *App) pidQuestion(c *ui.Context, p palette, value *string, action string, find func(string)) {
	s := a.strings
	field(c, p, s.Files.PIDHint, "", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			// The field's own name differs from the label above it, so that a
			// screen reader, and a test, has one target rather than two with
			// the same words.
			textField(c, p, value, s.Files.PIDHint+" field").Width(180)
			primaryButton(c, p, action, func() { find(*value) })
		})
	})
}

// pathQuestion draws a question about one path, with the system's chooser.
func (a *App) pathQuestion(c *ui.Context, p palette) {
	s := a.strings
	field(c, p, s.Files.Path, s.Files.PathHint, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			textField(c, p, &a.filePath, s.Files.PathHint).Grow(1)
			// A path typed by hand is the rare case; pointing at a file is
			// what people do.
			button(c, p, s.Files.Browse, func() {
				a.pending = append(a.pending, a.browseForPath)
			})
			primaryButton(c, p, s.Files.Find, func() {
				a.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: a.filePath})
				a.pending = append(a.pending, a.refreshFiles)
			})
		})
	})
}

// filesTableForPage draws the rows of the two file questions.
func (a *App) filesTableForPage(c *ui.Context, p palette) {
	s := a.strings
	rows := a.Model.FileRows()
	if len(rows) == 0 {
		a.emptyForQuery(c, p, s.Pages.Files, a.Model.Files().Loaded, a.Model.Files().Complete)
		return
	}

	selected := indexOf(rows, a.Model.SelectedFileIdentity(), func(r desktop.FileRow) string { return r.Identity })
	a.filesTable.RowHeight = metrics.RowHeight
	a.filesTable.Key = func(i int) any { return rows[i].Key }
	a.filesTable.Label = func(i int) string { return rows[i].Owner.Path }
	a.filesTable.Selected = &selected
	order := desktopSort(a.Model.FileSort())
	a.filesTable.Sort = &order

	columns := []ui.TableColumn{
		{Title: s.Tables.PID, ID: "pid", Width: 96, Sortable: true},
		{Title: s.Tables.Process, ID: "process", Width: 150, Sortable: true},
		{Title: s.Tables.Path, ID: "path", Sortable: true},
		{Title: s.Tables.FD, ID: "fd", Width: 64},
		{Title: s.Tables.Access, ID: "access", Width: 90},
		{Title: s.Tables.Lock, ID: "lock", Width: 90},
	}
	ui.Table(c, &a.filesTable, columns, len(rows), func(row, col int) {
		owner := rows[row].Owner
		switch col {
		case 0:
			a.copyableText(c, p, strconv.FormatInt(int64(owner.PID), 10), s.Tables.PID)
		case 1:
			a.copyableText(c, p, owner.Process, s.Tables.Process)
		case 2:
			a.copyableText(c, p, owner.Path, s.Tables.Path)
		case 3:
			ui.Text(c, owner.FD).SingleLine()
		case 4:
			ui.Text(c, owner.Access).SingleLine()
		case 5:
			ui.Text(c, owner.LockState).SingleLine()
		}
	}).Grow(1)

	a.applyTableSort(desktop.KindFiles, order, a.Model.FileSort())
	if selected >= 0 && selected < len(rows) && rows[selected].Identity != a.Model.SelectedFileIdentity() {
		a.Model.SelectFile(rows[selected].Identity)
	}
	if selected < 0 {
		a.Model.SelectFile("")
	}
}

// handlesTableForPage draws the rows of the handle question.
func (a *App) handlesTableForPage(c *ui.Context, p palette) {
	s := a.strings
	rows := a.Model.HandleRows()
	if len(rows) == 0 {
		a.emptyForQuery(c, p, s.Pages.Handles, a.Model.Handles().Loaded, a.Model.Handles().Complete)
		return
	}

	selected := indexOf(rows, a.Model.SelectedHandleIdentity(), func(r desktop.HandleRow) string { return r.Identity })
	a.handlesTable.RowHeight = metrics.RowHeight
	a.handlesTable.Key = func(i int) any { return rows[i].Key }
	a.handlesTable.Label = func(i int) string { return rows[i].Handle.Type }
	a.handlesTable.Selected = &selected
	order := desktopSort(a.Model.HandleSort())
	a.handlesTable.Sort = &order

	columns := []ui.TableColumn{
		{Title: s.Tables.PID, ID: "pid", Width: 96, Sortable: true},
		{Title: s.Tables.Process, ID: "process", Width: 150},
		{Title: s.Tables.Type, ID: "type", Width: 110, Sortable: true},
		{Title: s.Tables.ID, ID: "id", Width: 84},
		{Title: s.Tables.Name, ID: "name", Sortable: true},
	}
	ui.Table(c, &a.handlesTable, columns, len(rows), func(row, col int) {
		handle := rows[row].Handle
		switch col {
		case 0:
			a.copyableText(c, p, strconv.FormatInt(int64(handle.PID), 10), s.Tables.PID)
		case 1:
			a.copyableText(c, p, handle.Process, s.Tables.Process)
		case 2:
			ui.Text(c, handle.Type).SingleLine()
		case 3:
			a.copyableText(c, p, handle.HandleID, s.Tables.ID)
		case 4:
			a.copyableText(c, p, handle.Name, s.Tables.Name)
		}
	}).Grow(1)

	a.applyTableSort(desktop.KindHandles, order, a.Model.HandleSort())
	if selected >= 0 && selected < len(rows) && rows[selected].Identity != a.Model.SelectedHandleIdentity() {
		a.Model.SelectHandle(rows[selected].Identity)
	}
	if selected < 0 {
		a.Model.SelectHandle("")
	}
}

// ------------------------------------------------------------------ shared

// searchBar draws the page's search box on its own row, above the table.
func (a *App) searchBar(c *ui.Context, p palette, placeholder string) {
	searchField(c, p, &a.searchText, placeholder)
}

// emptyState centres a message on an otherwise empty page.
func (a *App) emptyState(c *ui.Context, p palette, title, detail string) {
	ui.Column(c).Fill().Center().Gap(6).Children(func() {
		ui.Text(c, title).FontSize(14).Bold()
		if detail != "" {
			ui.Text(c, detail).FontSize(12).TextColor(p.muted())
		}
	})
}

// emptyForRows explains an empty table, in the order the reasons matter: a
// search that matched nothing, a collection that never ran, a scan the
// system partly refused, and only then a machine that really has none.
//
// The order is the point. On macOS most of a scan can be denied, and
// "Nothing to show" for a refused read is the one answer that makes a
// person stop looking.
func (a *App) emptyForRows(c *ui.Context, p palette, what string, loaded, complete bool) {
	s := a.strings
	// A collection in flight is not an empty machine: say it is loading,
	// or a person reads "nothing collected" while the window is working.
	if a.pageState() == desktop.StateLoading && !loaded {
		a.skeletonRows(c, p)
		return
	}
	if search := a.Model.Search(); strings.TrimSpace(search) != "" {
		a.emptyState(c, p, s.Empty.NothingMatches,
			fmt.Sprintf(s.Empty.NothingMatchesDetail, strings.ToLower(what), search))
		return
	}
	if !loaded {
		a.emptyState(c, p, s.Empty.NotCollected, s.Empty.NotCollectedHint)
		return
	}
	if !complete {
		a.emptyState(c, p, s.Empty.Refused, s.Empty.RefusedHint)
		return
	}
	a.emptyState(c, p, s.Empty.NothingToShow, "")
}

// pageState is the state of the page shown, for the empty states that need
// to tell "loading" from "none".
func (a *App) pageState() desktop.LoadState {
	state, _, _, _, _ := a.pageStatus()
	return state
}

// skeletonRows draws placeholder rows while a table's first collection
// runs: the shape of what is coming reads as progress, where an empty table
// reads as a machine with nothing on it.
func (a *App) skeletonRows(c *ui.Context, p palette) {
	ui.Column(c).Gap(10).Children(func() {
		for i := 0; i < 8; i++ {
			ui.Row(c).Height(metrics.RowHeight).Radius(6).
				Background(p.text().Alpha(0.06))
		}
	})
}

// emptyForQuery explains an empty answer to the Files or Handles question.
func (a *App) emptyForQuery(c *ui.Context, p palette, what string, loaded, complete bool) {
	s := a.strings
	if a.pageState() == desktop.StateLoading && !loaded {
		a.skeletonRows(c, p)
		return
	}
	if !loaded {
		a.emptyState(c, p, s.Empty.AskQuestion, s.Empty.AskQuestionHint)
		return
	}
	if !complete {
		a.emptyState(c, p, s.Empty.Refused, s.Empty.RefusedHint)
		return
	}
	a.emptyState(c, p, s.Empty.NothingToShow, "")
}

func indexOf[T any](rows []T, want string, identity func(T) string) int {
	if want == "" {
		return -1
	}
	for i, row := range rows {
		if identity(row) == want {
			return i
		}
	}
	return -1
}

func desktopSort(order desktop.SortOrder) ui.SortOrder {
	return ui.SortOrder{Column: order.Column, Descending: order.Descending}
}

// applyTableSort records what a header click asked for. The table reports
// its order as it was built, so a difference from the model's order is a
// click this frame.
func (a *App) applyTableSort(kind desktop.Kind, asked ui.SortOrder, current desktop.SortOrder) {
	if asked.Column == "" {
		return
	}
	if asked.Column == current.Column && asked.Descending == current.Descending {
		return
	}
	switch kind {
	case desktop.KindProcesses:
		a.Model.SortProcesses(asked.Column)
	case desktop.KindFiles:
		a.Model.SortFiles(asked.Column)
	case desktop.KindHandles:
		a.Model.SortHandles(asked.Column)
	}
}

func sortPIDs(pids []int32) {
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
}

func formatEndpoint(address string, port uint32) string {
	if address == "" && port == 0 {
		return ""
	}
	return address + ":" + strconv.FormatUint(uint64(port), 10)
}

// formatBytes renders a resident set the way a person reads it, with the
// exact byte count kept by the JSON and CSV outputs.
func formatBytes(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return strconv.FormatUint(bytes, 10) + " B"
	}
	value := float64(bytes)
	for _, name := range []string{"KiB", "MiB", "GiB", "TiB"} {
		value /= unit
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, name)
		}
	}
	return fmt.Sprintf("%.1f PiB", value/unit)
}

// formatTime renders a timestamp, and nothing for the zero time: a process
// whose start time the platform would not report has no start time, which
// is not 1 January of year 1.
func formatTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.Local().Format("2006-01-02 15:04:05")
}
