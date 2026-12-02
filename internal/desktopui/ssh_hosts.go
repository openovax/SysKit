package desktopui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
)

// The hosts view: the Host blocks of the ssh config and of the file this
// tool writes, the binding of a key to one of them, and the effective
// configuration ssh itself would use.

// loadSSHHosts reads the config files in the background, as the keys are
// read.
func (a *App) loadSSHHosts() {
	services := a.services()
	if services == nil || services.SSH == nil {
		a.sshHostsErr = a.strings.SSH.Unavailable
		return
	}
	a.sshHostsTried = true
	a.sshHostsErr = ""
	window := a.Window
	go func() {
		hosts, err := services.SSH.Hosts(a.ctx)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			if err != nil {
				a.sshHostsErr = fmt.Sprintf(a.strings.SSH.LoadFailed, err)
				return
			}
			a.sshHosts = hosts
			a.sshHostsLoaded = true
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// hostSummary is what a narrow row says about a block: the account, the
// address and the port the detail columns hold when there is room.
func hostSummary(host domain.SSHHost) string {
	address := host.HostName
	if address == "" {
		address = host.Pattern
	}
	if host.Port != "" {
		address += ":" + host.Port
	}
	if host.User != "" {
		address = host.User + "@" + address
	}
	return address
}

// sshHostsView draws the Host blocks and what can be done with them.
func (a *App) sshHostsView(c *ui.Context, p palette) {
	s := a.strings
	if a.sshHostsErr != "" && !a.sshHostsLoaded {
		a.emptyState(c, p, s.Empty.CouldNotAnswer, a.sshHostsErr)
		return
	}
	if !a.sshHostsLoaded {
		return
	}
	// The table's cells run during layout, after this frame released the
	// lock: they read this snapshot rather than the field a background
	// load may replace.
	hosts := a.sshHosts
	if len(hosts) == 0 {
		a.emptyState(c, p, s.SSH.NoHosts, s.SSH.NoHostsHint)
		return
	}
	a.sshHostsTable.RowHeight = metrics.RowHeight
	a.sshHostsTable.Key = func(i int) any {
		return hosts[i].Source + "|" + hosts[i].Pattern
	}
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.SSH.HostCol, ID: "host"}, func(row int) {
		host := hosts[row]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, host.Pattern).SingleLine()
			if host.Managed {
				ui.Text(c, s.SSH.Managed).FontSize(10).TextColor(p.muted()).SingleLine()
			}
			// In a narrow window the detail columns go; what they said stays
			// here rather than being cut off the window's edge, unless it
			// would only repeat the pattern.
			if a.narrow() {
				if summary := hostSummary(host); summary != host.Pattern {
					ui.Text(c, summary).FontSize(10).TextColor(p.muted()).SingleLine()
				}
			}
		})
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.SSH.HostNameCol, ID: "hostname", Width: 110}, func(row int) {
			ui.Text(c, hosts[row].HostName).SingleLine()
		})
		add(ui.TableColumn{Title: s.SSH.UserCol, ID: "user", Width: 66}, func(row int) {
			ui.Text(c, hosts[row].User).SingleLine()
		})
		add(ui.TableColumn{Title: s.SSH.PortCol, ID: "port", Width: 48}, func(row int) {
			ui.Text(c, hosts[row].Port).SingleLine()
		})
		add(ui.TableColumn{Title: s.SSH.IdentityCol, ID: "identity", Width: 110}, func(row int) {
			ui.Text(c, strings.Join(hosts[row].IdentityFiles, ", ")).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 460, Fixed: true}, func(row int) {
		host := hosts[row]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			// A pattern that matches many hosts cannot carry one binding.
			if !strings.ContainsAny(host.Pattern, "*?!") {
				if ui.Button(c, s.SSH.Bind).FontSize(11).Radius(6).Clicked() {
					chosen := host
					a.pending = append(a.pending, func() { a.openSSHBind(chosen) })
				}
			}
			if host.Managed {
				if ui.Button(c, s.SSH.Unbind).FontSize(11).Radius(6).Clicked() {
					chosen := host
					a.pending = append(a.pending, func() { a.openSSHUnbind(chosen) })
				}
			}
			// Passwordless setup ends by binding the key here, which a
			// wildcard pattern cannot carry.
			if !strings.ContainsAny(host.Pattern, "*?!") {
				if ui.Button(c, s.SSH.Passwordless).FontSize(11).Radius(6).Clicked() {
					chosen := host
					a.pending = append(a.pending, func() { a.openSSHRemote(chosen, sshRemoteInstall) })
				}
			}
			// The diagnosis opens on the block's key with the password
			// empty, so starting it is the key-only check.
			if ui.Button(c, s.SSH.Diagnose).FontSize(11).Radius(6).
				Tooltip(s.SSH.DiagnoseHint).Clicked() {
				chosen := host
				a.pending = append(a.pending, func() { a.openSSHRemote(chosen, sshRemoteDiagnose) })
			}
			if host.Managed {
				if ui.Button(c, s.SSH.Edit).FontSize(11).Radius(6).Clicked() {
					chosen := host
					a.pending = append(a.pending, func() { a.openSSHHostEdit(chosen) })
				}
				if ui.Button(c, s.Hosts.Delete).FontSize(11).Radius(6).Clicked() {
					chosen := host
					a.pending = append(a.pending, func() { a.sshHostDelete = &chosen })
				}
			}
		})
	})
	ui.Table(c, &a.sshHostsTable, columns, len(hosts), func(row, col int) {
		cells[col](row)
	}).Grow(1)
}

