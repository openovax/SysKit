package desktopui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/hostsfile"
)

// Editing the hosts file.
//
// The page keeps the document it read and a draft per mapping. An untouched
// row writes back from its original line, so a save changes what was edited
// and nothing else. Saving asks the system for the privileges the write
// needs; everything here prepares and reports that one elevated step.

// hostsRowHeight is a mapping row: taller than the fields it holds, so the
// cells keep air above and below the boxes.
const hostsRowHeight = 46

// hostsField is the input one mapping row edits.
func hostsField(c *ui.Context, p palette, value *string, label string, onEdit func()) ui.Element {
	field := ui.TextInput(c, value).
		Label(label).
		FontSize(12).
		Height(32).
		Radius(metrics.ControlRadius).
		Background(p.sunken()).
		BorderWidth(1).
		BorderColor(p.hairline()).
		PaddingX(8)
	if onEdit != nil {
		field = field.OnChange(onEdit)
	}
	return field
}

// hostsRow is one mapping on the page, with the values it was built from so
// that an untouched row is not rewritten.
type hostsRow struct {
	id          int
	address     string
	names       string
	comment     string
	enabled     bool
	origAddress string
	origNames   string
	origComment string
	origEnabled bool
	newRow      bool
}

func (r hostsRow) dirty() bool {
	if r.newRow {
		return true
	}
	return r.address != r.origAddress || r.names != r.origNames ||
		r.comment != r.origComment || r.enabled != r.origEnabled
}

// loadHosts reads the hosts file from the machine.
func (a *App) loadHosts() {
	services := a.services()
	if services == nil || services.Hosts == nil {
		a.hostsState = desktop.StateFailed
		a.hostsErr = a.strings.Hosts.Unavailable
		return
	}
	a.hostsState = desktop.StateLoading
	a.hostsErr = ""
	a.hostsTried = true
	window := a.Window
	go func() {
		file, err := services.Hosts.Load(a.ctx)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			// A load that lands after the person started editing must not
			// replace what they are looking at: the write that follows is
			// theirs to decide, and the page already says it is edited.
			if a.hostsTouched || a.hostsRawEdited {
				return
			}
			if err != nil {
				a.hostsState = desktop.StateFailed
				a.hostsErr = fmt.Sprintf(a.strings.Hosts.LoadFailed, err)
				return
			}
			a.hostsFile = file
			a.hostsLoaded = true
			a.hostsState = desktop.StateReady
			a.hostsErr = ""
			a.hostsAt = time.Now()
			a.hostsView = 0
			a.hostsViewSeen = 0
			a.hostsRaw = ""
			a.hostsTouched = false
			a.hostsRawEdited = false
			a.hostsDiskRaw = string(hostsfile.Render(file.Lines, file.EOL, false))
			a.rebuildHostsDrafts()
		}
		if window != nil {
			window.Update(apply)
			return
		}
		apply()
	}()
}

// rebuildHostsDrafts takes the document as read: one draft per mapping.
func (a *App) rebuildHostsDrafts() {
	a.hostsDrafts = a.hostsDrafts[:0]
	next := 0
	for _, line := range a.hostsFile.Lines {
		if line.Kind != domain.HostsLineEntry && line.Kind != domain.HostsLineDisabled {
			continue
		}
		next++
		a.hostsDrafts = append(a.hostsDrafts, hostsRow{
			id:          next,
			address:     line.Entry.Address,
			names:       strings.Join(line.Entry.Names, " "),
			comment:     line.Entry.Comment,
			enabled:     line.Entry.Enabled,
			origAddress: line.Entry.Address,
			origNames:   strings.Join(line.Entry.Names, " "),
			origComment: line.Entry.Comment,
			origEnabled: line.Entry.Enabled,
		})
	}
}

// syncHostsLines writes the drafts back into the document, marking edited
// entries so that Render writes them from their fields and leaves the rest
// byte for byte.
func (a *App) syncHostsLines() {
	cursor := 0
	for index := range a.hostsFile.Lines {
		line := &a.hostsFile.Lines[index]
		if line.Kind != domain.HostsLineEntry && line.Kind != domain.HostsLineDisabled {
			continue
		}
		if cursor >= len(a.hostsDrafts) {
			break
		}
		row := a.hostsDrafts[cursor]
		cursor++
		line.Entry.Address = strings.TrimSpace(row.address)
		line.Entry.Names = strings.Fields(row.names)
		line.Entry.Comment = strings.TrimSpace(row.comment)
		line.Entry.Enabled = row.enabled
		line.Dirty = row.dirty()
		line.Kind = domain.HostsLineEntry
		if !row.enabled {
			line.Kind = domain.HostsLineDisabled
		}
	}
}

