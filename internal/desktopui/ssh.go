package desktopui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
	"github.com/openovax/syskit/internal/service"
)

// The SSH page: the keys this machine holds, read-only unless this tool
// generated them, and a dialog that writes a new isolated one per purpose.
// Every action carries the command it stands for, which is what a person
// pastes into a terminal when they want the same thing by hand.

// loadSSHKeys reads the key directory in the background, as the hosts page
// reads its file: the scan touches disk, and a page must not wait on it.
func (a *App) loadSSHKeys() {
	services := a.services()
	if services == nil || services.SSH == nil {
		a.sshState = desktop.StateFailed
		a.sshErr = a.strings.SSH.Unavailable
		return
	}
	a.sshState = desktop.StateLoading
	a.sshErr = ""
	a.sshTried = true
	window := a.Window
	go func() {
		keys, err := services.SSH.Keys(a.ctx)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshState = desktop.StateReady
			a.sshAt = time.Now()
			if err != nil {
				a.sshState = desktop.StateFailed
				a.sshErr = fmt.Sprintf(a.strings.SSH.LoadFailed, err)
				return
			}
			a.sshKeys = keys
			a.sshLoaded = true
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// generateSSHKey writes the key the dialog describes. RSA generation takes
// a moment, so it runs beside the frames like the loads do.
func (a *App) generateSSHKey() {
	services := a.services()
	if services == nil || services.SSH == nil || a.sshGenBusy {
		return
	}
	spec := domain.SSHKeySpec{
		Name:       strings.TrimSpace(a.sshGenName),
		Algorithm:  "ed25519",
		Comment:    strings.TrimSpace(a.sshGenComment),
		Passphrase: a.sshGenPass,
	}
	if a.sshGenType == 1 {
		spec.Algorithm = "rsa"
	}
	a.sshGenBusy = true
	window := a.Window
	go func() {
		key, err := services.SSH.Generate(a.ctx, spec)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshGenBusy = false
			if err != nil {
				a.notifyError(sshGenerationError(a.strings, err))
				return
			}
			a.sshGenOpen = false
			a.sshGenName = ""
			a.sshGenComment = ""
			a.sshGenPass = ""
			a.sshGenerated = &key
			if pub, pubErr := services.SSH.PublicKey(key); pubErr == nil {
				a.sshGeneratedPub = pub
			}
			a.pending = append(a.pending, a.loadSSHKeys)
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// sshGenerationError says a refusal in the reader's language.
func sshGenerationError(s *i18n.Strings, err error) string {
	switch {
	case errors.Is(err, domain.ErrSSHNameInvalid):
		return s.SSH.NameInvalid
	case errors.Is(err, domain.ErrSSHKeyExists):
		return s.SSH.NameExists
	case errors.Is(err, domain.ErrSSHAlgorithm):
		return s.SSH.AlgorithmRefused
	default:
		return fmt.Sprintf(s.SSH.GenerateFailed, err)
	}
}

// sshPage draws the keys and the one thing the page does: generate another.
func (a *App) sshPage(c *ui.Context, p palette) {
	s := a.strings
	services := a.services()
	if services == nil || services.SSH == nil {
		a.emptyState(c, p, s.SSH.Unavailable, "")
		return
	}
	if !a.sshLoaded && !a.sshTried {
		a.pending = append(a.pending, a.loadSSHKeys)
	}
	if a.sshView == 1 && !a.sshHostsLoaded && !a.sshHostsTried {
		a.pending = append(a.pending, a.loadSSHHosts)
	}
	dir, dirErr := services.SSH.Dir()
	configPath, _ := services.SSH.ConfigPath()

	card(c, p, func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			segmented(c, p, &a.sshView, "SSH", s.SSH.Keys, s.SSH.Hosts, s.SSH.Tunnels)
			switch a.sshView {
			case 0:
				caption(c, p, s.SSH.Path)
				if dirErr == nil {
					a.copyableText(c, p, dir, s.SSH.Path)
				}
			case 1:
				caption(c, p, s.SSH.ConfigPath)
				if configPath != "" {
					a.copyableText(c, p, configPath, s.SSH.ConfigPath)
				}
			}
			ui.Spacer(c)
			button(c, p, s.SSH.CommonCommands, func() {
				a.openSSHCommands()
			})
			if a.sshView != 2 {
				button(c, p, s.SSH.Reload, func() {
					if a.sshView == 0 {
						a.pending = append(a.pending, a.loadSSHKeys)
					} else {
						a.pending = append(a.pending, a.loadSSHHosts)
					}
				})
			}
			switch a.sshView {
			case 0:
				primaryButton(c, p, s.SSH.Generate, func() {
					a.openSSHGenerate()
				})
			case 1:
				primaryButton(c, p, s.SSH.NewHost, func() {
					a.openSSHHostNew()
				})
			case 2:
				primaryButton(c, p, s.SSH.NewTunnel, func() {
					a.openSSHTunnelNew()
				})
			}
		})
	})

	if a.sshView == 1 {
		a.sshHostsView(c, p)
		return
	}
	if a.sshView == 2 {
		a.sshTunnelsView(c, p)
		return
	}

	if a.sshState == desktop.StateFailed && !a.sshLoaded {
		a.emptyState(c, p, s.Empty.CouldNotAnswer, a.sshErr)
		return
	}
	// The table's cells run during layout, after this frame released the
	// lock: they read this snapshot rather than the field a background
	// load may replace.
	keys := a.sshKeys
	if len(keys) == 0 {
		if a.sshLoaded {
			a.emptyState(c, p, s.SSH.Empty, s.SSH.EmptyHint)
		}
		return
	}

	a.sshTable.RowHeight = metrics.RowHeight
	a.sshTable.Key = func(i int) any { return keys[i].PrivatePath }
	var columns []ui.TableColumn
	var cells []func(row int)
	add := func(column ui.TableColumn, cell func(row int)) {
		columns = append(columns, column)
		cells = append(cells, cell)
	}
	add(ui.TableColumn{Title: s.SSH.Name, ID: "name"}, func(row int) {
		key := keys[row]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, key.Name).SingleLine()
			if key.Managed {
				ui.Text(c, s.SSH.Managed).FontSize(10).TextColor(p.muted()).SingleLine()
			}
		})
	})
	add(ui.TableColumn{Title: s.SSH.Type, ID: "type", Width: 120}, func(row int) {
		key := keys[row]
		text := key.Type
		if key.Bits > 0 {
			text = fmt.Sprintf("%s · %d", key.Type, key.Bits)
		}
		if text == "" && key.Encrypted {
			text = s.SSH.Encrypted
		}
		ui.Text(c, text).SingleLine()
	})
	add(ui.TableColumn{Title: s.SSH.Fingerprint, ID: "fingerprint", Width: 220}, func(row int) {
		key := keys[row]
		if key.Fingerprint == "" {
			ui.Text(c, s.SSH.Encrypted).FontSize(11).TextColor(p.muted()).SingleLine()
			return
		}
		a.copyableText(c, p, key.Fingerprint, s.SSH.Fingerprint)
	})
	add(ui.TableColumn{Title: s.SSH.Permissions, ID: "permissions", Width: 100}, func(row int) {
		key := keys[row]
		switch key.PermState {
		case domain.PermOK:
			ui.Text(c, s.SSH.PermOwner).FontSize(11).TextColor(p.muted()).SingleLine()
		case domain.PermOpen:
			ui.Text(c, fmt.Sprintf(s.SSH.PermOpen, key.PermDetail)).FontSize(11).TextColor(p.warning()).SingleLine()
		default:
			ui.Text(c, s.SSH.PermUnknown).FontSize(11).TextColor(p.muted()).SingleLine()
		}
	})
	add(ui.TableColumn{Title: s.SSH.Agent, ID: "agent", Width: 88}, func(row int) {
		key := keys[row]
		text, color := s.SSH.AgentUnknown, p.muted()
		if key.AgentKnown {
			if key.InAgent {
				text, color = s.SSH.AgentHeld, p.text()
			} else {
				text = s.SSH.AgentNot
			}
		}
		ui.Text(c, text).FontSize(11).TextColor(color).SingleLine()
	})
	add(ui.TableColumn{Title: s.Tables.Actions, ID: "actions", Width: 200, Fixed: true}, func(row int) {
		key := keys[row]
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, s.SSH.Edit).FontSize(11).Radius(6).Clicked() {
				chosen := key
				a.pending = append(a.pending, func() { a.openSSHEdit(chosen) })
			}
			if key.PublicPath != "" {
				if ui.Button(c, s.SSH.CopyPublic).FontSize(11).Radius(6).Clicked() {
					if pub, err := services.SSH.PublicKey(key); err == nil {
						a.copyValue(pub, key.Name)
					}
				}
			}
		})
	})
	ui.Table(c, &a.sshTable, columns, len(keys), func(row, col int) {
		cells[col](row)
	}).Grow(1)
}

