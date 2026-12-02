package desktopui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/i18n"
)

// The remote actions of one host: setting up passwordless login and walking
// a connection step by step. Both connect only when asked, show the server
// key before it is trusted, and keep the password in memory for the one
// attempt.

const (
	sshRemoteInstall = iota
	sshRemoteDiagnose
)

// openSSHRemote shows the dialog for one host in one of its two modes.
func (a *App) openSSHRemote(host domain.SSHHost, mode int) {
	a.sshRemoteHost = &host
	a.sshRemoteMode = mode
	a.sshRemoteUser = host.User
	a.sshRemotePort = strings.TrimSpace(host.Port)
	if a.sshRemotePort == "" {
		a.sshRemotePort = "22"
	}
	a.sshRemoteKey = ""
	labels := a.sshKeyLabels()
	if services := a.services(); services != nil && services.SSH != nil {
		if bound, ok, err := services.SSH.BoundKeyPath(host.Pattern); err == nil && ok {
			a.sshRemoteKey = labels[bound]
		}
	}
	if a.sshRemoteKey == "" {
		// A block that names a key starts on it, so a verify checks the
		// key the host really uses.
		if label, ok := a.sshKeyLabelForHost(host); ok {
			a.sshRemoteKey = label
		}
	}
	if a.sshRemoteKey == "" && len(a.sshKeys) > 0 {
		a.sshRemoteKey = labels[a.sshKeys[0].PrivatePath]
	}
	a.sshRemotePassword = ""
	a.sshRemotePassphrase = ""
	a.sshRemoteBusy = false
	a.sshRemoteFingerprint = ""
	a.sshRemoteDiagnosis = nil
}

// closeSSHRemote dismisses the dialog and forgets its secrets.
func (a *App) closeSSHRemote() {
	a.sshRemoteBusy = false
	a.sshRemotePassword = ""
	a.sshRemotePassphrase = ""
	a.sshRemoteFingerprint = ""
	a.sshRemoteDiagnosis = nil
}

// errVerifyHostKeyUnrecorded reports a key-only reconnect that stopped at
// host key verification although the key was just recorded: that is a
// failure of the check, not a proof that the key logs in.
var errVerifyHostKeyUnrecorded = errors.New("the recorded host key was not recognized")

// keyChangedAlert stops the remote flow and says the server key changed:
// that is a security event, not a message to pass by.
func (a *App) keyChangedAlert() {
	a.closeSSHRemote()
	a.sshRemoteHost = nil
	a.showAlert(a.strings.SSH.AlertTitle, a.strings.SSH.RemoteChanged)
}

// verifyFailure says why a key-only probe did not prove the key logs in,
// or nil when it did.
func verifyFailure(probe domain.SSHProbe, probeErr error) error {
	switch {
	case probeErr != nil:
		return probeErr
	case probe.State != domain.SSHHostKeyKnown:
		return errVerifyHostKeyUnrecorded
	case probe.AuthError != "":
		return errors.New(probe.AuthError)
	}
	return nil
}

// sshRemoteAddress is the host to connect to: its HostName, else its
// pattern, which must not be a wildcard.
func (a *App) sshRemoteAddress(host domain.SSHHost) (string, error) {
	address := strings.TrimSpace(host.HostName)
	if address == "" {
		address = strings.TrimSpace(host.Pattern)
	}
	if address == "" || strings.ContainsAny(address, "*? \t") || strings.HasPrefix(address, "-") {
		return "", domain.ErrSSHHostInvalid
	}
	return address, nil
}

// sshRemoteTarget is the account the dialog's fields describe.
func (a *App) sshRemoteTarget(host domain.SSHHost, address string) domain.SSHTarget {
	target := domain.SSHTarget{
		Host:          address,
		User:          strings.TrimSpace(a.sshRemoteUser),
		Port:          strings.TrimSpace(a.sshRemotePort),
		Password:      a.sshRemotePassword,
		KeyPassphrase: a.sshRemotePassphrase,
	}
	if key, ok := a.sshKeyByLabel(a.sshRemoteKey); ok {
		target.KeyPath = key.PrivatePath
	}
	return target
}