func (a *App) addHostsRow() {
	a.syncHostsLines()
	a.hostsFile.Lines = append(a.hostsFile.Lines, domain.HostsLine{
		Kind:  domain.HostsLineEntry,
		Entry: domain.HostsEntry{Enabled: true},
		EOL:   a.hostsFile.EOL,
		Dirty: true,
	})
	next := 1
	for _, row := range a.hostsDrafts {
		if row.id >= next {
			next = row.id + 1
		}
	}
	a.hostsDrafts = append(a.hostsDrafts, hostsRow{id: next, enabled: true, newRow: true})
	a.hostsTouched = true
}

func (a *App) deleteHostsRow(index int) {
	if index < 0 || index >= len(a.hostsDrafts) {
		return
	}
	a.syncHostsLines()
	lines := make([]domain.HostsLine, 0, len(a.hostsFile.Lines))
	cursor := 0
	removed := false
	for _, line := range a.hostsFile.Lines {
		isEntry := line.Kind == domain.HostsLineEntry || line.Kind == domain.HostsLineDisabled
		if isEntry {
			if cursor == index {
				cursor++
				removed = true
				continue
			}
			cursor++
		}
		lines = append(lines, line)
	}
	if !removed {
		return
	}
	a.hostsFile.Lines = lines
	// Remove only the deleted row's draft. Rebuilding every draft here reset
	// the remaining rows' originals to the values they were being edited to,
	// so they stopped counting as dirty; Render then wrote their untouched
	// Raw lines and a save silently dropped every other edit on the page.
	a.hostsDrafts = append(a.hostsDrafts[:index], a.hostsDrafts[index+1:]...)
	a.hostsTouched = true
}

// hostsDirty reports whether the page holds changes a save would write. It
// follows the page's own change events, so a view switch never clears it.
func (a *App) hostsDirty() bool {
	return a.hostsTouched
}

// applyHostsViewChange turns the document into the raw text on the way out,
// and the raw text back into rows on the way in — but only when the text was
// edited. A view switch on its own must not change anything: parsing back a
// text nobody typed would rebuild the rows from it and lose the drafts.
func (a *App) applyHostsViewChange() {
	if a.hostsView == a.hostsViewSeen || !a.hostsLoaded {
		return
	}
	services := a.services()
	if services == nil || services.Hosts == nil {
		a.hostsView = a.hostsViewSeen
		return
	}
	if a.hostsView == 1 {
		a.syncHostsLines()
		a.hostsRaw = services.Hosts.RenderRaw(a.hostsFile)
		a.hostsRawEdited = false
	} else if a.hostsRawEdited {
		a.hostsFile = services.Hosts.ParseRaw(a.hostsFile, a.hostsRaw)
		a.rebuildHostsDrafts()
		a.hostsRawEdited = false
	}
	a.hostsViewSeen = a.hostsView
}

// saveHosts writes the document through the platform's elevation. The bytes
// are built here, on the page's own thread, so the write never reads rows
// while an edit changes them.
func (a *App) saveHosts() {
	services := a.services()
	if services == nil || services.Hosts == nil {
		return
	}
	var content []byte
	var problems []hostsfile.Finding
	if a.hostsView == 1 {
		problems, _ = services.Hosts.RawProblems(a.hostsRaw)
		content = []byte(a.hostsRaw)
		if a.hostsFile.BOM {
			content = append([]byte("\ufeff"), content...)
		}
	} else {
		a.syncHostsLines()
		problems, _ = services.Hosts.Validate(a.hostsFile)
		content = hostsfile.Render(a.hostsFile.Lines, a.hostsFile.EOL, a.hostsFile.BOM)
	}
	if len(problems) > 0 {
		a.notifyError(fmt.Sprintf(a.strings.Hosts.Problems, len(problems)))
		return
	}
	a.hostsBusy = true
	expectHash := a.hostsFile.Hash
	window := a.Window
	go func() {
		err := services.Hosts.SaveContent(a.ctx, content, expectHash)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.hostsBusy = false
			if err != nil {
				switch {
				case errors.Is(err, domain.ErrElevationCancelled):
					a.notifyInfo(a.strings.Hosts.ElevationCancelled)
				case errors.Is(err, domain.ErrElevationUnavailable):
					a.notifyError(a.strings.Hosts.ElevationUnavailable)
				case errors.Is(err, hostsfile.ErrChanged):
					a.notifyError(a.strings.Hosts.ChangedOutside)
				default:
					a.notifyError(fmt.Sprintf(a.strings.Hosts.SaveFailed, err))
				}
				return
			}
			a.notifySuccess(a.strings.Hosts.Saved)
			a.hostsView = 0
			a.hostsViewSeen = 0
			a.hostsTouched = false
			a.hostsRawEdited = false
			a.pending = append(a.pending, a.loadHosts)
		}
		if window != nil {
			window.Update(apply)
			return
		}
		apply()
	}()
}

