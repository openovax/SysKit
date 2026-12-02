package desktopui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
)

// Creating, editing and deleting the Host blocks this tool writes. The
// blocks in the user's own config stay read-only: this tool only adds an
// Include line to that file.

// openSSHHostNew shows the dialog for a new managed block.
func (a *App) openSSHHostNew() {
	a.sshHostEdit = &domain.SSHHost{}
	a.sshHostEditOld = ""
	a.sshHostPattern = ""
	a.sshHostName = ""
	a.sshHostUser = ""
	a.sshHostPort = "22"
	a.sshHostKey = ""
}

// openSSHHostEdit shows the dialog for one managed block.
func (a *App) openSSHHostEdit(host domain.SSHHost) {
	chosen := host
	a.sshHostEdit = &chosen
	a.sshHostEditOld = host.Pattern
	a.sshHostPattern = host.Pattern
	a.sshHostName = host.HostName
	a.sshHostUser = host.User
	a.sshHostPort = host.Port
	a.sshHostKey = ""
	if len(host.IdentityFiles) > 0 {
		a.sshHostKey = host.IdentityFiles[0]
	}
}

// closeSSHHostEdit dismisses the dialog.
func (a *App) closeSSHHostEdit() {
	a.sshHostEdit = nil
}

// sshHostSave stores the dialog's block.
func (a *App) sshHostSave() {
	services := a.services()
	if services == nil || services.SSH == nil || a.sshHostEdit == nil {
		return
	}
	host := domain.SSHHost{
		Pattern:  strings.TrimSpace(a.sshHostPattern),
		HostName: strings.TrimSpace(a.sshHostName),
		User:     strings.TrimSpace(a.sshHostUser),
		Port:     strings.TrimSpace(a.sshHostPort),
	}
	// Renaming the pattern would change what a preset named; the preset has
	// to move first.
	if old := a.sshHostEditOld; old != "" && !strings.EqualFold(host.Pattern, old) && a.tunnels != nil {
		for _, preset := range a.tunnels.Presets() {
			if strings.EqualFold(preset.Host, old) {
				a.notifyError(a.strings.SSH.HostUsedByTunnel)
				return
			}
		}
	}
	if key := strings.TrimSpace(a.sshHostKey); key != "" {
		host.IdentityFiles = []string{key}
	}
	if err := services.SSH.SaveHost(a.ctx, host, a.sshHostEditOld); err != nil {
		switch {
		case errors.Is(err, domain.ErrSSHHostExists):
			a.notifyError(a.strings.SSH.HostExists)
		case errors.Is(err, domain.ErrSSHHostInvalid):
			a.notifyError(a.strings.SSH.HostInvalid)
		default:
			a.notifyError(fmt.Sprintf(a.strings.SSH.EditFailed, err))
		}
		return
	}
	a.closeSSHHostEdit()
	a.notifySuccess(a.strings.SSH.Saved)
	a.pending = append(a.pending, a.loadSSHHosts)
}

// sshHostDeleteNow removes the block the confirmation names.
func (a *App) sshHostDeleteNow() {
	services := a.services()
	host := a.sshHostDelete
	if services == nil || services.SSH == nil || host == nil {
		return
	}
	if a.tunnels != nil {
		for _, preset := range a.tunnels.Presets() {
			if strings.EqualFold(preset.Host, host.Pattern) {
				a.sshHostDelete = nil
				a.notifyError(a.strings.SSH.HostUsedByTunnel)
				return
			}
		}
	}
	if err := services.SSH.DeleteHost(a.ctx, host.Pattern); err != nil {
		a.notifyError(fmt.Sprintf(a.strings.SSH.EditFailed, err))
		a.sshHostDelete = nil
		return
	}
	a.sshHostDelete = nil
	a.notifySuccess(a.strings.SSH.Deleted)
	a.pending = append(a.pending, a.loadSSHHosts)
}

// sshHostModals draws the block dialog and the delete confirmation.
func (a *App) sshHostModals(c *ui.Context, p palette) {
	a.sshHostEditModal(c, p)
	a.sshHostDeleteModal(c, p)
}

func (a *App) sshHostEditModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshHostEdit != nil
	ui.Modal(c, &open, func() {
		if a.sshHostEdit == nil {
			return
		}
		title := s.SSH.NewHost
		if a.sshHostEditOld != "" {
			title = s.SSH.EditHost
		}
		ui.Column(c).Width(520).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(16).Bold()
			field(c, p, s.SSH.HostCol, "", func() {
				sshTextInput(c, p, &a.sshHostPattern, s.SSH.HostCol, "github.com", false)
			})
			field(c, p, s.SSH.HostNameCol, "", func() {
				sshTextInput(c, p, &a.sshHostName, s.SSH.HostNameCol, "10.10.6.3", false)
			})
			field(c, p, s.SSH.UserCol, "", func() {
				sshTextInput(c, p, &a.sshHostUser, s.SSH.UserCol, "root", false)
			})
			field(c, p, s.SSH.PortCol, "", func() {
				sshTextInput(c, p, &a.sshHostPort, s.SSH.PortCol, "22", false)
			})
			field(c, p, s.SSH.IdentityCol, "", func() {
				a.sshHostKeySelect(c)
			})
			caption(c, p, s.SSH.HostsManagedHint)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.closeSSHHostEdit()
				}
				if ui.PrimaryButton(c, s.SSH.Save).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pending = append(a.pending, a.sshHostSave)
				}
			})
		})
	})
	if !open {
		a.closeSSHHostEdit()
	}
}

// sshHostKeySelect draws the block's key choice: the keys the page lists,
// or none.
func (a *App) sshHostKeySelect(c *ui.Context) {
	if path, changed := a.sshKeyChoice(c, a.strings.SSH.IdentityCol, a.sshHostKey); changed {
		a.sshHostKey = path
	}
}

func (a *App) sshHostDeleteModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshHostDelete != nil
	ui.Modal(c, &open, func() {
		if a.sshHostDelete == nil {
			return
		}
		host := *a.sshHostDelete
		ui.Column(c).Width(440).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.DeleteHostTitle, host.Pattern)).FontSize(16).Bold()
			ui.Text(c, s.SSH.DeleteHostConfirm).FontSize(13)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshHostDelete = nil
				}
				if ui.PrimaryButton(c, s.Hosts.Delete).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pending = append(a.pending, a.sshHostDeleteNow)
				}
			})
		})
	})
	if !open {
		a.sshHostDelete = nil
	}
}
