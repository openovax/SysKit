package desktopui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
	"github.com/openovax/syskit/internal/service"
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
		if a.narrow() {
			ui.Column(c).Gap(metrics.Gap).Children(func() {
				a.skeletonCards(c, p, 2)
				a.skeletonCards(c, p, 2)
			})
			return
		}
		a.skeletonCards(c, p, 4)
		return
	}

	data := section.Data
	ui.Column(c).Gap(metrics.Gap).Children(func() {
		// Four cards of one size: equal basis, one height, one line of
		// label, one of value, one of detail. A narrow window takes two
		// rows of two, where four in a row would squeeze the values past
		// their cards.
		stats := [][3]string{
			{s.Overview.Processes, strconv.Itoa(data.Processes), ""},
			// The port list carries listening sockets only, so the count is
			// the listeners; a second "listening" line would repeat it.
			{s.Overview.TCPPorts, strconv.Itoa(data.TCPPorts), ""},
			{s.Overview.UDPPorts, strconv.Itoa(data.UDPPorts), ""},
			{s.Overview.Connections, strconv.Itoa(data.TCPConnections + data.UDPConnections),
				fmt.Sprintf("%d tcp · %d udp", data.TCPConnections, data.UDPConnections)},
		}
		perRow := len(stats)
		if a.narrow() {
			perRow = 2
		}
		for i := 0; i < len(stats); i += perRow {
			ui.Row(c).Gap(metrics.Gap).Children(func() {
				for _, stat := range stats[i:min(i+perRow, len(stats))] {
					a.statCard(c, p, stat[0], stat[1], stat[2])
				}
			})
		}

		// Network ranks applications where the platform reports
		// per-process counters. Where it does not, the card keeps the
		// machine-wide figures rather than showing nothing.
		network := func() {
			if len(data.TopNetworkApps) > 0 {
				a.appCard(c, p, s.Overview.TopNetwork, networkRows(data.TopNetworkApps))
			} else if data.Network.Measured {
				a.networkCard(c, p, data.Network, data.NetworkPerApp, data.NetworkPerAppFailed)
			} else {
				a.notMeasuredCard(c, p, s.Overview.NetworkTitle, s.Overview.NetworkNotMeasured)
			}
		}
		// The rankings in two rows: what the machine computes with above,
		// what it moves below. Reading them in one row of three made a
		// comparison across unrelated measures. A narrow window stacks
		// them one card per row instead.
		if a.narrow() {
			ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
				a.appCard(c, p, s.Overview.TopCPU, cpuRows(data.TopCPUApps))
			})
			ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
				a.appCard(c, p, s.Overview.TopMemory, memoryRows(data.TopMemoryApps))
			})
			ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
				a.appCard(c, p, s.Overview.TopDisk, diskRows(data.TopDiskApps))
			})
			ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(network)
			return
		}
		ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
			a.appCard(c, p, s.Overview.TopCPU, cpuRows(data.TopCPUApps))
			a.appCard(c, p, s.Overview.TopMemory, memoryRows(data.TopMemoryApps))
		})
		ui.Row(c).Gap(metrics.Gap).AlignItems(ui.Stretch).Children(func() {
			a.appCard(c, p, s.Overview.TopDisk, diskRows(data.TopDiskApps))
			network()
		})
	})
}

// appRow is one line of an application card: the name a person copies, the
// measures the card ranks by, how many processes the totals cover, and the
// processes themselves, which the row's action ends.
type appRow struct {
	name, value string
	processes   int
	pids        []int32
}

// cpuRows ranks applications by the processor share of the processes they
// run. A browser with twelve renderers reads as one line, which is the
// application a person would close, not one renderer of it.
func cpuRows(apps []domain.AppUsage) []appRow {
	rows := make([]appRow, len(apps))
	for i, app := range apps {
		rows[i] = appRow{app.Name, fmt.Sprintf("%.1f%%", app.CPUPercent), app.Processes, app.PIDs}
	}
	return rows
}

// memoryRows ranks applications by the resident memory of the processes
// they run.
func memoryRows(apps []domain.AppUsage) []appRow {
	rows := make([]appRow, len(apps))
	for i, app := range apps {
		rows[i] = appRow{app.Name, formatBytes(app.MemoryRSS), app.Processes, app.PIDs}
	}
	return rows
}