// hostsPage draws the hosts file: a list of mappings, or the raw text, with
// the validation and the one save button they share.
func (a *App) hostsPage(c *ui.Context, p palette) {
	s := a.strings
	services := a.services()
	if services == nil || services.Hosts == nil {
		a.emptyState(c, p, s.Hosts.Unavailable, "")
		return
	}
	if !a.hostsLoaded && !a.hostsTried {
		a.pending = append(a.pending, a.loadHosts)
	}

	card(c, p, func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			caption(c, p, s.Hosts.Path)
			a.copyableText(c, p, a.hostsFile.Path, s.Hosts.Path)
			ui.Spacer(c)
			segmented(c, p, &a.hostsView, s.Pages.Hosts, s.Hosts.List, s.Hosts.Raw)
			// Convert on the click, so the frame that draws the chosen view
			// and its save bar sees the same document the person will edit.
			a.applyHostsViewChange()
			button(c, p, s.Hosts.Reload, func() {
				a.requestHostsReload()
			})
			if a.hostsView == 0 {
				primaryButton(c, p, s.Hosts.Add, func() {
					a.pending = append(a.pending, a.addHostsRow)
				})
			}
		})
	})

	if a.hostsState == desktop.StateFailed && !a.hostsLoaded {
		a.emptyState(c, p, s.Empty.CouldNotAnswer, a.hostsErr)
		return
	}

	if a.hostsView == 0 {
		// The table's cells lose their vertical padding when a row height is
		// set, so the rows are made taller than the fields they hold: the
		// mapping reads as a comfortable line rather than a grid of boxes.
		a.hostsTable.RowHeight = hostsRowHeight
		a.hostsTable.Key = func(i int) any { return a.hostsDrafts[i].id }
		var columns []ui.TableColumn
		var cells []func(row int)
		add := func(column ui.TableColumn, cell func(row int)) {
			columns = append(columns, column)
			cells = append(cells, cell)
		}
		add(ui.TableColumn{Title: s.Hosts.Enabled, ID: "enabled", Width: 64, Align: ui.Center}, func(row int) {
			ui.Checkbox(c, &a.hostsDrafts[row].enabled, "").OnChange(func() {
				a.hostsTouched = true
			})
		})
		edit := func() { a.hostsTouched = true }
		add(ui.TableColumn{Title: s.Hosts.Address, ID: "address", Width: 160}, func(row int) {
			hostsField(c, p, &a.hostsDrafts[row].address, s.Hosts.Address, edit)
		})
		add(ui.TableColumn{Title: s.Hosts.Names, ID: "names"}, func(row int) {
			hostsField(c, p, &a.hostsDrafts[row].names, s.Hosts.Names, edit)
		})
		add(ui.TableColumn{Title: s.Hosts.Comment, ID: "comment", Width: 220}, func(row int) {
			hostsField(c, p, &a.hostsDrafts[row].comment, s.Hosts.Comment, edit)
		})
		add(ui.TableColumn{Title: "", ID: "actions", Width: 84, Fixed: true}, func(row int) {
			if ui.Button(c, s.Hosts.Delete).FontSize(11).Radius(6).Clicked() {
				index := row
				a.pending = append(a.pending, func() { a.deleteHostsRow(index) })
			}
		})
		ui.Table(c, &a.hostsTable, columns, len(a.hostsDrafts), func(row, col int) {
			cells[col](row)
		}).Grow(1)
	} else {
		ui.TextArea(c, &a.hostsRaw).OnChange(func() {
			a.hostsRawEdited = true
			a.hostsTouched = true
		}).Grow(1)
	}

	var problems, warnings []hostsfile.Finding
	if a.hostsLoaded {
		if a.hostsView == 1 {
			problems, warnings = services.Hosts.RawProblems(a.hostsRaw)
		} else {
			a.syncHostsLines()
			problems, warnings = services.Hosts.Validate(a.hostsFile)
		}
	}

	if !a.hostsLoaded {
		return
	}
	// A findings card whose findings are gone closes with its line: left
	// set, it would open by itself the next time figures appear.
	if len(warnings) == 0 && a.openCard == "hosts-warnings" {
		a.openCard = ""
	}
	if len(problems) == 0 && a.openCard == "hosts-problems" {
		a.openCard = ""
	}
	// The findings stay one line: the page keeps its height and the list
	// waits for a click, as the process page's warnings do.
	//
	// The status and the save button are built in every state, and the
	// state shows through their words and whether the save is enabled:
	// assistive technology reads elements by the place they hold, and a
	// line that comes and goes is one a reader may still name after it
	// left. The discard and the findings' lines keep their own slots, so
	// their appearance shifts nothing else.
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
		discard := ui.Button(c, s.Hosts.Discard).FontSize(12).
			Radius(metrics.ControlRadius).Hidden(!a.hostsDirty()).
			Disabled(a.hostsBusy)
		if discard.Clicked() {
			a.requestHostsReload()
		}
		a.hostsSummary(c, p, fmt.Sprintf(s.Hosts.Warnings, len(warnings)),
			"hosts-warnings", a.hostsFindingLines(warnings), p.warning())
		a.hostsSummary(c, p, fmt.Sprintf(s.Hosts.Problems, len(problems)),
			"hosts-problems", a.hostsFindingLines(problems), p.danger())
		ui.Spinner(c).Size(13, 13).Hidden(!a.hostsBusy)
		status := s.Hosts.NoChanges
		switch {
		case len(problems) > 0:
			status = s.Hosts.Blocked
		case a.hostsDirty():
			status = s.Hosts.Unsaved
		}
		caption(c, p, status)
		save := ui.PrimaryButton(c, s.Hosts.Save).FontSize(12).
			Radius(metrics.ControlRadius).Description(s.Hosts.SaveHint).
			Disabled(len(problems) > 0 || !a.hostsDirty() || a.hostsBusy)
		if save.Clicked() {
			a.pending = append(a.pending, a.saveHosts)
		}
	})
}