// openSSHBind shows the dialog that picks a key for a host. The choice
// starts on the key the host is bound to, else the first the page lists.
func (a *App) openSSHBind(host domain.SSHHost) {
	a.sshBindHost = &host
	a.sshBindShowsInclude = false
	a.sshBindKey = ""
	labels := a.sshKeyLabels()
	if services := a.services(); services != nil && services.SSH != nil {
		if present, err := services.SSH.ConfigHasInclude(); err == nil {
			a.sshBindShowsInclude = !present
		}
		if bound, ok, err := services.SSH.BoundKeyPath(host.Pattern); err == nil && ok {
			a.sshBindKey = labels[bound]
		}
	}
	if a.sshBindKey == "" && len(a.sshKeys) > 0 {
		a.sshBindKey = labels[a.sshKeys[0].PrivatePath]
	}
}

// sshBind writes the chosen key as the host's identity.
func (a *App) sshBind(key domain.SSHKey) {
	services := a.services()
	host := a.sshBindHost
	if services == nil || services.SSH == nil || host == nil {
		return
	}
	if _, err := services.SSH.BindKey(a.ctx, host.Pattern, key); err != nil {
		switch {
		case errors.Is(err, domain.ErrSSHHostInvalid):
			a.notifyError(a.strings.SSH.HostInvalid)
		case errors.Is(err, domain.ErrSSHHostWildcard):
			a.notifyError(a.strings.SSH.BindWildcard)
		default:
			a.notifyError(fmt.Sprintf(a.strings.SSH.BindFailed, err))
		}
		return
	}
	a.sshBindHost = nil
	a.notifySuccess(a.strings.SSH.Bound)
	a.pending = append(a.pending, a.loadSSHHosts)
}

// openSSHUnbind asks before removing the binding this tool wrote.
func (a *App) openSSHUnbind(host domain.SSHHost) {
	a.sshUnbindHost = &host
}

// sshUnbind removes the binding the confirmation names. A refusal stays in
// the dialog, which is the only thing on screen while it is open.
func (a *App) sshUnbind() {
	services := a.services()
	host := a.sshUnbindHost
	if services == nil || services.SSH == nil || host == nil {
		return
	}
	if err := services.SSH.UnbindKey(a.ctx, host.Pattern); err != nil {
		a.notifyError(fmt.Sprintf(a.strings.SSH.BindFailed, err))
		return
	}
	a.sshUnbindHost = nil
	a.notifySuccess(a.strings.SSH.Unbound)
	a.pending = append(a.pending, a.loadSSHHosts)
}

// sshBindModal is the dialog that picks a key for a host. The dialog is
// the confirmation: it names the file that will be written and the Include
// line the first binding adds.
func (a *App) sshBindModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshBindHost != nil
	ui.Modal(c, &open, func() {
		if a.sshBindHost == nil {
			return
		}
		host := *a.sshBindHost
		ui.Column(c).Width(480).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.BindTitle, host.Pattern)).FontSize(16).Bold()
			if configPath, err := a.services().SSH.ManagedConfigPath(); err == nil {
				caption(c, p, configPath)
			}
			if a.sshBindShowsInclude {
				if configPath, err := a.services().SSH.ConfigPath(); err == nil {
					caption(c, p, fmt.Sprintf(s.SSH.BindIncludeNote, configPath))
				}
			}
			caption(c, p, s.SSH.BindRemoteHint)
			if len(a.sshKeys) == 0 {
				caption(c, p, s.SSH.Empty)
			} else {
				field(c, p, s.SSH.RemoteKey, "", func() {
					labels := a.sshKeyLabels()
					if a.sshBindKey == "" && len(a.sshKeys) > 0 {
						a.sshBindKey = labels[a.sshKeys[0].PrivatePath]
					}
					names := make([]string, len(a.sshKeys))
					for i, key := range a.sshKeys {
						names[i] = labels[key.PrivatePath]
					}
					ui.Select(c, &a.sshBindKey, names).Label(s.SSH.RemoteKey).FontSize(13)
				})
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshBindHost = nil
				}
				if ui.PrimaryButton(c, s.SSH.Bind).FontSize(12).
					Radius(metrics.ControlRadius).Disabled(len(a.sshKeys) == 0).Clicked() {
					if chosen, ok := a.sshKeyByLabel(a.sshBindKey); ok {
						a.pending = append(a.pending, func() { a.sshBind(chosen) })
					}
				}
			})
		})
	})
	if !open {
		a.sshBindHost = nil
	}
}

// sshUnbindModal asks before a binding is removed.
func (a *App) sshUnbindModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshUnbindHost != nil
	ui.Modal(c, &open, func() {
		if a.sshUnbindHost == nil {
			return
		}
		host := *a.sshUnbindHost
		ui.Column(c).Width(440).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.UnbindConfirmTitle, host.Pattern)).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(s.SSH.UnbindConfirm, host.Pattern)).FontSize(13)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshUnbindHost = nil
				}
				if ui.PrimaryButton(c, s.SSH.Unbind).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pending = append(a.pending, a.sshUnbind)
				}
			})
		})
	})
	if !open {
		a.sshUnbindHost = nil
	}
}