func diskRows(apps []domain.AppIO) []appRow {
	rows := make([]appRow, len(apps))
	for i, app := range apps {
		rows[i] = appRow{app.Name,
			formatBytes(app.ReadBytes) + " ↓ " + formatBytes(app.WriteBytes) + " ↑", app.Processes, app.PIDs}
	}
	return rows
}

func networkRows(apps []domain.AppTraffic) []appRow {
	rows := make([]appRow, len(apps))
	for i, app := range apps {
		rows[i] = appRow{app.Name,
			formatBytes(app.RecvBytes) + " ↓ " + formatBytes(app.SendBytes) + " ↑", app.Processes, app.PIDs}
	}
	return rows
}

// appCard lists the applications a measure puts first. The name and its
// copy button sit together at the start of the row: the button copies the
// name a person reads, and hugs it instead of drifting to the row's edge.
//
// The card carries no caption of its own: what it ranks is said by its
// title, and a line under every card telling a person the same thing four
// times crowded the page.
func (a *App) appCard(c *ui.Context, p palette, title string, rows []appRow) {
	s := a.strings
	ui.Column(c).Grow(1).Basis(0).Children(func() {
		card(c, p, func() {
			sectionTitle(c, p, title)
			if len(rows) == 0 {
				caption(c, p, s.Overview.NothingRanked)
				return
			}
			ui.Column(c).Gap(2).Children(func() {
				for _, row := range rows {
					ui.Row(c).Padding(6, 8).Gap(8).Radius(6).
						AlignItems(ui.Center).Children(func() {
						ui.Row(c).Grow(1).Gap(4).AlignItems(ui.Center).Children(func() {
							name := ui.Text(c, row.name).FontSize(12).SingleLine()
							if utf8.RuneCountInString(row.name) > tipAt {
								name.Tooltip(row.name)
							}
							a.copyButton(c, p, row.name, s.Tables.Name)
							// A summed total over several processes says
							// how many: the name alone would not.
							if row.processes > 1 {
								ui.Text(c, "· "+strconv.Itoa(row.processes)).FontSize(10).
									TextColor(p.muted()).SingleLine()
							}
						})
						ui.Text(c, row.value).FontSize(11).
							TextColor(p.muted()).Shrink(0)
						a.rankingKill(c, p, row)
					})
				}
			})
		}).Grow(1)
	})
}

// rankingKill is the action at the end of a ranked row: it ends the
// application's processes, after a confirmation that names them. One
// process opens the single confirmation, several the group one that says
// how many. A row with no PIDs - a total the platform could not attribute
// to a process - offers no action it could not carry out.
func (a *App) rankingKill(c *ui.Context, p palette, row appRow) {
	if len(row.pids) == 0 {
		return
	}
	s := a.strings
	hint := s.Details.KillHint
	if len(row.pids) > 1 {
		hint = s.Kill.GroupTitle
	}
	action := ui.Button(c, "").Label(s.Details.Kill+" "+row.name).
		Description(hint).Padding(2, 4).Radius(5).Shrink(0)
	if action.Clicked() {
		pids := append([]int32(nil), row.pids...)
		name := row.name
		a.pending = append(a.pending, func() {
			if len(pids) == 1 {
				a.openKillPID(pids[0])
			} else {
				a.openKillGroup(name, pids)
			}
		})
	}
	action.Children(func() {
		ui.Icon(c, iconStop).Size(11, 11).TextColor(p.danger())
	})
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
		}).Grow(1)
	})
}

