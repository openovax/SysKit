package desktopui

import (
	"errors"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// Releasing a file: closing the handle one process holds on it, without
// ending that process.
//
// Whether a platform can do this is the container's answer, and the page
// offers the action only then. The danger is the program's, not the file's:
// a program that keeps using the closed handle can fail, so the confirmation
// says what will be closed and what may happen.

// canReleaseHandles reports whether this platform closes another process's
// file handle.
func (a *App) canReleaseHandles() bool {
	services := a.services()
	return services != nil && services.CanReleaseFileHandles
}

// releaseModal shows the confirmation for closing one file handle.
func (a *App) releaseModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.pendingRelease != nil
	ui.Modal(c, &open, func() {
		if a.pendingRelease == nil {
			return
		}
		owner := *a.pendingRelease
		ui.Column(c).Width(480).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, s.Release.Title).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(s.Release.Message, owner.Process, owner.Path, owner.PID)).
				FontSize(13).SingleLine()
			ui.Column(c).Padding(8, 10).Radius(metrics.ControlRadius).
				Background(p.theme.Surface).Children(func() {
				ui.Text(c, owner.Path).FontSize(11).TextColor(p.muted()).Selectable()
			})
			ui.Text(c, s.Release.Detail).FontSize(12).TextColor(p.warning())
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pendingRelease = nil
				}
				if ui.PrimaryButton(c, s.Release.Confirm).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.confirmRelease(owner)
				}
			})
		})
	})
	// Escape and a click outside close the dialog, which MyGo reports by
	// setting the flag false.
	if !open {
		a.pendingRelease = nil
	}
}

// confirmRelease runs the release the person confirmed.
func (a *App) confirmRelease(owner domain.FileOwner) {
	a.pendingRelease = nil
	services := a.services()
	if services == nil || services.Files == nil {
		return
	}
	window := a.Window
	pid, handle, path := owner.PID, owner.FD, owner.Path
	go func() {
		err := services.Files.ReleaseHandle(a.ctx, pid, handle, path)
		if window != nil {
			window.Update(func() { a.applyReleaseResult(owner, err) })
			return
		}
		a.viewMu.Lock()
		defer a.viewMu.Unlock()
		a.applyReleaseResultLocked(owner, err)
	}()
}

func (a *App) applyReleaseResult(owner domain.FileOwner, err error) {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()
	a.applyReleaseResultLocked(owner, err)
}

// applyReleaseResultLocked reports the outcome. The caller holds viewMu.
func (a *App) applyReleaseResultLocked(owner domain.FileOwner, err error) {
	s := a.strings
	if err == nil {
		a.notifySuccess(fmt.Sprintf(s.Release.Succeeded, owner.Process, owner.Path, owner.PID))
		// The handle is gone, so the row is stale: collect again rather than
		// show an owner that no longer holds the file.
		a.Refresh()
		return
	}
	// The expected refusals read in the reader's language; anything else keeps
	// its own words, as the kill dialog does.
	switch {
	case errors.Is(err, service.ErrReleasingSelf):
		a.notifyError(s.Release.Self)
	case errors.Is(err, domain.ErrNotOwned):
		a.notifyError(s.Release.NotOwned)
	case errors.Is(err, domain.ErrUnsupported):
		a.notifyError(s.Release.Unsupported)
	case errors.Is(err, domain.ErrStaleFileHandle):
		a.notifyError(s.Release.Stale)
	default:
		a.notifyError(fmt.Sprintf(s.Release.Failed, err))
	}
}
