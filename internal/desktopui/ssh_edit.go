package desktopui

import (
	"errors"
	"fmt"
	"path"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
)

// Editing a key the page lists: its name, its comment, its passphrase, its
// permissions, or the key itself. The page is read-only until the edit
// dialog opens, and the dialog says what each change does.

// openSSHGenerate shows the generate dialog with its fields cleared.
func (a *App) openSSHGenerate() {
	a.sshGenOpen = true
	a.sshGenName = ""
	a.sshGenType = 0
	a.sshGenComment = ""
	a.sshGenPass = ""
}

// openSSHEdit shows the edit dialog for one key.
func (a *App) openSSHEdit(key domain.SSHKey) {
	a.sshEditKey = &key
	a.sshEditOpen = true
	a.sshEditName = key.Name
	a.sshEditComment = key.Comment
	a.sshEditOld = ""
	a.sshEditNew = ""
	a.sshEditRemove = false
	a.sshEditBusy = false
	a.sshEditDelete = false
}

// closeSSHEdit dismisses the dialog and forgets its passphrases.
func (a *App) closeSSHEdit() {
	a.sshEditOpen = false
	a.sshEditKey = nil
	a.sshEditOld = ""
	a.sshEditNew = ""
	a.sshEditRemove = false
	a.sshEditBusy = false
	a.sshEditDelete = false
}

