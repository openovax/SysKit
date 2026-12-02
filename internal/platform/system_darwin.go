//go:build darwin

package platform

import (
	"github.com/openovax/syskit/internal/platform/common"
	"github.com/openovax/syskit/internal/platform/darwin"
	"github.com/openovax/syskit/internal/ports"
)

func newSystem() ports.System {
	resources := darwin.NewResourceProvider()
	return system{
		ProcessProvider: common.NewProcessProvider(),
		NetworkProvider: common.NewNetworkProvider(),
		FileProvider:    resources,
		HandleProvider:  resources,
		networkStats:    common.NewNetworkStatsProvider(),
		networkUsage:    common.NewProcessNetworkUsageProvider(),
		hosts:           common.NewHostsProvider(),
		SSHProvider:     common.NewSSHProvider(),
	}
}
