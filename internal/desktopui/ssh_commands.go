package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// The common-commands dialog: the ssh lines a person reaches for, each
// named by its scenario and shown as it would be typed, with a copy button.

// sshCommandExample is one scenario and the command it stands for.
type sshCommandExample struct {
	scenario string
	command  string
}

// sshCommandExamples is the list the dialog shows. The examples name a key
// this tool writes and a host to replace.
func (a *App) sshCommandExamples() []sshCommandExample {
	s := a.strings.SSH
	key := "~/.ssh/syskit/github_work_ed25519"
	host := "root@example.com"
	return []sshCommandExample{
		{s.CmdGenerate, `ssh-keygen -t ed25519 -C "user@host" -f ` + key},
		{s.CmdInstall, "ssh-copy-id -i " + key + ".pub " + host},
		{s.CmdLogin, "ssh -i " + key + " -o IdentitiesOnly=yes " + host},
		{s.CmdLocal, "ssh -N -L 127.0.0.1:8080:localhost:80 " + host},
		{s.CmdRemote, "ssh -N -R 127.0.0.1:8080:localhost:80 " + host},
		{s.CmdDynamic, "ssh -N -D 127.0.0.1:1080 " + host},
		{s.CmdKeepAlive, "ssh -o ServerAliveInterval=30 -o ServerAliveCountMax=3 " + host},
		{s.CmdEffective, "ssh -G example.com"},
	}
}

// openSSHCommands shows the common-commands dialog.
func (a *App) openSSHCommands() { a.sshCommandsOpen = true }

// closeSSHCommands dismisses the common-commands dialog.
func (a *App) closeSSHCommands() { a.sshCommandsOpen = false }

// sshCommandsModal draws the dialog: one block per scenario, its command,
// and the button that copies it.
func (a *App) sshCommandsModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshCommandsOpen
	ui.Modal(c, &open, func() {
		if !a.sshCommandsOpen {
			return
		}
		ui.Column(c).Width(640).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, s.SSH.CommonCommands).FontSize(16).Bold()
			caption(c, p, s.SSH.CommonHint)
			ui.Scroll(c).Height(420).Children(func() {
				ui.Column(c).Gap(12).Children(func() {
					for _, example := range a.sshCommandExamples() {
						scenario, command := example.scenario, example.command
						ui.Column(c).Gap(3).Children(func() {
							ui.Text(c, scenario).FontSize(12).Bold()
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, command).FontSize(11).Selectable().Grow(1).SingleLine()
								a.copyButton(c, p, command, scenario)
							})
						})
					}
				})
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
					Radius(metrics.ControlRadius).Clicked() {
					a.closeSSHCommands()
				}
			})
		})
	})
	if !open {
		a.closeSSHCommands()
	}
}
