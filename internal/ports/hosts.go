package ports

import "context"

// HostsProvider reads the system's hosts file. Writing is not part of the
// provider: it needs the system's own consent, which the desktop app asks for
// at save time.
type HostsProvider interface {
	HostsPath() string
	ReadHosts(context.Context) ([]byte, error)
}
