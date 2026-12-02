package desktopui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
)

// Terminating a process, from the window.
//
// The safety rules are the service's, not this file's: only processes the
// current user owns, and a polite request before a forced one. What this
// file adds is the part a person needs before the click: which process it
// is, what it will lose, and a way out.

// openKill asks for confirmation before ending a process.
//
// It is never one click from the table: the details panel's button opens
// this, and the dialog names the process and warns about unsaved work.
func (a *App) openKill(row desktop.ProcessRow) {
	chosen := row
	a.pendingKill = &chosen
	a.killForce = false
}

// openKillGroup asks for confirmation before ending a group's processes:
// every process of an application, or the processes under a parent row. It
// is a separate dialog because it says how many processes it will end, and
// a person cannot tell that from a single PID.
func (a *App) openKillGroup(label string, pids []int32) {
	if len(pids) == 0 {
		return
	}
	a.pendingGroupKill = &groupKill{Label: label, PIDs: pids}
	a.killForce = false
}

// groupKill is a set of processes a confirmation would end.
type groupKill struct {
	Label string
	PIDs  []int32
}

// openKillPID asks for confirmation before ending the process with this
// PID, for a row that knows the PID but not the whole process: a port row,
// whose owner comes from the port rather than from the process list.
//
// The details the dialog shows are read from the model when it has them,
// so the confirmation still names the command line when the process is
// known.
func (a *App) openKillPID(pid int32) {
	row := a.processRowFor(pid)
	a.pendingKill = &row
	a.killForce = false
}

// processRowFor finds a process the model holds, and an empty row with the
// PID when it does not.
func (a *App) processRowFor(pid int32) desktop.ProcessRow {
	for _, row := range a.Model.Processes().Rows {
		if row.PID == pid {
			return desktop.ProcessRow{Identity: processIdentityOf(row), Process: row}
		}
	}
	return desktop.ProcessRow{Identity: "", Process: domain.Process{PID: pid}}
}

// processIdentityOf is the identity a process row is selected by.
func processIdentityOf(process domain.Process) string {
	return strconv.FormatInt(int64(process.PID), 10)
}

// killModal shows the confirmation as MyGo's own modal: above the window,
// over a dimmed page, with the keyboard. An ordinary column would sit at
// the end of the page's flow, below the rows it is asking about.
func (a *App) killModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.pendingKill != nil
	ui.Modal(c, &open, func() {
		if a.pendingKill == nil {
			return
		}
		row := *a.pendingKill
		// The command line tells two processes with one name apart, and the
		// table's periodic list does not carry it: the confirmation names the
		// process from the full read, asking for it when it has none.
		process := a.detailFor(row.Process)

		ui.Column(c).Width(460).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, s.Kill.Title).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(s.Kill.Message, process.Name, process.PID)).
				FontSize(13).SingleLine()

			// What is known about the process, so that a person can tell
			// one "node" from another before ending it.
			if cmdline := process.Cmdline; cmdline != "" {
				// The command line is what tells two "node" processes apart,
				// so it is shown whole, selectable and copyable.
				ui.Column(c).Padding(8, 10).Radius(metrics.ControlRadius).
					Background(p.theme.Surface).Children(func() {
					ui.Text(c, cmdline).FontSize(11).TextColor(p.muted()).Selectable()
				})
			}

			if a.killForce {
				ui.Text(c, s.Kill.ForceDetail).FontSize(12).TextColor(p.danger())
			} else {
				ui.Text(c, s.Kill.Detail).FontSize(12).TextColor(p.muted())
			}

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.cancelKill()
				}
				label := s.Kill.Confirm
				if a.killForce {
					label = s.Kill.Force
				}
				if ui.PrimaryButton(c, label).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.confirmKill(row)
				}
			})
		})
	})
	// Escape and a click outside close the dialog, which MyGo reports by
	// setting the flag false.
	if !open {
		a.cancelKill()
	}
}

// cancelKill closes the confirmation without doing anything.
func (a *App) cancelKill() {
	a.pendingKill = nil
	a.killForce = false
}

// confirmKill runs the termination the person confirmed.
//
// A polite request that fails leaves the notice explaining why; offering
// the forced signal is a separate decision, so the dialog is reopened in
// its forced form rather than escalating on its own.
func (a *App) confirmKill(row desktop.ProcessRow) {
	process := row.Process
	force := a.killForce
	a.pendingKill = nil

	kind := domain.TerminateAsk
	if force {
		kind = domain.TerminateForce
	}
	a.killForce = false

	services := a.services()
	if services == nil || services.Terminator == nil {
		return
	}

	window := a.Window
	go func() {
		// The identity the dialog described goes with the request: a PID
		// the system reused since then names another program.
		result, err := services.Terminator.Terminate(a.ctx, process.PID, process.StartTime, kind)
		if window != nil {
			// Apply on the UI thread: the notice, the dialog and the
			// refresh are all view state, and a worker goroutine writing
			// them races the frame that reads them.
			window.Update(func() {
				a.applyKillResult(process, kind, result, err)
			})
			return
		}
		// Without a window there is no UI thread to marshal to, as in a
		// headless run. The answer is still applied, under a lock the view
		// takes as well, so the two never overlap.
		a.viewMu.Lock()
		defer a.viewMu.Unlock()
		a.applyKillResultLocked(process, kind, result, err)
	}()
}

