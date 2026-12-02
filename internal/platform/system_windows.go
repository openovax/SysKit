//go:build windows

package platform

import (
	"context"
	"fmt"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/common"
	"github.com/openovax/syskit/internal/platform/windows"
	"github.com/openovax/syskit/internal/ports"
)

func newSystem() ports.System {
	resources := windows.NewResourceProvider()
	return system{
		ProcessProvider: common.NewProcessProvider(),
		NetworkProvider: common.NewNetworkProvider(),
		FileProvider:    resources,
		HandleProvider:  resources,
		networkStats:    common.NewNetworkStatsProvider(),
		hosts:           common.NewHostsProvider(),
		SSHProvider:     common.NewSSHProvider(),
	}
}

// CloseFileHandle closes one file handle in a process, where the file
// provider can. It is what tells the page this platform offers a release; a
// platform without it leaves the action out.
func (s system) CloseFileHandle(ctx context.Context, pid int32, handle uint64, path string) error {
	closer, ok := s.FileProvider.(ports.FileHandleCloser)
	if !ok {
		return fmt.Errorf("%w: closing a file handle", domain.ErrUnsupported)
	}
	return closer.CloseFileHandle(ctx, pid, handle, path)
}