// networkCard shows the machine's own traffic: the rate since the last
// collection on top, the totals since boot underneath.
func (a *App) networkCard(c *ui.Context, p palette, network domain.NetworkStats, perApp, perAppFailed bool) {
	s := a.strings
	ui.Column(c).Grow(1).Basis(0).Children(func() {
		card(c, p, func() {
			sectionTitle(c, p, s.Overview.NetworkTitle)
			// The figures take the room a ranked list would, so that this
			// card is the same size as the one beside it and the numbers sit
			// in the middle of it rather than at the top of an empty box.
			ui.Row(c).Grow(1).Justify(ui.Center).AlignItems(ui.Center).Gap(32).Children(func() {
				a.networkFigure(c, p, s.Overview.NetworkRecv, "↓",
					network.RecvRate, network.RateKnown, network.RecvBytes, s.Overview.NetworkSinceBoot)
				a.networkFigure(c, p, s.Overview.NetworkSend, "↑",
					network.SendRate, network.RateKnown, network.SendBytes, s.Overview.NetworkSinceBoot)
			})
			// These totals cover the machine. Saying so is what keeps an
			// empty ranking from reading as "no application used the
			// network" on a platform without per-process counters.
			switch {
			case perAppFailed:
				caption(c, p, s.Overview.NetworkPerAppFailed)
			case !perApp:
				caption(c, p, s.Overview.NetworkPerAppNotMeasured)
			}
		}).Grow(1)
	})
}

