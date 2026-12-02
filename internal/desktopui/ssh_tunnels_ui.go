package desktopui

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
	"github.com/openovax/syskit/internal/service"
)

// The tunnels view: presets of ssh -L, -R and -D, and the processes they
// start. A preset that listens beyond loopback asks before it starts, and
// the page shows the process, its uptime and its last line of stderr.

// sshTunnelKinds maps the dialog's switch to the stored kind.
var sshTunnelKinds = []string{
	domain.TunnelKindLocal, domain.TunnelKindRemote, domain.TunnelKindDynamic,
}

// sshTunnelsView draws the presets and their processes.
func (a *App) sshTunnelsView(c *ui.Context, p palette) {
	s := a.strings
	if a.tunnels == nil {
		a.emptyState(c, p, s.SSH.Unavailable, "")
		return
	}
	presets := a.tunnels.Presets()
	if len(presets) == 0 {
		a.emptyState(c, p, s.SSH.NoTunnels, s.SSH.NoTunnelsHint)
		return
	}
	statuses := map[string]domain.SSHTunnelStatus{}
	for _, status := range a.tunnels.Statuses() {
		statuses[status.ID] = status
	}
	a.sshTunnelTable.RowHeight = metrics.RowHeight
	a.sshTunnelTable.Key = func(i int) any { return presets[i].ID }
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	nameWidth, kindWidth, hostWidth, statusWidth := float32(120), float32(90), float32(120), float32(110)
	if a.narrow() {
		// The wide form's host and last-line columns fold away; the log
		// dialog still holds both.
		nameWidth, kindWidth, statusWidth = 110, 80, 100
	}
	add(ui.TableColumn{Title: s.SSH.Name, ID: "name", Width: nameWidth}, func(row int) {
		ui.Text(c, presets[row].Name).SingleLine()
	})
	add(ui.TableColumn{Title: s.SSH.Kind, ID: "kind", Width: kindWidth}, func(row int) {
		ui.Text(c, tunnelKindName(s, presets[row].Kind)).SingleLine()
	})
	add(ui.TableColumn{Title: s.SSH.Target, ID: "forward"}, func(row int) {
		ui.Text(c, presetForward(presets[row])).SingleLine()
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.SSH.TunnelHost, ID: "host", Width: hostWidth}, func(row int) {
			ui.Text(c, presets[row].Host).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.Status, ID: "status", Width: statusWidth}, func(row int) {
		status, ok := statuses[presets[row].ID]
		if !ok || !status.Running {
			if status.HostKeyFailed {
				ui.Text(c, s.SSH.TunnelHostKeyFailed).FontSize(11).TextColor(p.warning()).SingleLine()
				return
			}
			if status.AuthFailed {
				ui.Text(c, s.SSH.TunnelAuthFailed).FontSize(11).TextColor(p.warning()).SingleLine()
				return
			}
			ui.Text(c, s.SSH.Stopped).FontSize(11).TextColor(p.muted()).SingleLine()
			return
		}
		ui.Text(c, s.SSH.Running+" · "+tunnelUptime(time.Since(status.StartedAt))).
			FontSize(11).TextColor(p.accent()).SingleLine()
	})
	if !a.narrow() {
		add(ui.TableColumn{Title: s.SSH.LastLine, ID: "log"}, func(row int) {
			status := statuses[presets[row].ID]
			line := status.Error
			if len(status.Log) > 0 {
				line = status.Log[len(status.Log)-1]
			}
			color := p.muted()
			if status.Error != "" && !status.Running {
				color = p.warning()
			}
			ui.Text(c, line).FontSize(11).TextColor(color).SingleLine()
		})
	}
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 340, Fixed: true}, func(row int) {
		preset := presets[row]
		status := statuses[preset.ID]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if status.Running {
				if ui.Button(c, s.SSH.Stop).FontSize(11).Radius(6).Clicked() {
					id := preset.ID
					a.pending = append(a.pending, func() { a.stopSSHTunnel(id) })
				}
			} else {
				if ui.Button(c, s.SSH.Start).FontSize(11).Radius(6).Clicked() {
					chosen := preset
					a.pending = append(a.pending, func() { a.askStartSSHTunnel(chosen) })
				}
			}
			if ui.Button(c, s.SSH.Edit).FontSize(11).Radius(6).Clicked() {
				chosen := preset
				a.pending = append(a.pending, func() { a.openSSHTunnelEdit(chosen) })
			}
			if ui.Button(c, s.Hosts.Delete).FontSize(11).Radius(6).
				Disabled(status.Running).Clicked() {
				chosen := preset
				a.pending = append(a.pending, func() { a.sshTunnelDelete = &chosen })
			}
			if ui.Button(c, s.SSH.TunnelLog).FontSize(11).Radius(6).Clicked() {
				id := preset.ID
				a.pending = append(a.pending, func() { a.openSSHTunnelLog(id) })
			}
			// Clickable whatever the state: a stopped tunnel says to start
			// it first, rather than a grey box with nothing to press.
			if ui.Button(c, s.SSH.TunnelTest).FontSize(11).Radius(6).
				Disabled(a.sshTunnelTestBusy).Clicked() {
				chosen := preset
				running := status.Running
				a.pending = append(a.pending, func() {
					if !running {
						a.notifyInfo(a.strings.SSH.TunnelTestNotRunning)
						return
					}
					a.testSSHTunnel(chosen)
				})
			}
		})
	})
	ui.Table(c, &a.sshTunnelTable, columns, len(presets), func(row, col int) {
		cells[col](row)
	}).Grow(1)
}