// applyKillResult reports the outcome on the UI thread.
func (a *App) applyKillResult(process domain.Process, kind domain.TerminationKind, result domain.Termination, err error) {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	a.applyKillResultLocked(process, kind, result, err)
}

// applyKillResultLocked reports the outcome, and reopens the confirmation
// as a forced one when a polite request did not work. The caller holds
// viewMu.
func (a *App) applyKillResultLocked(process domain.Process, kind domain.TerminationKind, result domain.Termination, err error) {
	s := a.strings
	if err == nil {
		a.notifySuccess(fmt.Sprintf(s.Kill.Succeeded, result.Process, result.PID))
		// The list is stale the moment a process ends, so the page
		// collects again rather than showing a row that is gone.
		a.Refresh()
		return
	}
	switch {
	case errors.Is(err, domain.ErrNotOwned):
		a.notifyError(s.Kill.NotOwned)
	case errors.Is(err, domain.ErrProcessNotFound):
		a.notifyError(fmt.Sprintf(s.Kill.NotRunning, process.Name, process.PID))
		a.Refresh()
	case errors.Is(err, domain.ErrUnsupportedTermination) && kind == domain.TerminateAsk:
		// This platform has no polite request: say so and offer the forced
		// one, which is a different decision the person makes knowingly.
		a.notifyInfo(s.Kill.Unsupported)
		row := desktop.ProcessRow{Process: process}
		a.pendingKill = &row
		a.killForce = true
	default:
		if kind == domain.TerminateAsk {
			// The polite request did not take: offer the forced one, with
			// its warning.
			row := desktop.ProcessRow{Process: process}
			a.pendingKill = &row
			a.killForce = true
			return
		}
		a.notifyError(fmt.Sprintf(s.Kill.Failed, err))
	}
}

// services returns the container the controller holds, for the actions the
// view runs itself.
func (a *App) services() *app.Container {
	if a.Controller == nil {
		return nil
	}
	return a.Controller.Services()
}

// groupKillModal asks before ending several processes at once.
//
// It exists because a group is not a process: the dialog says how many will
// exit, which a single-PID confirmation cannot. Each termination still goes
// through the terminator's ownership rule, so a group that includes another
// user's process ends only the ones this user owns and reports the rest.
func (a *App) groupKillModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.pendingGroupKill != nil
	ui.Modal(c, &open, func() {
		if a.pendingGroupKill == nil {
			return
		}
		group := *a.pendingGroupKill
		ui.Column(c).Width(480).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, s.Kill.GroupTitle).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(s.Kill.GroupMessage, group.Label, len(group.PIDs))).
				FontSize(13)
			ui.Text(c, s.Kill.GroupDetail).FontSize(12).TextColor(p.muted())

			ui.Column(c).Padding(8, 10).Radius(metrics.ControlRadius).
				Background(p.theme.Surface).Children(func() {
				ui.Text(c, pidList(group.PIDs)).FontSize(11).TextColor(p.muted()).SingleLine()
			})

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Common.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pendingGroupKill = nil
				}
				if ui.PrimaryButton(c, s.Kill.ConfirmAll).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.confirmGroupKill(group)
				}
			})
		})
	})
	if !open {
		a.pendingGroupKill = nil
	}
}

// pidList renders the PIDs a group would end, cut when there are many.
func pidList(pids []int32) string {
	parts := make([]string, 0, len(pids))
	for i, pid := range pids {
		if i == 12 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, strconv.FormatInt(int64(pid), 10))
	}
	return strings.Join(parts, ", ")
}

// confirmGroupKill ends each process in turn and reports what happened.
func (a *App) confirmGroupKill(group groupKill) {
	a.pendingGroupKill = nil
	services := a.services()
	if services == nil || services.Terminator == nil {
		return
	}

	go func() {
		ended, refused, failed := 0, 0, 0
		for _, pid := range group.PIDs {
			// The group is confirmed by its PIDs, which carry no start
			// time to compare: the ownership rule alone guards each.
			_, err := services.Terminator.Terminate(a.ctx, pid, time.Time{}, domain.TerminateAsk)
			if errors.Is(err, domain.ErrUnsupportedTermination) {
				// A platform with no polite request still ends the process
				// when the person confirmed the group.
				_, err = services.Terminator.Terminate(a.ctx, pid, time.Time{}, domain.TerminateForce)
			}
			switch {
			case err == nil:
				ended++
			case errors.Is(err, domain.ErrNotOwned):
				refused++
			case errors.Is(err, domain.ErrProcessNotFound):
				// Already gone: not a failure to report.
			default:
				failed++
			}
		}
		message := a.groupResult(group.Label, ended, refused, failed)

		window := a.Window
		if window == nil {
			a.viewMu.Lock()
			a.notifyInfo(message)
			a.viewMu.Unlock()
			return
		}
		window.Update(func() {
			a.notifyInfo(message)
			a.Refresh()
		})
	}()
}

// groupResult says what a group termination did, counting the outcomes
// rather than listing them: "3 ended, 1 refused" is what a person needs.
func (a *App) groupResult(label string, ended, refused, failed int) string {
	s := a.strings
	parts := []string{fmt.Sprintf(s.Kill.GroupEnded, label, ended)}
	if refused > 0 {
		parts = append(parts, fmt.Sprintf(s.Kill.GroupRefused, refused))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf(s.Kill.GroupFailed, failed))
	}
	return strings.Join(parts, " · ")
}