// hostsSummary is one line that opens its findings in a card, so a warning
// does not take the room of a row on every frame. Its slot stays in the
// bar in every state; without findings, the line is hidden.
func (a *App) hostsSummary(c *ui.Context, p palette, label, key, body string, color ui.Color) {
	meta := ui.ButtonBase(c).Shrink(0).Cursor(ui.CursorPointer).Hidden(body == "")
	meta.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(color)
	})
	hoverLook(meta, p)
	a.detailCard(c, p, meta, key, label, body)
}

// requestHostsReload reads the file again, asking first when edits would be
// thrown away.
func (a *App) requestHostsReload() {
	if a.hostsBusy {
		return
	}
	if a.hostsDirty() {
		a.pendingHostsDiscard = true
		return
	}
	a.pending = append(a.pending, a.loadHosts)
}

// hostsFindingText says one finding in the reader's language. The finding's
// file line is not shown: the page lists mappings, not lines.
func (a *App) hostsFindingText(finding hostsfile.Finding) string {
	s := a.strings
	switch finding.Kind {
	case hostsfile.FindingBadAddress:
		return fmt.Sprintf(s.Hosts.BadAddress, finding.Address)
	case hostsfile.FindingNoNames:
		return s.Hosts.NoNames
	case hostsfile.FindingBadName:
		return fmt.Sprintf(s.Hosts.BadName, finding.Name)
	case hostsfile.FindingNameTooLong:
		return s.Hosts.NameTooLong
	case hostsfile.FindingDuplicate:
		return s.Hosts.Duplicate
	case hostsfile.FindingNameMultipleAddresses:
		return fmt.Sprintf(s.Hosts.NameMultipleAddresses, finding.Name, finding.Address, finding.OtherAddress)
	}
	return ""
}

func (a *App) hostsFindingLines(findings []hostsfile.Finding) string {
	lines := make([]string, 0, len(findings))
	for _, finding := range findings {
		lines = append(lines, a.hostsFindingText(finding))
	}
	return strings.Join(lines, "\n")
}

// hostsDiscardModal asks before a reload throws away the rows being edited.
func (a *App) hostsDiscardModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.pendingHostsDiscard
	ui.Modal(c, &open, func() {
		if !a.pendingHostsDiscard {
			return
		}
		ui.Column(c).Width(460).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, s.Hosts.DiscardTitle).FontSize(16).Bold()
			ui.Text(c, s.Hosts.DiscardMessage).FontSize(13)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pendingHostsDiscard = false
				}
				if ui.PrimaryButton(c, s.Hosts.Discard).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pendingHostsDiscard = false
					a.hostsTouched = false
					a.hostsRawEdited = false
					a.pending = append(a.pending, a.loadHosts)
				}
			})
		})
	})
	if !open {
		a.pendingHostsDiscard = false
	}
}