// presetBind is a preset's listening address.
func presetBind(preset domain.SSHTunnel) string {
	host := preset.BindHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, preset.BindPort)
}

// presetForward says what the preset does in one phrase: the listening
// address and what it reaches. The kind column carries the flag.
func presetForward(preset domain.SSHTunnel) string {
	if preset.Kind == domain.TunnelKindDynamic {
		return presetBind(preset)
	}
	return presetBind(preset) + " → " + preset.TargetHost + ":" + preset.TargetPort
}

// tunnelKindName is a stored kind as the page names it.
func tunnelKindName(s *i18n.Strings, kind string) string {
	switch kind {
	case domain.TunnelKindLocal:
		return s.SSH.TunnelLocal
	case domain.TunnelKindRemote:
		return s.SSH.TunnelRemote
	case domain.TunnelKindDynamic:
		return s.SSH.TunnelDynamic
	default:
		return kind
	}
}

// tunnelUptime says how long a process has run.
func tunnelUptime(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}

// openSSHTunnelNew shows the dialog for a new preset.
func (a *App) openSSHTunnelNew() {
	a.sshTunnelEdit = &domain.SSHTunnel{Kind: domain.TunnelKindLocal}
	a.sshTunnelName = ""
	a.sshTunnelKind = 0
	a.sshTunnelBindHost = "127.0.0.1"
	a.sshTunnelBindPort = "8080"
	a.sshTunnelTargetHost = "localhost"
	a.sshTunnelTargetPort = "80"
	a.sshTunnelHost = ""
	a.sshTunnelUser = ""
	a.sshTunnelPort = "22"
	a.sshTunnelKey = ""
}

// openSSHTunnelEdit shows the dialog for one preset.
func (a *App) openSSHTunnelEdit(preset domain.SSHTunnel) {
	chosen := preset
	a.sshTunnelEdit = &chosen
	a.sshTunnelName = preset.Name
	a.sshTunnelKind = 0
	for i, kind := range sshTunnelKinds {
		if kind == preset.Kind {
			a.sshTunnelKind = i
		}
	}
	a.sshTunnelBindHost = preset.BindHost
	if a.sshTunnelBindHost == "" {
		a.sshTunnelBindHost = "127.0.0.1"
	}
	a.sshTunnelBindPort = preset.BindPort
	a.sshTunnelTargetHost = preset.TargetHost
	a.sshTunnelTargetPort = preset.TargetPort
	a.sshTunnelHost = preset.Host
	a.sshTunnelUser = preset.User
	a.sshTunnelPort = preset.Port
	a.sshTunnelKey = preset.KeyPath
}

// closeSSHTunnelEdit dismisses the edit dialog.
func (a *App) closeSSHTunnelEdit() {
	a.sshTunnelEdit = nil
}

