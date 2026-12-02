package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/openovax/syskit/internal/domain"
)

// Remote actions: checking the server's key before trusting it, appending
// the public half to its authorized_keys, and walking a connection step by
// step. The host key is checked in every path: a key that known_hosts does
// not name is shown to the person and never accepted silently, and one that
// differs from its entry is refused.

// sshConnectTimeout bounds one connection attempt.
const sshConnectTimeout = 12 * time.Second

// sshAddress is host:port, with 22 when the host sets none.
func sshAddress(target domain.SSHTarget) string {
	host := strings.TrimSpace(target.Host)
	port := strings.TrimSpace(target.Port)
	if port == "" {
		port = "22"
	}
	return net.JoinHostPort(host, port)
}

// sshUser is the account to log in as: the target's, else this machine's.
func sshUser(target domain.SSHTarget) string {
	if name := strings.TrimSpace(target.User); name != "" {
		return name
	}
	if current, err := user.Current(); err == nil {
		return current.Username
	}
	return ""
}

// sshAuthMethods turns the target's password or key into ssh methods. A
// password also answers keyboard-interactive prompts, which many servers
// prefer to plain password auth.
func sshAuthMethods(target domain.SSHTarget) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if path := strings.TrimSpace(target.KeyPath); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		raw, err := parseRawSSHPrivate(data, target.KeyPassphrase != "", target.KeyPassphrase)
		if err != nil {
			return nil, err
		}
		signer, err := ssh.NewSignerFromKey(raw)
		if err != nil {
			return nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if target.Password != "" {
		password := target.Password
		methods = append(methods,
			ssh.Password(password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = password
				}
				return answers, nil
			}),
		)
	}
	return methods, nil
}

// knownHostsCallback is the callback of this machine's known_hosts, or nil
// when the file does not exist. A file that cannot be read is an error: a
// broken known_hosts must not read as "every host is new".
func (s *SSHService) knownHostsCallback() (ssh.HostKeyCallback, error) {
	root, err := s.provider.SSHDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, "known_hosts")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	callback, err := knownhosts.New(path)
	if err != nil {
		return nil, fmt.Errorf("read known_hosts: %w", err)
	}
	return callback, nil
}

var (
	errHostKeyUnknown = errors.New("the server's host key is not known yet")
	errHostKeyChanged = errors.New("the server's host key changed")
)

// probeCallback records the server key and answers known_hosts: a known key
// goes on to authentication, an unknown or changed one stops the handshake
// before any credential is sent.
func (s *SSHService) probeCallback(capture *string) (ssh.HostKeyCallback, error) {
	known, err := s.knownHostsCallback()
	if err != nil {
		return nil, err
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		*capture = ssh.FingerprintSHA256(key)
		if known == nil {
			return errHostKeyUnknown
		}
		err := known(hostname, remote, key)
		if err == nil {
			return nil
		}
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) {
			if len(keyErr.Want) == 0 {
				return errHostKeyUnknown
			}
			return errHostKeyChanged
		}
		return err
	}, nil
}

// expectedCallback accepts only the key the probe showed, and keeps it so
// the install path can record it in known_hosts.
func expectedCallback(expected string, capture *string, shown *ssh.PublicKey) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		*capture = fingerprint
		if fingerprint != expected {
			return errHostKeyChanged
		}
		*shown = key
		return nil
	}
}

// Probe connects, checks the server key against known_hosts, and reports
// what it found. When the key is known, authentication is attempted and its
// error is reported beside it; an unknown or changed key stops before any
// credential is sent.
func (s *SSHService) Probe(ctx context.Context, target domain.SSHTarget) (domain.SSHProbe, error) {
	address := sshAddress(target)
	dialer := net.Dialer{Timeout: sshConnectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return domain.SSHProbe{}, fmt.Errorf("connect to %s: %w", address, err)
	}
	defer conn.Close()
	deadline := time.Now().Add(sshConnectTimeout)
	_ = conn.SetDeadline(deadline)

	methods, authErr := sshAuthMethods(target)
	probe := domain.SSHProbe{State: domain.SSHHostKeyUnknown}
	var fingerprint string
	callback, callbackErr := s.probeCallback(&fingerprint)
	if callbackErr != nil {
		return domain.SSHProbe{}, callbackErr
	}
	config := &ssh.ClientConfig{
		User:            sshUser(target),
		Auth:            methods,
		HostKeyCallback: callback,
		Timeout:         sshConnectTimeout,
	}
	clientConn, _, _, handshakeErr := ssh.NewClientConn(conn, address, config)
	probe.Fingerprint = fingerprint
	if clientConn != nil {
		clientConn.Close()
	}
	switch {
	case fingerprint == "":
		return probe, fmt.Errorf("connect to %s: %w", address, handshakeErr)
	case errors.Is(handshakeErr, errHostKeyUnknown):
		probe.State = domain.SSHHostKeyUnknown
		return probe, nil
	case errors.Is(handshakeErr, errHostKeyChanged):
		probe.State = domain.SSHHostKeyChanged
		return probe, domain.ErrSSHHostKeyChanged
	}
	probe.State = domain.SSHHostKeyKnown
	probe.AuthError = probeFailure(methods, authErr, handshakeErr)
	return probe, nil
}

