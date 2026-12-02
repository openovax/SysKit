package domain

import "time"

// Tunnel kinds, as the stored file and ssh spell them.
const (
	TunnelKindLocal   = "local"
	TunnelKindRemote  = "remote"
	TunnelKindDynamic = "dynamic"
)

// SSHTunnel is one forwarding preset: what to forward, through which host,
// under which name. The zero values mean "unset", with the bind address
// defaulting to loopback.
type SSHTunnel struct {
	// ID is the preset's name in the stored file, never shown.
	ID string
	// Name is what the page shows, unique among presets.
	Name string
	// Kind is "local" (-L), "remote" (-R) or "dynamic" (-D).
	Kind string
	// BindHost and BindPort are where the tunnel listens; BindHost empty
	// means 127.0.0.1.
	BindHost string
	BindPort string
	// TargetHost and TargetPort are what -L and -R forward to; a dynamic
	// tunnel has none.
	TargetHost string
	TargetPort string
	// Host is the ssh server, as a config alias or an address; User and
	// Port are the account and the server's port; KeyPath pins a key.
	Host    string
	User    string
	Port    string
	KeyPath string
}

// SSHTunnelStatus is one preset's process right now.
type SSHTunnelStatus struct {
	ID string
	// Running is set while the ssh process lives.
	Running bool
	// PID is the process, when it runs.
	PID int
	// StartedAt is when it started.
	StartedAt time.Time
	// Error is why the last attempt failed or why it exited.
	Error string
	// AuthFailed is set when stderr said the server refused the login, so
	// the page can point at passwordless setup instead of the raw line.
	AuthFailed bool
	// HostKeyFailed is set when stderr said the server's key is not in
	// known_hosts, which a diagnosis fixes.
	HostKeyFailed bool
	// Log holds the last lines of the process's stderr, oldest first.
	Log []string
}

// Tunnel refusals the page reports.
var (
	// ErrTunnelNameTaken reports a preset name another preset uses.
	ErrTunnelNameTaken = TunnelError("a tunnel with that name already exists")
	// ErrTunnelRunning reports a change to a preset whose process runs.
	ErrTunnelRunning = TunnelError("the tunnel is running")
	// ErrTunnelPortInUse reports a local bind the machine will not give.
	ErrTunnelPortInUse = TunnelError("the bind port is in use")
	// ErrTunnelUnsupported reports a platform that cannot supervise the
	// ssh client.
	ErrTunnelUnsupported = TunnelError("starting tunnels is not available on this platform")
)

// TunnelError is a refusal of the tunnel page.
type TunnelError string

func (e TunnelError) Error() string { return string(e) }