// sshTunnelKeySelect draws the dialog's key choice as a drop-down of the
// keys the page lists, with an option that names none.
func (a *App) sshTunnelKeySelect(c *ui.Context) {
	if path, changed := a.sshKeyChoice(c, a.strings.SSH.RemoteKey, a.sshTunnelKey); changed {
		a.sshTunnelKey = path
	}
}

// sshTunnelSave stores the dialog's preset.
func (a *App) sshTunnelSave() {
	if a.tunnels == nil || a.sshTunnelEdit == nil {
		return
	}
	preset := *a.sshTunnelEdit
	preset.Name = strings.TrimSpace(a.sshTunnelName)
	preset.Kind = sshTunnelKinds[a.sshTunnelKind]
	preset.BindHost = strings.TrimSpace(a.sshTunnelBindHost)
	preset.BindPort = strings.TrimSpace(a.sshTunnelBindPort)
	preset.TargetHost = strings.TrimSpace(a.sshTunnelTargetHost)
	preset.TargetPort = strings.TrimSpace(a.sshTunnelTargetPort)
	preset.Host = strings.TrimSpace(a.sshTunnelHost)
	preset.User = strings.TrimSpace(a.sshTunnelUser)
	preset.Port = strings.TrimSpace(a.sshTunnelPort)
	preset.KeyPath = strings.TrimSpace(a.sshTunnelKey)
	if _, err := a.tunnels.Save(preset); err != nil {
		a.notifyError(sshTunnelError(a.strings, err))
		return
	}
	a.closeSSHTunnelEdit()
	a.notifySuccess(a.strings.SSH.Saved)
}

// askStartSSHTunnel starts a loopback tunnel at once, and asks first for
// one that listens beyond it.
func (a *App) askStartSSHTunnel(preset domain.SSHTunnel) {
	if service.LoopbackTunnelBind(preset.BindHost) {
		a.startSSHTunnel(preset)
		return
	}
	chosen := preset
	a.sshTunnelConfirm = &chosen
}

// startSSHTunnel starts one preset's process.
func (a *App) startSSHTunnel(preset domain.SSHTunnel) {
	if a.tunnels == nil {
		return
	}
	if err := a.tunnels.Start(preset); err != nil {
		a.notifyError(sshTunnelError(a.strings, err))
		return
	}
	// It counts as running from here, so a process that dies before the
	// next look is still reported as an unexpected stop.
	if a.sshTunnelRunning == nil {
		a.sshTunnelRunning = map[string]bool{}
	}
	a.sshTunnelRunning[preset.ID] = true
	a.notifySuccess(a.strings.SSH.TunnelStarted)
}

// trackTunnelExitNotices reads the manager and reports what stopped on its
// own. It runs every frame, so a tunnel that dies while another page shows
// is still named.
func (a *App) trackTunnelExitNotices() {
	presets := a.tunnels.Presets()
	statuses := map[string]domain.SSHTunnelStatus{}
	for _, status := range a.tunnels.Statuses() {
		statuses[status.ID] = status
	}
	a.trackTunnelExits(presets, statuses)
}

// trackTunnelExits reports a preset that ran at the last look and does not
// now, unless the stop was asked for here.
func (a *App) trackTunnelExits(presets []domain.SSHTunnel, statuses map[string]domain.SSHTunnelStatus) {
	if a.sshTunnelRunning == nil {
		a.sshTunnelRunning = map[string]bool{}
	}
	if a.sshTunnelStopping == nil {
		a.sshTunnelStopping = map[string]bool{}
	}
	present := make(map[string]bool, len(presets))
	for _, preset := range presets {
		present[preset.ID] = true
		status := statuses[preset.ID]
		if a.sshTunnelRunning[preset.ID] && !status.Running {
			if a.sshTunnelStopping[preset.ID] {
				delete(a.sshTunnelStopping, preset.ID)
			} else {
				a.notifyError(a.tunnelExitMessage(preset, status))
			}
		}
		a.sshTunnelRunning[preset.ID] = status.Running
	}
	for id := range a.sshTunnelRunning {
		if !present[id] {
			delete(a.sshTunnelRunning, id)
		}
	}
	for id := range a.sshTunnelStopping {
		if !present[id] {
			delete(a.sshTunnelStopping, id)
		}
	}
}

