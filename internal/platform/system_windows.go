//go:build windows

package platform

import (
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
	}
}