// probeFailure is what to say about a probe whose host key was known:
// nothing when the login worked, the key that could not be loaded when
// nothing was tried, and the handshake's message otherwise. A key that
// failed to load is not a failure when the password got through.
func probeFailure(methods []ssh.AuthMethod, authErr, handshakeErr error) string {
	switch {
	case len(methods) == 0 && authErr != nil:
		return strings.TrimSpace(authErr.Error())
	case handshakeErr != nil:
		return strings.TrimSpace(errorText(handshakeErr, authErr))
	}
	return ""
}

// InstallAuthorizedKey appends one key line to the remote account's
// authorized_keys, once: a line that is already there is left alone. The
// server must be the one the probe showed.
func (s *SSHService) InstallAuthorizedKey(ctx context.Context, target domain.SSHTarget, keyLine, expectedFingerprint string) error {
	address := sshAddress(target)
	methods, err := sshAuthMethods(target)
	if err != nil {
		return err
	}
	if len(methods) == 0 {
		return domain.ErrSSHAuthUnavailable
	}
	var fingerprint string
	var shownKey ssh.PublicKey
	config := &ssh.ClientConfig{
		User:            sshUser(target),
		Auth:            methods,
		HostKeyCallback: expectedCallback(expectedFingerprint, &fingerprint, &shownKey),
		Timeout:         sshConnectTimeout,
	}
	dialer := net.Dialer{Timeout: sshConnectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", address, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(sshConnectTimeout))
	clientConn, chans, reqs, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		if errors.Is(err, errHostKeyChanged) {
			return domain.ErrSSHHostKeyChanged
		}
		return fmt.Errorf("connect to %s: %w", address, err)
	}
	client := ssh.NewClient(clientConn, chans, reqs)
	defer client.Close()
	_ = conn.SetDeadline(time.Now().Add(sshConnectTimeout))

	line := shellSingleQuote(keyLine)
	command := "umask 077; mkdir -p ~/.ssh; touch ~/.ssh/authorized_keys; " +
		"grep -qxF " + line + " ~/.ssh/authorized_keys 2>/dev/null || " +
		"printf '%s\\n' " + line + " >> ~/.ssh/authorized_keys"
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	if out, err := session.CombinedOutput(command); err != nil {
		return fmt.Errorf("write authorized_keys: %w: %s", err, strings.TrimSpace(string(out)))
	}
	// ssh records the key it was told to trust on its first accepted
	// connection; without that line a tunnel later stops at host key
	// verification.
	if shownKey == nil {
		return fmt.Errorf("the server key was not seen")
	}
	return s.recordKnownHost(target, shownKey)
}

// recordKnownHost adds the server key to known_hosts once, under the name
// ssh looks up for the address it connects to.
func (s *SSHService) recordKnownHost(target domain.SSHTarget, key ssh.PublicKey) error {
	root, err := s.provider.SSHDir()
	if err != nil {
		return err
	}
	path := filepath.Join(root, "known_hosts")
	name := knownHostsName(strings.TrimSpace(target.Host), strings.TrimSpace(target.Port))
	line := name + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	if data, readErr := os.ReadFile(path); readErr == nil {
		for _, existing := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(existing) == line {
				return nil
			}
		}
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(line + "\n"); err != nil {
		return err
	}
	return nil
}

// knownHostsName is how known_hosts spells a host: plain for port 22, and
// bracketed with the port otherwise. ssh compares names in lower case.
func knownHostsName(host, port string) string {
	host = strings.ToLower(strings.Trim(host, "[]"))
	if port == "" || port == "22" {
		return host
	}
	return "[" + host + "]:" + port
}