// tunnelExitMessage says why a tunnel stopped on its own.
func (a *App) tunnelExitMessage(preset domain.SSHTunnel, status domain.SSHTunnelStatus) string {
	s := a.strings
	switch {
	case status.HostKeyFailed:
		return s.SSH.TunnelHostKeyFailed + ": " + s.SSH.TunnelAuthHint
	case status.AuthFailed:
		return s.SSH.TunnelAuthFailed + ": " + s.SSH.TunnelAuthHint
	}
	detail := status.Error
	if len(status.Log) > 0 {
		detail = status.Log[len(status.Log)-1]
	}
	message := fmt.Sprintf(s.SSH.TunnelExited, preset.Name)
	if detail != "" {
		message += ": " + detail
	}
	return message
}

// stopSSHTunnel ends one preset's process.
func (a *App) stopSSHTunnel(id string) {
	if a.tunnels == nil {
		return
	}
	if a.sshTunnelStopping == nil {
		a.sshTunnelStopping = map[string]bool{}
	}
	a.sshTunnelStopping[id] = true
	if err := a.tunnels.Stop(id); err != nil {
		delete(a.sshTunnelStopping, id)
		a.notifyError(sshTunnelError(a.strings, err))
		return
	}
	a.notifySuccess(a.strings.SSH.TunnelStopped)
}

// sshTunnelDeleteNow removes the preset the confirmation names.
func (a *App) sshTunnelDeleteNow() {
	preset := a.sshTunnelDelete
	if a.tunnels == nil || preset == nil {
		return
	}
	if err := a.tunnels.Delete(preset.ID); err != nil {
		a.notifyError(sshTunnelError(a.strings, err))
		a.sshTunnelDelete = nil
		return
	}
	a.sshTunnelDelete = nil
	a.notifySuccess(a.strings.SSH.Deleted)
}

// sshTunnelError says a refusal in the reader's language.
func sshTunnelError(s *i18n.Strings, err error) string {
	switch {
	case errors.Is(err, domain.ErrTunnelNameTaken):
		return s.SSH.TunnelNameTaken
	case errors.Is(err, domain.ErrTunnelRunning):
		return s.SSH.TunnelRunning
	case errors.Is(err, domain.ErrTunnelPortInUse):
		return s.SSH.TunnelPortInUse
	default:
		return fmt.Sprintf(s.SSH.TunnelFailed, err)
	}
}

// sshTunnelModals draws the edit dialog, the expose and delete
// confirmations, and the log of one tunnel.
func (a *App) sshTunnelModals(c *ui.Context, p palette) {
	a.sshTunnelEditModal(c, p)
	a.sshTunnelConfirmModal(c, p)
	a.sshTunnelDeleteModal(c, p)
	a.sshTunnelLogModal(c, p)
}

// openSSHTunnelLog shows one preset's log. The test-in-flight flag stays:
// clearing it here would let a second test start beside the running one.
func (a *App) openSSHTunnelLog(id string) {
	a.sshTunnelLogID = id
}

