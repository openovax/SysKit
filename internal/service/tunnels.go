package service

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/childproc"
)

// Tunnels: presets of ssh -L, -R and -D, and the ssh processes they start.
// The manager supervises those processes, keeps their last lines of stderr
// for the page, and stops them when the app goes away. The command is the
// system's ssh, so a tunnel honours the same config, agent and host keys a
// person's own terminal would.

// tunnelLogLines is how many stderr lines a tunnel keeps.
const tunnelLogLines = 20

// TunnelManager holds the presets and the processes of one app.
type TunnelManager struct {
	mu       sync.Mutex
	path     string
	presets  []domain.SSHTunnel
	statuses map[string]*tunnelProcess
	onChange func()
	// command starts one ssh process; a test replaces it.
	command func(name string, args []string) *exec.Cmd
}

// tunnelProcess is one supervised ssh process.
type tunnelProcess struct {
	cmd           *exec.Cmd
	startedAt     time.Time
	log           []string
	err           string
	authFailed    bool
	hostKeyFailed bool
	exited        bool
	// done closes when the process has been reaped, so Stop can wait for
	// the slot before a restart takes it.
	done chan struct{}
}

// NewTunnelManager returns a manager over a state file. An empty path keeps
// the presets in memory, as a test wants.
func NewTunnelManager(path string) *TunnelManager {
	m := &TunnelManager{path: path, statuses: map[string]*tunnelProcess{}}
	m.load()
	return m
}

// SetOnChange installs the function told when a process changes state, so
// that the page can redraw.
func (m *TunnelManager) SetOnChange(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onChange = fn
}