// sshGenerateCommand is the ssh-keygen line the dialog's fields stand for.
func (a *App) sshGenerateCommand() string {
	name := strings.TrimSpace(a.sshGenName)
	if name == "" {
		return ""
	}
	algorithm := "ed25519"
	if a.sshGenType == 1 {
		algorithm = "rsa"
	}
	dir := ""
	if services := a.services(); services != nil && services.SSH != nil {
		if root, err := services.SSH.Dir(); err == nil {
			dir = filepath.Join(root, service.SSHManagedDir)
		}
	}
	if dir == "" {
		dir = "~/.ssh/" + service.SSHManagedDir
	}
	command := fmt.Sprintf("ssh-keygen -t %s -f %s", algorithm, sshQuote(filepath.Join(dir, name+"_"+algorithm)))
	if comment := strings.TrimSpace(a.sshGenComment); comment != "" {
		command += " -C " + sshQuote(comment)
	}
	return command
}

// sshQuote quotes a value for a POSIX shell, so a copied command runs what
// the page says it runs.
func sshQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// sshModals draws the dialogs the page owns.
func (a *App) sshModals(c *ui.Context, p palette) {
	a.sshGenerateModal(c, p)
	a.sshResultModal(c, p)
	a.sshEditModal(c, p)
	a.sshBindModal(c, p)
	a.sshUnbindModal(c, p)
	a.sshRemoteModal(c, p)
	a.sshTunnelModals(c, p)
	a.sshHostModals(c, p)
	a.sshCommandsModal(c, p)
}