// testSSHTunnel dials the tunnel's listening port, when it listens here.
// A remote tunnel listens on the server, where this machine cannot dial it.
func (a *App) testSSHTunnel(preset domain.SSHTunnel) {
	if preset.Kind == domain.TunnelKindRemote {
		a.notifyInfo(a.strings.SSH.TunnelTestRemoteHint)
		return
	}
	a.sshTunnelTestBusy = true
	address := tunnelTestAddress(preset)
	window := a.Window
	go func() {
		// The listener appears a moment after Start; retry briefly so a
		// quick test after starting is not read as a failure.
		var err error
		deadline := time.Now().Add(2 * time.Second)
		for {
			var conn net.Conn
			conn, err = net.DialTimeout("tcp", address, time.Second)
			if err == nil {
				conn.Close()
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshTunnelTestBusy = false
			if err != nil {
				a.notifyError(fmt.Sprintf(a.strings.SSH.TunnelTestFailed, err))
				return
			}
			a.notifySuccess(a.strings.SSH.TunnelTestOK)
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// tunnelTestAddress is where a local test dials: the listening address,
// with a wildcard bind read as its loopback, which it covers.
func tunnelTestAddress(preset domain.SSHTunnel) string {
	host := strings.TrimSpace(strings.Trim(preset.BindHost, "[]"))
	switch host {
	case "", "0.0.0.0", "*":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	return net.JoinHostPort(host, preset.BindPort)
}

// sshTunnelLogTarget finds the preset and status the log dialog shows.
func (a *App) sshTunnelLogTarget() (domain.SSHTunnel, domain.SSHTunnelStatus, bool) {
	if a.tunnels == nil || a.sshTunnelLogID == "" {
		return domain.SSHTunnel{}, domain.SSHTunnelStatus{}, false
	}
	var preset domain.SSHTunnel
	found := false
	for _, candidate := range a.tunnels.Presets() {
		if candidate.ID == a.sshTunnelLogID {
			preset, found = candidate, true
		}
	}
	if !found {
		return domain.SSHTunnel{}, domain.SSHTunnelStatus{}, false
	}
	var status domain.SSHTunnelStatus
	for _, candidate := range a.tunnels.Statuses() {
		if candidate.ID == a.sshTunnelLogID {
			status = candidate
		}
	}
	return preset, status, true
}

// sshTunnelLogText is what the dialog copies: the command, the error, and
// every stderr line the process wrote.
func sshTunnelLogText(preset domain.SSHTunnel, status domain.SSHTunnelStatus, noLog string) string {
	var b strings.Builder
	if command, err := service.CommandLine(preset); err == nil {
		b.WriteString(command + "\n\n")
	}
	if status.Error != "" {
		b.WriteString(status.Error + "\n")
	}
	if len(status.Log) > 0 {
		b.WriteString(strings.Join(status.Log, "\n"))
	} else if status.Error == "" {
		b.WriteString(noLog)
	}
	return strings.TrimSpace(b.String())
}

// sshTunnelLogModal shows one tunnel's command and complete output, so a
// failure can be read in full rather than cut by a column.
func (a *App) sshTunnelLogModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshTunnelLogID != ""
	ui.Modal(c, &open, func() {
		preset, status, ok := a.sshTunnelLogTarget()
		if !ok {
			return
		}
		ui.Column(c).Width(640).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.TunnelLogTitle, preset.Name)).FontSize(16).Bold()
			if command, err := service.CommandLine(preset); err == nil {
				caption(c, p, s.SSH.CommandTitle)
				ui.Text(c, command).FontSize(11).Selectable()
			}
			stateText := s.SSH.Stopped
			if status.Running {
				stateText = s.SSH.Running + " · " + tunnelUptime(time.Since(status.StartedAt))
			}
			if status.HostKeyFailed && !status.Running {
				stateText = s.SSH.TunnelHostKeyFailed
			} else if status.AuthFailed && !status.Running {
				stateText = s.SSH.TunnelAuthFailed
			}
			caption(c, p, stateText)
			if !status.Running && (status.AuthFailed || status.HostKeyFailed) {
				caption(c, p, s.SSH.TunnelAuthHint)
			}
			// What a "does it work" check can and cannot say from here.
			if preset.Kind == domain.TunnelKindRemote {
				if status.Running {
					caption(c, p, s.SSH.TunnelTestRemoteHint)
				} else {
					caption(c, p, s.SSH.TunnelTestNotRunning)
				}
			} else if !status.Running {
				caption(c, p, s.SSH.TunnelTestNotRunning)
			}
			ui.Scroll(c).Height(300).Children(func() {
				ui.Text(c, sshTunnelLogText(preset, status, s.SSH.NoLog)).FontSize(11).Selectable()
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if preset.Kind != domain.TunnelKindRemote {
					if a.sshTunnelTestBusy {
						ui.Spinner(c).Size(13, 13)
					}
					if ui.Button(c, s.SSH.TunnelTest).FontSize(12).
						Radius(metrics.ControlRadius).
						Disabled(!status.Running || a.sshTunnelTestBusy).Clicked() {
						chosen := preset
						a.pending = append(a.pending, func() { a.testSSHTunnel(chosen) })
					}
				}
				a.copyButton(c, p, sshTunnelLogText(preset, status, s.SSH.NoLog), s.SSH.TunnelLog)
				if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshTunnelLogID = ""
				}
			})
		})
	})
	if !open {
		a.sshTunnelLogID = ""
	}
}

