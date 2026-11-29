//go:build darwin

package platform

import (
	"syskit/internal/platform/common"
	"syskit/internal/platform/darwin"
	"syskit/internal/ports"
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
	}
}