// sshEditApply rewrites the key the dialog shows.
func (a *App) sshEditApply() {
	services := a.services()
	key := a.sshEditKey
	if services == nil || services.SSH == nil || key == nil || a.sshEditBusy {
		return
	}
	if key.Encrypted && strings.TrimSpace(a.sshEditOld) == "" {
		a.notifyError(a.strings.SSH.PassphraseNeeded)
		return
	}
	comment := a.sshEditComment
	changes := domain.SSHKeyChanges{
		Name:             a.sshEditName,
		Comment:          &comment,
		OldPassphrase:    a.sshEditOld,
		NewPassphrase:    a.sshEditNew,
		RemovePassphrase: a.sshEditRemove,
	}
	a.sshEditBusy = true
	window := a.Window
	go func() {
		edited, err := services.SSH.EditKey(a.ctx, *key, changes)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshEditBusy = false
			if err != nil {
				a.notifyError(sshEditError(a.strings, err))
				return
			}
			a.closeSSHEdit()
			// A rename follows through to the presets that pinned the old name.
			if a.tunnels != nil && edited.PrivatePath != "" && edited.PrivatePath != key.PrivatePath {
				if retargetErr := a.tunnels.RetargetKey(key.PrivatePath, edited.PrivatePath); retargetErr != nil {
					a.notifyError(fmt.Sprintf(a.strings.SSH.TunnelFailed, retargetErr))
					a.pending = append(a.pending, a.loadSSHKeys, a.loadSSHHosts)
					return
				}
			}
			a.notifySuccess(a.strings.SSH.Saved)
			a.pending = append(a.pending, a.loadSSHKeys, a.loadSSHHosts)
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// sshFixPermissions tightens the key the dialog shows to its owner.
func (a *App) sshFixPermissions() {
	services := a.services()
	key := a.sshEditKey
	if services == nil || services.SSH == nil || key == nil {
		return
	}
	if err := services.SSH.FixKeyPermissions(*key); err != nil {
		a.notifyError(fmt.Sprintf(a.strings.SSH.EditFailed, err))
		return
	}
	// The dialog's own copy says the fix landed: the button goes away.
	a.sshEditKey.PermState = domain.PermOK
	a.pending = append(a.pending, a.loadSSHKeys)
}

// sshDelete removes the key the dialog shows, after its confirmation.
func (a *App) sshDelete() {
	services := a.services()
	key := a.sshEditKey
	if services == nil || services.SSH == nil || key == nil {
		return
	}
	if a.tunnels != nil {
		for _, preset := range a.tunnels.Presets() {
			if preset.KeyPath == key.PrivatePath {
				a.notifyError(a.strings.SSH.KeyUsedByTunnel)
				a.sshEditDelete = false
				return
			}
		}
	}
	if err := services.SSH.DeleteKey(a.ctx, *key); err != nil {
		switch {
		case errors.Is(err, domain.ErrSSHKeyInUse):
			a.notifyError(a.strings.SSH.KeyInUse)
		case errors.Is(err, domain.ErrSSHKeyReferenced):
			a.notifyError(a.strings.SSH.KeyReferenced)
		default:
			a.notifyError(fmt.Sprintf(a.strings.SSH.EditFailed, err))
		}
		a.sshEditDelete = false
		return
	}
	a.closeSSHEdit()
	a.notifySuccess(a.strings.SSH.Deleted)
	a.pending = append(a.pending, a.loadSSHKeys, a.loadSSHHosts)
}

// sshEditError says an edit refusal in the reader's language.
func sshEditError(s *i18n.Strings, err error) string {
	switch {
	case errors.Is(err, domain.ErrSSHPassphrase):
		return s.SSH.PassphraseWrong
	case errors.Is(err, domain.ErrSSHNameInvalid):
		return s.SSH.NameInvalid
	case errors.Is(err, domain.ErrSSHKeyExists):
		return s.SSH.NameExists
	case errors.Is(err, domain.ErrSSHKeyReferenced):
		return s.SSH.KeyReferenced
	default:
		return fmt.Sprintf(s.SSH.EditFailed, err)
	}
}

// sshEditModal draws the edit dialog: the fields, then the confirmation a
// delete asks for in its place.
func (a *App) sshEditModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshEditOpen
	ui.Modal(c, &open, func() {
		if !a.sshEditOpen || a.sshEditKey == nil {
			return
		}
		key := *a.sshEditKey
		ui.Column(c).Width(500).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, s.SSH.EditTitle).FontSize(16).Bold()
			caption(c, p, key.PrivatePath)
			if a.sshEditDelete {
				ui.Text(c, s.SSH.DeleteConfirm).FontSize(13)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					if ui.Button(c, s.Kill.Cancel).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.sshEditDelete = false
					}
					if ui.PrimaryButton(c, s.Hosts.Delete).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.pending = append(a.pending, a.sshDelete)
					}
				})
				return
			}
			field(c, p, s.SSH.NewName, s.SSH.NewNameHint, func() {
				sshTextInput(c, p, &a.sshEditName, s.SSH.NewName, s.SSH.NewNameHint, false)
			})
			field(c, p, s.SSH.Comment, s.SSH.CommentHint, func() {
				sshTextInput(c, p, &a.sshEditComment, s.SSH.Comment, "user@host", false)
			})
			newHint := s.SSH.NewPassphraseHint
			if key.Encrypted {
				field(c, p, s.SSH.OldPassphrase, s.SSH.OldPassphraseHint, func() {
					sshTextInput(c, p, &a.sshEditOld, s.SSH.OldPassphrase, s.SSH.OldPassphraseHint, true)
				})
				newHint = s.SSH.NewPassphraseKeep
			}
			field(c, p, s.SSH.NewPassphrase, newHint, func() {
				sshTextInput(c, p, &a.sshEditNew, s.SSH.NewPassphrase, newHint, true)
			})
			if key.Encrypted {
				ui.Checkbox(c, &a.sshEditRemove, s.SSH.RemovePassphrase)
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if key.PermState != domain.PermOK {
					if ui.Button(c, s.SSH.FixPermissions).FontSize(11).Radius(6).Clicked() {
						a.pending = append(a.pending, a.sshFixPermissions)
					}
				}
				if ui.Button(c, s.Hosts.Delete).FontSize(11).Radius(6).Clicked() {
					a.sshEditDelete = true
				}
				ui.Spacer(c)
				if a.sshEditBusy {
					ui.Spinner(c).Size(13, 13)
				}
				if ui.Button(c, s.Kill.Cancel).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.closeSSHEdit()
				}
				if ui.PrimaryButton(c, s.SSH.Save).FontSize(12).
					Radius(metrics.ControlRadius).Disabled(a.sshEditBusy).Clicked() {
					a.pending = append(a.pending, a.sshEditApply)
				}
			})
		})
	})
	if !open {
		a.closeSSHEdit()
	}
}