func (a *App) sshTunnelEditModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshTunnelEdit != nil
	ui.Modal(c, &open, func() {
		if a.sshTunnelEdit == nil {
			return
		}
		ui.Column(c).Width(520).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			title := s.SSH.NewTunnel
			if a.sshTunnelEdit.ID != "" {
				title = s.SSH.EditTunnel
			}
			ui.Text(c, title).FontSize(16).Bold()
			field(c, p, s.SSH.Name, "", func() {
				sshTextInput(c, p, &a.sshTunnelName, s.SSH.Name, "web", false)
			})
			field(c, p, s.SSH.Kind, "", func() {
				segmented(c, p, &a.sshTunnelKind, s.SSH.Kind,
					s.SSH.TunnelLocal, s.SSH.TunnelRemote, s.SSH.TunnelDynamic)
			})
			field(c, p, s.SSH.BindAddress, "", func() {
				ui.Row(c).Gap(6).Children(func() {
					sshTextInput(c, p, &a.sshTunnelBindHost, s.SSH.BindAddress, "127.0.0.1", false).Width(220)
					sshTextInput(c, p, &a.sshTunnelBindPort, s.SSH.PortCol, "8080", false).Width(100)
				})
			})
			if sshTunnelKinds[a.sshTunnelKind] != domain.TunnelKindDynamic {
				field(c, p, s.SSH.Target, "", func() {
					ui.Row(c).Gap(6).Children(func() {
						sshTextInput(c, p, &a.sshTunnelTargetHost, s.SSH.Target, "localhost", false).Width(220)
						sshTextInput(c, p, &a.sshTunnelTargetPort, s.SSH.PortCol, "80", false).Width(100)
					})
				})
			}
			field(c, p, s.SSH.TunnelHost, "", func() {
				ui.Row(c).Gap(6).Children(func() {
					sshTextInput(c, p, &a.sshTunnelHost, s.SSH.TunnelHost, "example.com", false).Grow(1)
					sshTextInput(c, p, &a.sshTunnelUser, s.SSH.RemoteUser, "root", false).Width(140)
					sshTextInput(c, p, &a.sshTunnelPort, s.SSH.PortCol, "22", false).Width(80)
				})
			})
			field(c, p, s.SSH.RemoteKey, "", func() {
				a.sshTunnelKeySelect(c)
			})
			caption(c, p, s.SSH.TunnelAuthHint)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.closeSSHTunnelEdit()
				}
				if ui.PrimaryButton(c, s.SSH.Save).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pending = append(a.pending, a.sshTunnelSave)
				}
			})
		})
	})
	if !open {
		a.closeSSHTunnelEdit()
	}
}

func (a *App) sshTunnelConfirmModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshTunnelConfirm != nil
	ui.Modal(c, &open, func() {
		if a.sshTunnelConfirm == nil {
			return
		}
		preset := *a.sshTunnelConfirm
		ui.Column(c).Width(460).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.ExposeTitle, preset.Name)).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(s.SSH.ExposeBody, presetBind(preset))).FontSize(13)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshTunnelConfirm = nil
				}
				if ui.PrimaryButton(c, s.SSH.ExposeAccept).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					chosen := preset
					a.sshTunnelConfirm = nil
					a.pending = append(a.pending, func() { a.startSSHTunnel(chosen) })
				}
			})
		})
	})
	if !open {
		a.sshTunnelConfirm = nil
	}
}

func (a *App) sshTunnelDeleteModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshTunnelDelete != nil
	ui.Modal(c, &open, func() {
		if a.sshTunnelDelete == nil {
			return
		}
		preset := *a.sshTunnelDelete
		ui.Column(c).Width(440).MaxWidthPercent(modalWidthPercent).Gap(14).Children(func() {
			ui.Text(c, fmt.Sprintf(s.SSH.DeleteTunnelTitle, preset.Name)).FontSize(16).Bold()
			ui.Text(c, s.SSH.DeleteTunnelConfirm).FontSize(13)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshTunnelDelete = nil
				}
				if ui.PrimaryButton(c, s.Hosts.Delete).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.pending = append(a.pending, a.sshTunnelDeleteNow)
				}
			})
		})
	})
	if !open {
		a.sshTunnelDelete = nil
	}
}