// sshRemoteStart runs the dialog's action: a diagnosis, or the probe that
// comes before an install.
func (a *App) sshRemoteStart() {
	services := a.services()
	host := a.sshRemoteHost
	if services == nil || services.SSH == nil || host == nil || a.sshRemoteBusy {
		return
	}
	if a.sshRemoteMode == sshRemoteInstall && strings.ContainsAny(host.Pattern, "*?!") {
		a.notifyError(a.strings.SSH.BindWildcard)
		return
	}
	address, err := a.sshRemoteAddress(*host)
	if err != nil {
		a.notifyError(a.strings.SSH.HostInvalid)
		return
	}
	target := a.sshRemoteTarget(*host, address)
	if a.sshRemoteMode == sshRemoteDiagnose {
		a.runSSHDiagnosis(target)
		return
	}
	a.runSSHInstallProbe(*host, target)
}

// runSSHInstallProbe connects, checks the server key, and installs when the
// key is one this machine already knows.
func (a *App) runSSHInstallProbe(host domain.SSHHost, target domain.SSHTarget) {
	services := a.services()
	if services == nil || services.SSH == nil {
		return
	}
	if target.Password == "" && target.KeyPath == "" {
		a.notifyError(a.strings.SSH.RemoteAuthMissing)
		return
	}
	if _, ok := a.sshKeyByLabel(a.sshRemoteKey); !ok {
		a.notifyError(a.strings.SSH.RemoteNoKeys)
		return
	}
	a.sshRemoteBusy = true
	a.sshRemoteFingerprint = ""
	window := a.Window
	go func() {
		probe, err := services.SSH.Probe(a.ctx, target)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshRemoteBusy = false
			switch {
			case err != nil:
				if err == domain.ErrSSHHostKeyChanged {
					a.keyChangedAlert()
				} else {
					a.notifyError(fmt.Sprintf(a.strings.SSH.RemoteFailed, err))
				}
			case probe.State == domain.SSHHostKeyChanged:
				a.keyChangedAlert()
			case probe.State == domain.SSHHostKeyUnknown:
				a.sshRemoteFingerprint = probe.Fingerprint
			case probe.AuthError != "":
				a.notifyError(fmt.Sprintf(a.strings.SSH.RemoteFailed, probe.AuthError))
			default:
				a.pending = append(a.pending, func() { a.sshRemoteInstall(probe.Fingerprint) })
			}
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// sshRemoteInstall writes the selected key to the account's
// authorized_keys, for the server key the probe showed.
func (a *App) sshRemoteInstall(expected string) {
	services := a.services()
	host := a.sshRemoteHost
	if services == nil || services.SSH == nil || host == nil {
		return
	}
	if a.sshRemoteMode == sshRemoteInstall && strings.ContainsAny(host.Pattern, "*?!") {
		a.notifyError(a.strings.SSH.BindWildcard)
		return
	}
	address, err := a.sshRemoteAddress(*host)
	if err != nil {
		a.notifyError(a.strings.SSH.HostInvalid)
		return
	}
	target := a.sshRemoteTarget(*host, address)
	key, ok := a.sshKeyByLabel(a.sshRemoteKey)
	if !ok {
		a.notifyError(a.strings.SSH.RemoteNoKeys)
		return
	}
	passphrase := a.sshRemotePassphrase
	a.sshRemoteBusy = true
	window := a.Window
	go func() {
		line, err := services.SSH.AuthorizedKeyLine(a.ctx, key, passphrase)
		if err == nil {
			err = services.SSH.InstallAuthorizedKey(a.ctx, target, line, expected)
		}
		if err == nil {
			// The key has to be the identity ssh uses here too: a key in
			// ~/.ssh/syskit is not tried unless the host names it.
			_, err = services.SSH.BindKey(a.ctx, host.Pattern, key)
		}
		// Verify what was set up: a second connection with no password, so
		// a failure names the reason here instead of leaving a tunnel to
		// find it later.
		var verifyErr error
		if err == nil {
			check := target
			check.Password = ""
			if !key.Encrypted {
				check.KeyPassphrase = ""
			}
			probe, probeErr := services.SSH.Probe(a.ctx, check)
			verifyErr = verifyFailure(probe, probeErr)
		}
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshRemoteBusy = false
			if err != nil {
				if err == domain.ErrSSHHostKeyChanged {
					a.keyChangedAlert()
				} else {
					a.notifyError(fmt.Sprintf(a.strings.SSH.RemoteFailed, err))
				}
				return
			}
			a.pending = append(a.pending, a.loadSSHHosts)
			if verifyErr != nil {
				switch {
				case errors.Is(verifyErr, errVerifyHostKeyUnrecorded):
					a.notifyError(a.strings.SSH.RemoteVerifyUnknown)
				case errors.Is(verifyErr, domain.ErrSSHHostKeyChanged):
					a.keyChangedAlert()
				default:
					a.notifyError(fmt.Sprintf(a.strings.SSH.RemoteVerifyFailed, verifyErr))
				}
				return
			}
			a.closeSSHRemote()
			a.sshRemoteHost = nil
			a.notifySuccess(a.strings.SSH.RemoteInstalled + a.strings.SSH.RemoteVerified)
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// runSSHDiagnosis walks the connection and records each step.
func (a *App) runSSHDiagnosis(target domain.SSHTarget) {
	services := a.services()
	if services == nil || services.SSH == nil {
		return
	}
	a.sshRemoteBusy = true
	a.sshRemoteDiagnosis = nil
	window := a.Window
	go func() {
		diagnosis, err := services.SSH.Diagnose(a.ctx, target)
		apply := func() {
			a.viewMu.Lock()
			defer a.viewMu.Unlock()
			a.sshRemoteBusy = false
			if err != nil {
				a.notifyError(fmt.Sprintf(a.strings.SSH.RemoteFailed, err))
				return
			}
			a.sshRemoteDiagnosis = &diagnosis
		}
		if window == nil {
			apply()
			return
		}
		window.Update(apply)
	}()
}

// sshRemoteModal draws the remote dialog: its fields, the trust question an
// unknown server key asks, or the steps a diagnosis walked.
func (a *App) sshRemoteModal(c *ui.Context, p palette) {
	s := a.strings
	open := a.sshRemoteHost != nil
	ui.Modal(c, &open, func() {
		if a.sshRemoteHost == nil {
			return
		}
		host := *a.sshRemoteHost
		title := s.SSH.RemoteTitle
		if a.sshRemoteMode == sshRemoteDiagnose {
			title = s.SSH.DiagnoseTitle
		}
		ui.Column(c).Width(540).MaxWidthPercent(modalWidthPercent).Gap(12).Children(func() {
			ui.Text(c, fmt.Sprintf(title, host.Pattern)).FontSize(16).Bold()
			switch {
			case a.sshRemoteFingerprint != "":
				if a.sshRemoteMode == sshRemoteDiagnose {
					// A diagnosis never installs anything: the unknown key is
					// the finding, and passwordless setup records it.
					ui.Text(c, a.sshRemoteFingerprint).FontSize(13).Selectable()
					caption(c, p, s.SSH.DiagnoseHostKeyUnknown)
					ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
						if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
							Radius(metrics.ControlRadius).Clicked() {
							a.closeSSHRemote()
							a.sshRemoteHost = nil
						}
					})
					break
				}
				ui.Text(c, fmt.Sprintf(s.SSH.RemoteFingerprint, a.sshRemoteFingerprint)).
					FontSize(13).Selectable()
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					if ui.Button(c, s.Kill.Cancel).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.sshRemoteFingerprint = ""
					}
					if ui.PrimaryButton(c, s.SSH.RemoteTrust).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						fingerprint := a.sshRemoteFingerprint
						a.sshRemoteFingerprint = ""
						a.pending = append(a.pending, func() { a.sshRemoteInstall(fingerprint) })
					}
				})
			case a.sshRemoteDiagnosis != nil:
				a.sshDiagnosisSteps(c, p, *a.sshRemoteDiagnosis)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					a.copyButton(c, p, sshDiagnosisText(a.strings, *a.sshRemoteDiagnosis), s.SSH.Diagnose)
					if ui.Button(c, s.SSH.RemoteRun).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.pending = append(a.pending, a.sshRemoteStart)
					}
					if ui.PrimaryButton(c, s.Common.Close).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.closeSSHRemote()
						a.sshRemoteHost = nil
					}
				})
			default:
				field(c, p, s.SSH.RemoteUser, "", func() {
					sshTextInput(c, p, &a.sshRemoteUser, s.SSH.RemoteUser, "root", false)
				})
				field(c, p, s.SSH.PortCol, "", func() {
					sshTextInput(c, p, &a.sshRemotePort, s.SSH.PortCol, "22", false)
				})
				if a.sshRemoteMode == sshRemoteInstall && len(a.sshKeys) == 0 {
					caption(c, p, s.SSH.RemoteNoKeys)
				} else if len(a.sshKeys) > 0 {
					field(c, p, s.SSH.RemoteKey, "", func() {
						labels := a.sshKeyLabels()
						if a.sshRemoteKey == "" && len(a.sshKeys) > 0 {
							a.sshRemoteKey = labels[a.sshKeys[0].PrivatePath]
						}
						names := make([]string, len(a.sshKeys))
						for i, key := range a.sshKeys {
							names[i] = labels[key.PrivatePath]
						}
						ui.Select(c, &a.sshRemoteKey, names).Label(s.SSH.RemoteKey).FontSize(13)
					})
				}
				field(c, p, s.SSH.RemotePassword, "", func() {
					sshTextInput(c, p, &a.sshRemotePassword, s.SSH.RemotePassword, s.SSH.Optional, true)
				})
				field(c, p, s.SSH.RemotePassphrase, "", func() {
					sshTextInput(c, p, &a.sshRemotePassphrase, s.SSH.RemotePassphrase, s.SSH.PassphraseHint, true)
				})
				if a.sshRemoteKey != "" {
					caption(c, p, fmt.Sprintf(s.SSH.SelectedKey, a.sshRemoteKey))
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
					if a.sshRemoteBusy {
						ui.Spinner(c).Size(13, 13)
						caption(c, p, s.Chrome.Loading)
					}
					if ui.Button(c, s.Kill.Cancel).FontSize(12).
						Radius(metrics.ControlRadius).Clicked() {
						a.closeSSHRemote()
						a.sshRemoteHost = nil
					}
					label := s.SSH.RemoteConnect
					if a.sshRemoteMode == sshRemoteDiagnose {
						label = s.SSH.RemoteRun
					}
					if ui.PrimaryButton(c, label).FontSize(12).
						Radius(metrics.ControlRadius).Disabled(a.sshRemoteBusy).Clicked() {
						a.pending = append(a.pending, a.sshRemoteStart)
					}
				})
			}
		})
	})
	if !open {
		a.closeSSHRemote()
	}
}