func (a *App) networkFigure(c *ui.Context, p palette, name, arrow string, rate float64, rateKnown bool, total uint64, since string) {
	value := arrow + " —"
	if rateKnown {
		value = arrow + " " + formatRate(rate)
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, name).FontSize(12).TextColor(p.muted()).SingleLine()
		ui.Text(c, value).FontSize(20).Bold().SingleLine()
		caption(c, p, formatBytes(total)+" "+since)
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
// Every card is the same height, detail line or not: a card that grew with
// its detail would leave its neighbours uneven. A fixed height and a fixed
// number of lines keep the row even, and an empty detail is drawn as an
// empty line rather than left out.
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
	// The page reads either as a parent/child tree or as a flat list.
	if a.viewAsTree {
		a.processesTreePage(c, p, s)
		return
	}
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

	// A narrow window keeps the columns the page is opened for: what the
	// process is, what it costs and the action on it. The parent, the user
	// and the state stay in the details card.
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.Tables.PID, ID: "pid", Width: 88, Sortable: true}, func(row int) {
		a.copyableText(c, p, strconv.FormatInt(int64(rows[row].Process.PID), 10), s.Tables.PID)
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.PPID, ID: "ppid", Width: 84}, func(row int) {
			ui.Text(c, strconv.FormatInt(int64(rows[row].Process.PPID), 10)).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.Name, ID: "name", MinWidth: 144, Sortable: true}, func(row int) {
		a.copyableText(c, p, rows[row].Process.Name, s.Tables.Name)
	})
	add(ui.TableColumn{Title: s.Tables.CPU, ID: "cpu", Width: 78, Align: ui.End, Sortable: true}, func(row int) {
		process := rows[row].Process
		ui.Text(c, metricOrDash(process.MetricsUnknown, fmt.Sprintf("%.1f", process.CPUPercent))).SingleLine()
	})
	add(ui.TableColumn{Title: s.Tables.Memory, ID: "memory", Width: 84, Align: ui.End, Sortable: true}, func(row int) {
		process := rows[row].Process
		ui.Text(c, metricOrDash(process.MetricsUnknown, formatBytes(process.MemoryRSS))).SingleLine()
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.DiskRead, ID: "disk_read", Width: 94, Align: ui.End, Sortable: true}, func(row int) {
			process := rows[row].Process
			ui.Text(c, metricOrDash(process.MetricsUnknown, formatRate(process.DiskReadRate))).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.DiskWrite, ID: "disk_write", Width: 94, Align: ui.End, Sortable: true}, func(row int) {
			process := rows[row].Process
			ui.Text(c, metricOrDash(process.MetricsUnknown, formatRate(process.DiskWriteRate))).SingleLine()
		})
		// A process's network traffic has no per-process counter on Windows,
		// which Task Manager does not show either; the connections it holds do
		// have one, and the number is what the column carries.
		add(ui.TableColumn{Title: s.Tables.Connections, ID: "connections", Width: 64, Align: ui.End, Sortable: true}, func(row int) {
			if !rows[row].ConnectionsKnown {
				ui.Text(c, "—").SingleLine()
				return
			}
			ui.Text(c, strconv.Itoa(rows[row].Connections)).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.User, ID: "user", Width: 88}, func(row int) {
			ui.Text(c, accountName(rows[row].Process.Username)).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.Status, ID: "status", Width: 76}, func(row int) {
			// The platform reports a state in its own words; the reader
			// gets theirs.
			ui.Text(c, s.ProcessStateName(rows[row].Process.Status)).SingleLine()
		})
	}
	// Ending a process is the action the page is opened for half the time,
	// so every row carries it.
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 88, Fixed: true}, func(row int) {
		if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
			Description(s.Details.KillHint).Clicked() {
			row := rows[row]
			a.pending = append(a.pending, func() { a.openKill(row) })
		}
	})
	ui.Table(c, &a.processesTable, columns, len(rows), func(row, col int) {
		cells[col](row)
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

// openSearchedProcessFolders opens the path to each search match, and closes
// the folders an earlier search opened for a match that is no longer there.
// A folder the person opened by hand is not in the set, so it stays open.
func (a *App) openSearchedProcessFolders(open []string) {
	wanted := make(map[string]struct{}, len(open))
	for _, key := range open {
		wanted[key] = struct{}{}
	}
	for key := range a.processTreeAutoOpen {
		if _, still := wanted[key]; !still {
			a.processesTree.Open.Remove(key)
			delete(a.processTreeAutoOpen, key)
		}
	}
	if len(open) == 0 {
		return
	}
	if a.processTreeAutoOpen == nil {
		a.processTreeAutoOpen = make(map[string]struct{}, len(open))
	}
	for _, key := range open {
		if a.processesTree.Open.Has(key) {
			continue
		}
		a.processesTree.Open.Add(key)
		a.processTreeAutoOpen[key] = struct{}{}
	}
}

// processTree returns the processes page's tree, built once per change of its
// inputs: the heading counts it, then the page draws it.
func (a *App) processTree() desktop.ProcessTree {
	rows := a.Model.Processes().Rows
	search := a.Model.Search()
	order := a.Model.ProcessSort()
	if a.processTreeCache.stale(rows, search, order) {
		tree := a.Model.ProcessTree()
		if !a.processTreeCache.sameRoots(tree) {
			a.processesGeneration++
			a.processesTree.Generation = a.processesGeneration
		}
		a.processTreeCache.store(tree, rows, search, order)
		a.openSearchedProcessFolders(tree.Open)
	}
	return a.processTreeCache.tree
}

// processesTreePage draws the processes as a parent/child tree. The single
// launchd or init root is lifted, so its children are the top-level rows;
// every branch below stays folded until a person opens it. The rows are the
// same ones the list shows, ordered the same way, so switching views keeps
// the order.
func (a *App) processesTreePage(c *ui.Context, p palette, s *i18n.Strings) {
	a.searchBar(c, p, s.Chrome.SearchHint)
	rows := a.Model.Processes().Rows
	if len(rows) == 0 {
		a.emptyForRows(c, p, s.Pages.Processes, a.Model.Processes().Loaded, a.Model.Processes().Complete)
		return
	}

	modelOrder := a.Model.ProcessSort()
	tree := a.processTree()
	if len(tree.Roots) == 0 {
		a.emptyForRows(c, p, s.Pages.Processes, true, a.Model.Processes().Complete)
		return
	}
	byKey := tree.ByKey
	roots := make([]string, len(tree.Roots))
	for i, node := range tree.Roots {
		roots[i] = node.Key
	}
	a.processesTree.List.RowHeight = metrics.RowHeight
	order := desktopSort(modelOrder)
	a.processesTree.List.Sort = &order
	children := func(key string) []string {
		node, ok := byKey[key]
		if !ok || len(node.Children) == 0 {
			return nil
		}
		keys := make([]string, len(node.Children))
		for i, child := range node.Children {
			keys[i] = child.Key
		}
		return keys
	}
	selected := treeRowIndex(tree.Roots, &a.processesTree.Open, a.Model.SelectedProcessIdentity())
	a.processesTree.List.Selected = &selected

	var columns []ui.TableColumn
	var cells []func(key string)
	add := func(column ui.TableColumn, cell func(key string)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	// The name leads, because the outline indents the row it opens and draws
	// the arrow in the first column.
	add(ui.TableColumn{Title: s.Tables.Name, ID: "name", MinWidth: 144, Sortable: true}, func(key string) {
		a.copyableText(c, p, byKey[key].Row.Process.Name, s.Tables.Name)
	})
	add(ui.TableColumn{Title: s.Tables.PID, ID: "pid", Width: 88, Sortable: true}, func(key string) {
		a.copyableText(c, p, strconv.FormatInt(int64(byKey[key].Row.Process.PID), 10), s.Tables.PID)
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.PPID, ID: "ppid", Width: 84}, func(key string) {
			ui.Text(c, strconv.FormatInt(int64(byKey[key].Row.Process.PPID), 10)).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.CPU, ID: "cpu", Width: 78, Align: ui.End, Sortable: true}, func(key string) {
		process := byKey[key].Row.Process
		ui.Text(c, metricOrDash(process.MetricsUnknown, fmt.Sprintf("%.1f", process.CPUPercent))).SingleLine()
	})
	add(ui.TableColumn{Title: s.Tables.Memory, ID: "memory", Width: 84, Align: ui.End, Sortable: true}, func(key string) {
		process := byKey[key].Row.Process
		ui.Text(c, metricOrDash(process.MetricsUnknown, formatBytes(process.MemoryRSS))).SingleLine()
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.DiskRead, ID: "disk_read", Width: 94, Align: ui.End, Sortable: true}, func(key string) {
			process := byKey[key].Row.Process
			ui.Text(c, metricOrDash(process.MetricsUnknown, formatRate(process.DiskReadRate))).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.DiskWrite, ID: "disk_write", Width: 94, Align: ui.End, Sortable: true}, func(key string) {
			process := byKey[key].Row.Process
			ui.Text(c, metricOrDash(process.MetricsUnknown, formatRate(process.DiskWriteRate))).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.Connections, ID: "connections", Width: 64, Align: ui.End, Sortable: true}, func(key string) {
			row := byKey[key].Row
			if !row.ConnectionsKnown {
				ui.Text(c, "—").SingleLine()
				return
			}
			ui.Text(c, strconv.Itoa(row.Connections)).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.User, ID: "user", Width: 88}, func(key string) {
			ui.Text(c, accountName(byKey[key].Row.Process.Username)).SingleLine()
		})
		add(ui.TableColumn{Title: s.Tables.Status, ID: "status", Width: 76}, func(key string) {
			ui.Text(c, s.ProcessStateName(byKey[key].Row.Process.Status)).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 88, Fixed: true}, func(key string) {
		row := byKey[key].Row
		if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
			Description(s.Details.KillHint).Clicked() {
			a.pending = append(a.pending, func() { a.openKill(row) })
		}
	})
	ui.OutlineTable(c, &a.processesTree, columns, roots, children, func(key string, col int) {
		cells[col](key)
	}).Grow(1)
	a.applyTableSort(desktop.KindProcesses, order, a.Model.ProcessSort())

	// A click on a row chooses it; a process that left the tree, as the
	// search does to the ones beside a match, takes its selection with it.
	current := a.Model.SelectedProcessIdentity()
	switch {
	case selected >= 0 && selected < a.processesTree.Rows():
		if key := a.processesTree.Item(selected); key != current {
			a.Model.SelectProcess(key)
		}
	case selected < 0:
		if _, ok := byKey[current]; !ok && current != "" {
			a.Model.SelectProcess("")
		}
	}

	if chosen, ok := a.Model.SelectedProcess(); ok {
		if a.detailsOpen {
			a.processDetails(c, p, chosen)
		} else if ui.Button(c, s.Details.Show).FontSize(12).
			Radius(metrics.ControlRadius).Clicked() {
			a.detailsOpen = true
		}
	}
}

// treeRowIndex returns the outline row that shows key, walking the roots and
// the folders open as the outline does, or -1 when the row is folded away.
func treeRowIndex(roots []desktop.ProcessNode, open *ui.Selection[string], key string) int {
	if key == "" {
		return -1
	}
	row := 0
	var walk func(node desktop.ProcessNode) bool
	walk = func(node desktop.ProcessNode) bool {
		if node.Key == key {
			return true
		}
		row++
		if len(node.Children) > 0 && open.Has(node.Key) {
			for _, child := range node.Children {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	for _, root := range roots {
		if walk(root) {
			return row
		}
	}
	return -1
}

// detailFor returns a process as its full read reports it, and asks for
// that read when the frame needs a field only it carries.
//
// The periodic table list leaves the command line and the thread count
// out; the details card, the termination confirmation and the copy buttons
// beside them show them. The ask happens once per list, so a frame drawn
// before the answer lands does not ask again.
func (a *App) detailFor(process domain.Process) domain.Process {
	identity := processIdentityOf(process)
	if full, ok := a.Model.ProcessDetail(identity); ok {
		return full
	}
	if a.Model.NeedsProcessDetail(identity) && a.Controller != nil {
		pid := identity
		a.pending = append(a.pending, func() { a.Controller.RefreshProcessDetail(a.ctx, pid) })
	}
	return process
}

func (a *App) processDetails(c *ui.Context, p palette, chosen desktop.ProcessRow) {
	s := a.strings
	process := a.detailFor(chosen.Process)
	fields := [][2]string{
		{s.Tables.PID, strconv.FormatInt(int64(process.PID), 10)},
		{s.Details.ParentPID, strconv.FormatInt(int64(process.PPID), 10)},
		{s.Tables.Executable, process.Executable},
		{s.Tables.Cmdline, process.Cmdline},
		{s.Tables.User, accountName(process.Username)},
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
				Description(s.Details.KillHint).Clicked() {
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
	// when a collection lands or the search does. It is built then and
	// kept: rebuilding it in every frame would walk every row again for
	// each pointer move.
	processes := a.Model.Processes().Rows
	search := a.Model.Search()
	if a.portTreeCache.stale(ports, processes, search) {
		tree := service.BuildPortTree(
			service.FilterPortsByQuery(ports, service.ParseQuery(search)),
			processes,
		)
		// Groups start folded: the page opens on the applications that hold
		// ports, and a person opens the one they want to read. Opening every
		// group made the page a wall of rows, and closing one fought the
		// next frame that reopened it.
		// Only another set of rows, in another order, invalidates the rows
		// the outline kept. A collection that updates values over the same
		// keys - a port's state, a process's name - draws them anew without
		// the walk, where bumping the generation for every refresh made the
		// outline re-walk every open folder twice a tick.
		if !a.portTreeCache.sameRows(tree) {
			a.portsGeneration++
			a.portsTree.Generation = a.portsGeneration
		}
		a.portTreeCache.store(tree, ports, processes, search)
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

	// A narrow window keeps the program, its port and the action: the
	// protocol and the state are details of a socket, not what the page is
	// opened to find.
	var columns []ui.TableColumn
	var cells []func(key string)
	add := func(column ui.TableColumn, cell func(key string)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.Tables.Name, ID: "name"}, func(key string) {
		if node, ok := byKey[key]; ok {
			a.portNameCell(c, p, node)
		}
	})
	add(ui.TableColumn{Title: s.Tables.Port, ID: "port", Width: 90, Align: ui.End}, func(key string) {
		if node, ok := byKey[key]; ok && node.IsLeaf() {
			port := strconv.FormatUint(uint64(node.Port.LocalPort), 10)
			a.copyableText(c, p, port, s.Tables.Port)
		}
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.Protocol, ID: "protocol", Width: 130}, func(key string) {
			if node, ok := byKey[key]; ok && node.IsLeaf() {
				ui.Text(c, strings.ToUpper(node.Port.Protocol)).SingleLine()
			}
		})
		add(ui.TableColumn{Title: s.Tables.State, ID: "state", Width: 100}, func(key string) {
			if node, ok := byKey[key]; ok && node.IsLeaf() {
				ui.Text(c, node.Port.State).SingleLine()
			}
		})
	}
	// Every level carries the action its own size calls for: a port's row
	// ends the process holding it, a process's row ends that process, and
	// an application's row ends all of its processes, after a confirmation
	// that says how many.
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 112, Fixed: true}, func(key string) {
		if node, ok := byKey[key]; ok {
			a.portKillCell(c, p, node)
		}
	})
	ui.OutlineTable(c, &a.portsTree, columns, roots, children, func(key string, col int) {
		cells[col](key)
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
			Description(s.Details.KillHint).Clicked() {
			a.pending = append(a.pending, func() { a.openKillPID(pid) })
		}
	case service.NodeProcess:
		if node.PID == 0 {
			return
		}
		pid := node.PID
		if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
			Description(s.Details.KillHint).Clicked() {
			a.pending = append(a.pending, func() { a.openKillPID(pid) })
		}
	case service.NodeApplication:
		pids := processPIDs(node)
		if len(pids) == 0 {
			return
		}
		if ui.Button(c, s.Kill.ConfirmAllShort).FontSize(11).Radius(6).
			Description(s.Kill.GroupTitle).Clicked() {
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
	// The PID leads: a connection is acted on by its process - killed,
	// traced, read for what else it holds - and the PID is the handle to it.
	// It carries its own copy button, since pasting a PID into a terminal is
	// the first thing a person does with it.
	// The state is the first column to go in a narrow window: it is a word
	// about a connection, where the endpoints are the connection itself.
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.Tables.PID, ID: "pid", Width: 110}, func(row int) {
		pid := strconv.FormatInt(int64(rows[row].Connection.PID), 10)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, pid).SingleLine()
			a.copyButton(c, p, pid, s.Tables.PID)
		})
	})
	add(ui.TableColumn{Title: s.Tables.Protocol, ID: "protocol", Width: 90}, func(row int) {
		ui.Text(c, rows[row].Connection.Protocol).SingleLine()
	})
	add(ui.TableColumn{Title: s.Tables.Local, ID: "local"}, func(row int) {
		connection := rows[row].Connection
		a.copyableText(c, p, formatEndpoint(connection.LocalAddr, connection.LocalPort), s.Tables.Local)
	})
	add(ui.TableColumn{Title: s.Tables.Remote, ID: "remote"}, func(row int) {
		connection := rows[row].Connection
		if address := formatEndpoint(connection.RemoteAddr, connection.RemotePort); address != "" {
			a.copyableText(c, p, address, s.Tables.Remote)
		}
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.State, ID: "state", Width: 130}, func(row int) {
			ui.Text(c, rows[row].Connection.State).SingleLine()
		})
	}
	ui.Table(c, &a.networkTable, columns, len(rows), func(row, col int) {
		cells[col](row)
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
	// path, which files a process has open, and which handles it holds. The
	// switch says which answer is asked for, and the table below shows it.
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
		a.emptyForQuery(c, p)
		return
	}

	selected := indexOf(rows, a.Model.SelectedFileIdentity(), func(r desktop.FileRow) string { return r.Identity })
	a.filesTable.RowHeight = metrics.RowHeight
	a.filesTable.Key = func(i int) any { return rows[i].Key }
	a.filesTable.Label = func(i int) string { return rows[i].Owner.Path }
	a.filesTable.Selected = &selected
	order := desktopSort(a.Model.FileSort())
	a.filesTable.Sort = &order

	// Which process holds a path is the question; the access mode is left out
	// of a narrow window.
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.Tables.PID, ID: "pid", Width: 96, Sortable: true}, func(row int) {
		a.copyableText(c, p, strconv.FormatInt(int64(rows[row].Owner.PID), 10), s.Tables.PID)
	})
	add(ui.TableColumn{Title: s.Tables.Process, ID: "process", Width: 150, Sortable: true}, func(row int) {
		a.copyableText(c, p, rows[row].Owner.Process, s.Tables.Process)
	})
	add(ui.TableColumn{Title: s.Tables.Path, ID: "path", Sortable: true}, func(row int) {
		a.copyableText(c, p, rows[row].Owner.Path, s.Tables.Path)
	})
	add(ui.TableColumn{Title: s.Tables.FD, ID: "fd", Width: 64}, func(row int) {
		ui.Text(c, rows[row].Owner.FD).SingleLine()
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.Access, ID: "access", Width: 90}, func(row int) {
			ui.Text(c, rows[row].Owner.Access).SingleLine()
		})
	}
	// The owner is what the page is opened to find, and the two ways to free
	// the file: end the process, or close just the handle it holds.
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 190, Fixed: true}, func(row int) {
		owner := rows[row].Owner
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, s.Details.Kill).FontSize(11).Radius(6).
				Description(s.Details.KillHint).Clicked() {
				pid := owner.PID
				a.pending = append(a.pending, func() { a.openKillPID(pid) })
			}
			if a.canReleaseHandles() && owner.FD != "" {
				if ui.Button(c, s.Release.Button).FontSize(11).Radius(6).
					Description(s.Release.Hint).Clicked() {
					chosen := owner
					a.pending = append(a.pending, func() { a.pendingRelease = &chosen })
				}
			}
		})
	})
	ui.Table(c, &a.filesTable, columns, len(rows), func(row, col int) {
		cells[col](row)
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
		a.emptyForQuery(c, p)
		return
	}

	selected := indexOf(rows, a.Model.SelectedHandleIdentity(), func(r desktop.HandleRow) string { return r.Identity })
	a.handlesTable.RowHeight = metrics.RowHeight
	a.handlesTable.Key = func(i int) any { return rows[i].Key }
	a.handlesTable.Label = func(i int) string { return rows[i].Handle.Type }
	a.handlesTable.Selected = &selected
	order := desktopSort(a.Model.HandleSort())
	a.handlesTable.Sort = &order

	// A narrow window keeps the PID, the handle and its name: the process
	// name and the handle type repeat down the rows.
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.Tables.PID, ID: "pid", Width: 96, Sortable: true}, func(row int) {
		a.copyableText(c, p, strconv.FormatInt(int64(rows[row].Handle.PID), 10), s.Tables.PID)
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.Tables.Process, ID: "process", Width: 150}, func(row int) {
			a.copyableText(c, p, rows[row].Handle.Process, s.Tables.Process)
		})
		add(ui.TableColumn{Title: s.Tables.Type, ID: "type", Width: 110, Sortable: true}, func(row int) {
			ui.Text(c, rows[row].Handle.Type).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.ID, ID: "id", Width: 84}, func(row int) {
		a.copyableText(c, p, rows[row].Handle.HandleID, s.Tables.ID)
	})
	add(ui.TableColumn{Title: s.Tables.Name, ID: "name", Sortable: true}, func(row int) {
		a.copyableText(c, p, rows[row].Handle.Name, s.Tables.Name)
	})
	ui.Table(c, &a.handlesTable, columns, len(rows), func(row, col int) {
		cells[col](row)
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

// emptyForQuery explains an empty answer to the Files or Handles question:
// a question that has not been asked yet, one that failed, one the system
// partly refused, and only then a question that really has no rows.
func (a *App) emptyForQuery(c *ui.Context, p palette) {
	s := a.strings
	section := a.section()
	if section.State == desktop.StateLoading && !section.Loaded {
		a.skeletonRows(c, p)
		return
	}
	if section.State == desktop.StateFailed && !section.Loaded {
		// The question ran and could not be answered. Saying "ask a
		// question" here contradicted the failed pill beside the title.
		a.emptyState(c, p, s.Empty.CouldNotAnswer, s.Empty.CouldNotAnswerHint)
		return
	}
	if !section.Loaded {
		a.emptyState(c, p, s.Empty.AskQuestion, s.Empty.AskQuestionHint)
		return
	}
	if !section.Complete {
		// The scan answered with what it could read: some processes' handles
		// were refused, which is expected, and that is not the same as a
		// question that could not be answered.
		a.emptyState(c, p, s.Empty.PartialNothing, s.Empty.PartialNothingHint)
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
		// The rows are in a new order, so the head of that order is what a
		// person asked to see. Left alone, the table sits at a scroll offset
		// that points into the middle.
		if a.viewAsTree {
			a.processesTree.List.ScrollTo(0, ui.Start)
		} else {
			a.processesTable.ScrollTo(0, ui.Start)
		}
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

// accountName is the account part of a name a platform reports as
// "DOMAIN\name" or "HOST\name": the table shows the person, not the device
// they signed in on.
func accountName(username string) string {
	if i := strings.LastIndexByte(username, '\\'); i >= 0 {
		return username[i+1:]
	}
	return username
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