// Presets lists the stored presets, by name.
func (m *TunnelManager) Presets() []domain.SSHTunnel {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]domain.SSHTunnel(nil), m.presets...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Save stores a preset, adding it or replacing the one with its ID.
func (m *TunnelManager) Save(preset domain.SSHTunnel) (domain.SSHTunnel, error) {
	preset.Name = strings.TrimSpace(preset.Name)
	preset.BindHost = strings.TrimSpace(preset.BindHost)
	preset.BindPort = strings.TrimSpace(preset.BindPort)
	preset.TargetHost = strings.TrimSpace(preset.TargetHost)
	preset.TargetPort = strings.TrimSpace(preset.TargetPort)
	preset.Port = strings.TrimSpace(preset.Port)
	preset.KeyPath = strings.TrimSpace(preset.KeyPath)
	if preset.Name == "" {
		return domain.SSHTunnel{}, domain.TunnelError("the tunnel needs a name")
	}
	if preset.Kind != domain.TunnelKindLocal && preset.Kind != domain.TunnelKindRemote && preset.Kind != domain.TunnelKindDynamic {
		return domain.SSHTunnel{}, domain.TunnelError("the tunnel kind is not local, remote or dynamic")
	}
	preset.Host = strings.TrimSpace(preset.Host)
	preset.User = strings.TrimSpace(preset.User)
	if preset.Host == "" {
		return domain.SSHTunnel{}, domain.TunnelError("the tunnel needs a host")
	}
	// The host and the user travel as one argument to ssh; a value ssh
	// reads as an option would not be an address.
	if !validSSHHost(preset.Host) {
		return domain.SSHTunnel{}, domain.TunnelError("the ssh host is not a plain name or address")
	}
	if preset.User != "" && !validSSHHost(preset.User) {
		return domain.SSHTunnel{}, domain.TunnelError("the ssh user is not a plain name")
	}
	if bind := strings.TrimSpace(preset.BindHost); bind != "" && !validSSHHost(bind) {
		return domain.SSHTunnel{}, domain.TunnelError("the bind address is not a plain address")
	}
	if strings.TrimSpace(preset.BindPort) == "" {
		return domain.SSHTunnel{}, domain.TunnelError("the tunnel needs a bind port")
	}
	if !validSSHPort(strings.TrimSpace(preset.BindPort)) || !validSSHPort(strings.TrimSpace(preset.Port)) {
		return domain.SSHTunnel{}, domain.TunnelError("the port is not a number between 1 and 65535")
	}
	if preset.Kind != domain.TunnelKindDynamic {
		if strings.TrimSpace(preset.TargetHost) == "" || strings.TrimSpace(preset.TargetPort) == "" {
			return domain.SSHTunnel{}, domain.TunnelError("the tunnel needs a target host and port")
		}
		if !validSSHHost(strings.TrimSpace(preset.TargetHost)) {
			return domain.SSHTunnel{}, domain.TunnelError("the target host is not a plain name or address")
		}
		if !validSSHPort(strings.TrimSpace(preset.TargetPort)) {
			return domain.SSHTunnel{}, domain.TunnelError("the port is not a number between 1 and 65535")
		}
	}
	if preset.BindHost == "" {
		preset.BindHost = "127.0.0.1"
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if preset.ID == "" {
		preset.ID = newTunnelID()
	}
	for _, other := range m.presets {
		if other.ID != preset.ID && strings.EqualFold(other.Name, preset.Name) {
			return domain.SSHTunnel{}, domain.ErrTunnelNameTaken
		}
	}
	replaced := false
	for i := range m.presets {
		if m.presets[i].ID == preset.ID {
			if process := m.statuses[preset.ID]; process != nil && !process.exited {
				return domain.SSHTunnel{}, domain.ErrTunnelRunning
			}
			m.presets[i] = preset
			replaced = true
			break
		}
	}
	if !replaced {
		m.presets = append(m.presets, preset)
	}
	if err := m.saveLocked(); err != nil {
		return domain.SSHTunnel{}, err
	}
	return preset, nil
}

// RetargetKey points the presets that named oldPath at newPath, as a key
// rename does.
func (m *TunnelManager) RetargetKey(oldPath, newPath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	moved := false
	for i := range m.presets {
		if sameSSHPath(m.presets[i].KeyPath, oldPath) {
			m.presets[i].KeyPath = newPath
			moved = true
		}
	}
	if !moved {
		return nil
	}
	return m.saveLocked()
}

// Delete removes a preset. A running tunnel is refused: stop it first.
func (m *TunnelManager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if process := m.statuses[id]; process != nil && !process.exited {
		return domain.ErrTunnelRunning
	}
	kept := m.presets[:0]
	for _, preset := range m.presets {
		if preset.ID != id {
			kept = append(kept, preset)
		}
	}
	m.presets = kept
	delete(m.statuses, id)
	return m.saveLocked()
}

// Start runs one preset's ssh process. A bind port that the machine will
// not give is refused before a process starts.
func (m *TunnelManager) Start(preset domain.SSHTunnel) error {
	args, err := tunnelArgs(preset)
	if err != nil {
		return err
	}
	if preset.Kind != domain.TunnelKindRemote && isLoopback(preset.BindHost) {
		if err := checkTunnelPort(preset.BindHost, preset.BindPort); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrTunnelPortInUse, err)
		}
	}

	m.mu.Lock()
	if process := m.statuses[preset.ID]; process != nil && !process.exited {
		m.mu.Unlock()
		return nil
	}
	command := m.command
	m.mu.Unlock()

	var cmd *exec.Cmd
	if command != nil {
		cmd = command("ssh", args)
	} else {
		sshPath, err := exec.LookPath("ssh")
		if err != nil {
			return fmt.Errorf("%w: ssh was not found", domain.ErrTunnelUnsupported)
		}
		cmd = exec.Command(sshPath, args...)
	}
	childproc.Hide(cmd)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	assignTunnelJob(cmd.Process.Pid)

	process := &tunnelProcess{cmd: cmd, startedAt: time.Now(), done: make(chan struct{})}
	m.mu.Lock()
	m.statuses[preset.ID] = process
	onChange := m.onChange
	m.mu.Unlock()
	m.changed(onChange)

	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 4096), 64<<10)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			m.mu.Lock()
			process.log = append(process.log, line)
			if len(process.log) > tunnelLogLines {
				process.log = process.log[len(process.log)-tunnelLogLines:]
			}
			if isTunnelAuthFailure(line) {
				process.authFailed = true
			}
			if isTunnelHostKeyFailure(line) {
				process.hostKeyFailed = true
			}
			m.mu.Unlock()
			m.changed(onChange)
		}
	}()

	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		process.exited = true
		if err != nil {
			process.err = err.Error()
		}
		m.mu.Unlock()
		close(process.done)
		m.changed(onChange)
	}()
	return nil
}

