package common

import (
	"context"
	"os"
)

// HostsFileProvider reads the system hosts file. It is read-only here: a
// write needs the system's own consent, asked for where the write happens.
type HostsFileProvider struct {
	path string
}

func NewHostsProvider() *HostsFileProvider {
	return &HostsFileProvider{path: HostsPath()}
}

func (p *HostsFileProvider) HostsPath() string { return p.path }

func (p *HostsFileProvider) ReadHosts(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.ReadFile(p.path)
}