// sshKeyLabels maps each listed key's private path to the label a dialog
// shows. A file name can appear in both ~/.ssh and ~/.ssh/syskit; the two
// then say which directory they are in, so a choice is never the wrong key.
func (a *App) sshKeyLabels() map[string]string {
	counts := make(map[string]int, len(a.sshKeys))
	for _, key := range a.sshKeys {
		counts[key.Name]++
	}
	labels := make(map[string]string, len(a.sshKeys))
	for _, key := range a.sshKeys {
		label := key.Name
		if counts[key.Name] > 1 {
			if key.Managed {
				label = "syskit/" + key.Name
			} else {
				label = "~/.ssh/" + key.Name
			}
		}
		labels[key.PrivatePath] = label
	}
	return labels
}

// sshKeyByLabel finds the key a dialog's label stands for.
func (a *App) sshKeyByLabel(label string) (domain.SSHKey, bool) {
	labels := a.sshKeyLabels()
	for _, key := range a.sshKeys {
		if labels[key.PrivatePath] == label {
			return key, true
		}
	}
	return domain.SSHKey{}, false
}

// sshKeyLabelForIdentity finds the listed key a block's IdentityFile
// names: an exact path matches, and a bare name matches only when it is
// the only key with it. A wrong answer would verify the wrong key.
func (a *App) sshKeyLabelForIdentity(identity string) (string, bool) {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return "", false
	}
	labels := a.sshKeyLabels()
	norm := strings.ReplaceAll(identity, `\`, "/")
	base := path.Base(norm)
	matched := ""
	count := 0
	for _, key := range a.sshKeys {
		keyPath := strings.ReplaceAll(key.PrivatePath, `\`, "/")
		same := keyPath == norm
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			same = strings.EqualFold(keyPath, norm)
		}
		if same {
			return labels[key.PrivatePath], true
		}
		if key.Name == base {
			matched = labels[key.PrivatePath]
			count++
		}
	}
	if count == 1 {
		return matched, true
	}
	return "", false
}

// sshKeyLabelForHost finds the listed key one of the block's identities
// names.
func (a *App) sshKeyLabelForHost(host domain.SSHHost) (string, bool) {
	for _, identity := range host.IdentityFiles {
		if label, ok := a.sshKeyLabelForIdentity(identity); ok {
			return label, true
		}
	}
	return "", false
}

// sshKeyChoice draws the page's key drop-down, with an option that names
// none, and reports the chosen private path and whether it changed. A
// choice the list does not hold is left alone until the person picks.
func (a *App) sshKeyChoice(c *ui.Context, label, current string) (string, bool) {
	s := a.strings
	labels := a.sshKeyLabels()
	names := make([]string, 0, len(a.sshKeys)+1)
	names = append(names, s.SSH.NoKey)
	paths := make(map[string]string, len(a.sshKeys))
	chosen := s.SSH.NoKey
	for _, key := range a.sshKeys {
		name := labels[key.PrivatePath]
		names = append(names, name)
		paths[name] = key.PrivatePath
		if key.PrivatePath == current {
			chosen = name
		}
	}
	if ui.Select(c, &chosen, names).Label(label).FontSize(13).Changed() {
		return paths[chosen], true
	}
	return current, false
}

// sshTextInput draws one field of the ssh dialogs: the app's field face,
// with a placeholder that shows what to type and the label as the control's
// accessible name.
func sshTextInput(c *ui.Context, p palette, value *string, label, placeholder string, password bool) ui.Element {
	input := ui.TextInput(c, value).
		Placeholder(placeholder).Label(label).
		FontSize(13).Height(metrics.RowHeight).
		Radius(metrics.ControlRadius).
		Background(p.sunken()).BorderWidth(1).BorderColor(p.hairline()).
		PaddingX(10)
	if password {
		input = input.Password()
	}
	return input
}