// AuthorizedKeyLine is the .pub line of a key, made from the private key
// when the .pub is missing.
func (s *SSHService) AuthorizedKeyLine(ctx context.Context, key domain.SSHKey, passphrase string) (string, error) {
	if key.PublicPath != "" {
		if line, err := s.PublicKey(key); err == nil {
			return line, nil
		}
	}
	data, err := os.ReadFile(key.PrivatePath)
	if err != nil {
		return "", err
	}
	raw, err := parseRawSSHPrivate(data, key.Encrypted, passphrase)
	if err != nil {
		return "", err
	}
	pub, err := ssh.NewPublicKey(publicSSHKey(raw))
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment := strings.TrimSpace(key.Comment); comment != "" {
		line += " " + comment
	}
	return line, nil
}

// Diagnose walks one connection: resolve, connect, handshake, authenticate,
// with how long each step took. The server key is checked as Probe checks
// it, so an unknown host stops the walk with its fingerprint shown.
func (s *SSHService) Diagnose(ctx context.Context, target domain.SSHTarget) (domain.SSHDiagnosis, error) {
	address := sshAddress(target)
	host := strings.TrimSpace(target.Host)
	diagnosis := domain.SSHDiagnosis{}

	if net.ParseIP(host) == nil {
		start := time.Now()
		addresses, err := net.DefaultResolver.LookupHost(ctx, host)
		step := domain.SSHStep{Kind: "resolve", Detail: strings.Join(addresses, ", "), Duration: time.Since(start)}
		if err != nil {
			step.Failed, step.Detail = true, err.Error()
			diagnosis.Steps = append(diagnosis.Steps, step)
			return diagnosis, nil
		}
		diagnosis.Steps = append(diagnosis.Steps, step)
	}

	start := time.Now()
	dialer := net.Dialer{Timeout: sshConnectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	connectStep := domain.SSHStep{Kind: "connect", Detail: address, Duration: time.Since(start)}
	if err != nil {
		connectStep.Failed, connectStep.Detail = true, err.Error()
		diagnosis.Steps = append(diagnosis.Steps, connectStep)
		return diagnosis, nil
	}
	defer conn.Close()
	diagnosis.Steps = append(diagnosis.Steps, connectStep)

	start = time.Now()
	_ = conn.SetDeadline(start.Add(sshConnectTimeout))
	methods, authErr := sshAuthMethods(target)
	var fingerprint string
	callback, callbackErr := s.probeCallback(&fingerprint)
	if callbackErr != nil {
		diagnosis.Steps = append(diagnosis.Steps, domain.SSHStep{
			Kind: "handshake", Detail: callbackErr.Error(), Failed: true,
		})
		return diagnosis, nil
	}
	config := &ssh.ClientConfig{
		User:            sshUser(target),
		Auth:            methods,
		HostKeyCallback: callback,
		Timeout:         sshConnectTimeout,
	}
	clientConn, _, _, handshakeErr := ssh.NewClientConn(conn, address, config)
	handshakeStep := domain.SSHStep{Kind: "handshake", Detail: fingerprint, Duration: time.Since(start)}
	if clientConn != nil {
		clientConn.Close()
	}
	diagnosis.HostKey = fingerprint
	switch {
	case fingerprint == "":
		handshakeStep.Failed, handshakeStep.Detail = true, errorText(handshakeErr, nil)
		diagnosis.Steps = append(diagnosis.Steps, handshakeStep)
		return diagnosis, nil
	case errors.Is(handshakeErr, errHostKeyUnknown):
		handshakeStep.Failed = true
		handshakeStep.Detail = fingerprint + " (not in known_hosts)"
		diagnosis.Steps = append(diagnosis.Steps, handshakeStep)
		return diagnosis, nil
	case errors.Is(handshakeErr, errHostKeyChanged):
		handshakeStep.Failed = true
		handshakeStep.Detail = fingerprint + " (differs from known_hosts)"
		diagnosis.Steps = append(diagnosis.Steps, handshakeStep)
		return diagnosis, nil
	}
	diagnosis.Steps = append(diagnosis.Steps, handshakeStep)

	authStep := domain.SSHStep{Kind: "auth", Duration: time.Since(start) - handshakeStep.Duration}
	switch {
	case authErr != nil:
		authStep.Failed, authStep.Detail = true, authErr.Error()
	case handshakeErr != nil:
		authStep.Failed, authStep.Detail = true, errorText(handshakeErr, nil)
	default:
		authStep.Detail = "authenticated"
	}
	diagnosis.Steps = append(diagnosis.Steps, authStep)
	return diagnosis, nil
}

// shellSingleQuote quotes a value for a POSIX shell.
func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// errorText is the message of one error, or of the other when the first has
// none.
func errorText(first, second error) string {
	if first != nil {
		return first.Error()
	}
	if second != nil {
		return second.Error()
	}
	return ""
}
