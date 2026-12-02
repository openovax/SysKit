//go:build linux

package platform

import (
	"github.com/openovax/syskit/internal/platform/common"
	"github.com/openovax/syskit/internal/ports"
)

func newSystem() ports.System {
	resources := common.NewProcFSProvider()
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