// closeSSHGenerate dismisses the generate dialog and forgets its fields,
// passphrase included.
func (a *App) closeSSHGenerate() {
	a.sshGenOpen = false
	a.sshGenBusy = false
	a.sshGenPass = ""
}

func (a *App) sshGenerateModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshGenOpen
	ui.Modal(c, &open, func() {
		if !a.sshGenOpen {
			return
		}
		ui.Column(c).Width(500).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, s.SSH.GenerateTitle).FontSize(16).Bold()
			field(c, p, s.SSH.Purpose, s.SSH.PurposeHint, func() {
				sshTextInput(c, p, &a.sshGenName, s.SSH.Purpose, "github_work", false)
			})
			field(c, p, s.SSH.Algorithm, "", func() {
				segmented(c, p, &a.sshGenType, s.SSH.Algorithm, "ed25519", "RSA 4096")
			})
			field(c, p, s.SSH.Comment, s.SSH.CommentHint, func() {
				sshTextInput(c, p, &a.sshGenComment, s.SSH.Comment, "user@host", false)
			})
			field(c, p, s.SSH.Passphrase, s.SSH.PassphraseHint, func() {
				sshTextInput(c, p, &a.sshGenPass, s.SSH.Passphrase, s.SSH.PassphraseHint, true)
			})
			if command := a.sshGenerateCommand(); command != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, command).FontSize(11).TextColor(p.muted()).SingleLine().Grow(1)
					a.copyButton(c, p, command, s.SSH.CommandTitle)
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				if a.sshGenBusy {
					ui.Spinner(c).Size(13, 13)
				}
				if a.sshGenBusy {
					caption(c, p, s.Chrome.Loading)
				}
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.closeSSHGenerate()
				}
				if ui.PrimaryButton(c, s.SSH.Create).FontSize(12).
					Radius(metrics.ControlRadius).Disabled(a.sshGenBusy).Clicked() {
					a.pending = append(a.pending, a.generateSSHKey)
				}
			})
		})
	})
	if !open {
		a.closeSSHGenerate()
	}
}

func (a *App) sshResultModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshGenerated != nil
	ui.Modal(c, &open, func() {
		if a.sshGenerated == nil {
			return
		}
		ui.Column(c).Width(560).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, s.SSH.GeneratedTitle).FontSize(16).Bold()
			caption(c, p, a.sshGenerated.PrivatePath)
			ui.Column(c).Padding(8, 10).Radius(metrics.ControlRadius).
				Background(p.theme.Surface).Children(func() {
				ui.Text(c, a.sshGeneratedPub).FontSize(11).Selectable()
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				caption(c, p, s.SSH.GeneratedHint)
				ui.Spacer(c)
				a.copyButton(c, p, a.sshGeneratedPub, s.SSH.GeneratedTitle)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.sshGenerated = nil
					a.sshGeneratedPub = ""
				}
			})
		})
	})
	if !open {
		a.sshGenerated = nil
		a.sshGeneratedPub = ""
	}
}
