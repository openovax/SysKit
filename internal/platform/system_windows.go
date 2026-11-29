//go:build windows

package platform

import (
	"syskit/internal/platform/common"
	"syskit/internal/platform/windows"
	"syskit/internal/ports"
)

func newSystem() ports.System {
	resources := windows.NewResourceProvider()
	return system{
		ProcessProvider: common.NewProcessProvider(),
		NetworkProvider: common.NewNetworkProvider(),
		FileProvider:    resources,
		HandleProvider:  resources,
		networkStats:    common.NewNetworkStatsProvider(),
	}
}
