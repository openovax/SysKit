package platform

import "syskit/internal/ports"

type system struct {
	ports.ProcessProvider
	ports.NetworkProvider
	ports.FileProvider
	ports.HandleProvider
}

func NewSystem() ports.System {
	return newSystem()
}