// Stop ends one preset's process, if it runs.
func (m *TunnelManager) Stop(id string) error {
	m.mu.Lock()
	process := m.statuses[id]
	exited := process == nil || process.exited
	m.mu.Unlock()
	if exited {
		return nil
	}
	if process.cmd.Process != nil {
		_ = process.cmd.Process.Kill()
	}
	// Wait for the reap, so a start straight after a stop is a start.
	if process.done != nil {
		select {
		case <-process.done:
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

// StopAll ends every process this manager started, as the app closing does.
func (m *TunnelManager) StopAll() {
	m.mu.Lock()
	processes := make([]*tunnelProcess, 0, len(m.statuses))
	for _, process := range m.statuses {
		if !process.exited {
			processes = append(processes, process)
		}
	}
	m.mu.Unlock()
	for _, process := range processes {
		if process.cmd.Process != nil {
			_ = process.cmd.Process.Kill()
		}
	}
	closeTunnelJob()
}

// Statuses reports every preset's process.
func (m *TunnelManager) Statuses() []domain.SSHTunnelStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.SSHTunnelStatus, 0, len(m.presets))
	for _, preset := range m.presets {
		status := domain.SSHTunnelStatus{ID: preset.ID}
		if process := m.statuses[preset.ID]; process != nil {
			status.Running = !process.exited
			status.StartedAt = process.startedAt
			status.Error = process.err
			status.AuthFailed = process.authFailed
			status.HostKeyFailed = process.hostKeyFailed
			status.Log = append([]string(nil), process.log...)
			if process.cmd.Process != nil {
				status.PID = process.cmd.Process.Pid
			}
		}
		out = append(out, status)
	}
	return out
}

// changed calls the page's redraw outside the lock.
func (m *TunnelManager) changed(fn func()) {
	if fn != nil {
		fn()
	}
}

// load reads the state file, keeping what parses. A file that does not
// parse is copied to a .broken-<timestamp> name first: the next save
// replaces it, and the presets it held stay readable in the copy.
func (m *TunnelManager) load() {
	if m.path == "" {
		return
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	var state struct {
		Tunnels []domain.SSHTunnel `yaml:"tunnels"`
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&state); err != nil {
		broken := m.path + ".broken-" + time.Now().UTC().Format("20060102T150405")
		_ = os.WriteFile(broken, data, 0o600)
		return
	}
	m.presets = state.Tunnels
}

// saveLocked writes the presets. The caller holds the lock.
func (m *TunnelManager) saveLocked() error {
	if m.path == "" {
		return nil
	}
	var text strings.Builder
	text.WriteString("# Written by SysKit. The SSH page reads and writes it.\n")
	encoder := yaml.NewEncoder(&text)
	encoder.SetIndent(2)
	state := struct {
		Tunnels []domain.SSHTunnel `yaml:"tunnels"`
	}{Tunnels: m.presets}
	if err := encoder.Encode(state); err != nil {
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(m.path, []byte(text.String()), 0o600)
}

// tunnelArgs is the ssh command line one preset stands for.
func tunnelArgs(preset domain.SSHTunnel) ([]string, error) {
	if strings.TrimSpace(preset.Host) == "" {
		return nil, domain.TunnelError("the tunnel needs a host")
	}
	args := []string{
		"-N",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
		"-o", "ConnectTimeout=10",
		"-o", "BatchMode=yes",
	}
	bindHost := preset.BindHost
	if bindHost == "" {
		bindHost = "127.0.0.1"
	}
	spec := net.JoinHostPort(bindHost, preset.BindPort)
	switch preset.Kind {
	case domain.TunnelKindLocal:
		args = append(args, "-L", spec+":"+preset.TargetHost+":"+preset.TargetPort)
	case domain.TunnelKindRemote:
		args = append(args, "-R", spec+":"+preset.TargetHost+":"+preset.TargetPort)
	case domain.TunnelKindDynamic:
		args = append(args, "-D", spec)
	default:
		return nil, domain.TunnelError("the tunnel kind is not local, remote or dynamic")
	}
	if preset.Port != "" {
		args = append(args, "-p", preset.Port)
	}
	if preset.KeyPath != "" {
		args = append(args, "-i", preset.KeyPath)
	}
	target := preset.Host
	if preset.User != "" {
		target = preset.User + "@" + preset.Host
	}
	args = append(args, target)
	return args, nil
}

// CommandLine is the ssh command one preset stands for, for the page to
// show and copy.
func CommandLine(preset domain.SSHTunnel) (string, error) {
	args, err := tunnelArgs(preset)
	if err != nil {
		return "", err
	}
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, shellSingleQuote(arg))
	}
	return "ssh " + strings.Join(quoted, " "), nil
}

// isTunnelAuthFailure reports a stderr line where the server refused the
// login, which a person fixes by installing a key, not by retrying.
func isTunnelAuthFailure(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "no supported authentication methods")
}

// isTunnelHostKeyFailure reports a stderr line where ssh stopped because the
// server's key is not in known_hosts, which a diagnosis fixes.
func isTunnelHostKeyFailure(line string) bool {
	return strings.Contains(strings.ToLower(line), "host key verification failed")
}

// LoopbackTunnelBind reports a bind address only this machine reaches,
// which needs no confirmation before a tunnel starts on it.
func LoopbackTunnelBind(host string) bool { return isLoopback(host) }

// checkTunnelPort reports whether the local bind can be taken.
func checkTunnelPort(host, port string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	return listener.Close()
}

// isLoopback reports a bind address that only this machine reaches.
func isLoopback(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "", "127.0.0.1", "localhost", "::1":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// newTunnelID makes a preset's file name: short and unique.
func newTunnelID() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("tunnel-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(raw[:])
}