// sshDiagnosisSteps lists what the diagnosis walked, one line a step.
func (a *App) sshDiagnosisSteps(c *ui.Context, p palette, diagnosis domain.SSHDiagnosis) {
	s := a.strings
	ui.Column(c).Gap(4).Children(func() {
		for _, step := range diagnosis.Steps {
			label := sshStepLabel(s, step.Kind)
			color := p.muted()
			if step.Failed {
				color = p.warning()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, label).FontSize(12).Width(110).TextColor(color)
				ui.Text(c, fmt.Sprintf("%d ms", step.Duration.Milliseconds())).FontSize(11).
					Width(70).TextColor(p.muted())
				ui.Text(c, step.Detail).FontSize(11).Grow(1).TextColor(color).Selectable()
			})
		}
	})
}

// sshStepLabel is the reader's name for one diagnosis step.
func sshStepLabel(s *i18n.Strings, kind string) string {
	switch kind {
	case "resolve":
		return s.SSH.StepResolve
	case "connect":
		return s.SSH.StepConnect
	case "handshake":
		return s.SSH.StepHandshake
	case "auth":
		return s.SSH.StepAuth
	default:
		return kind
	}
}

// sshDiagnosisText is the whole walk as one copyable text, for a bug report.
func sshDiagnosisText(s *i18n.Strings, diagnosis domain.SSHDiagnosis) string {
	var b strings.Builder
	for _, step := range diagnosis.Steps {
		fmt.Fprintf(&b, "%s\t%d ms\t%s\n", sshStepLabel(s, step.Kind), step.Duration.Milliseconds(), step.Detail)
	}
	return strings.TrimSpace(b.String())
}
