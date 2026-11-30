package app

import (
	"github.com/openovax/syskit/internal/platform"
	"github.com/openovax/syskit/internal/ports"
	"github.com/openovax/syskit/internal/service"
)

// Container holds the services both interfaces share. CLI and desktop
// build it once and never reach past it to a platform adapter.
type Container struct {
	Processes *service.ProcessService
	Network   *service.NetworkService
	Files     *service.FileService
	Handles   *service.HandleService
	Overview  *service.OverviewService
	Doctor    *service.DoctorService
	// Terminator ends processes, under the ownership rule the service
	// enforces once for every platform.
	Terminator *service.Terminator
	// CanReleaseFileHandles says whether this platform can close one file
	// handle a process holds. The Files page offers the action only then.
	CanReleaseFileHandles bool
}

func NewContainer() *Container {
	return NewContainerWithSystem(platform.NewSystem())
}

func NewContainerWithSystem(system ports.System) *Container {
	processes := service.NewProcessService(system)
	_, canReleaseHandles := system.(ports.FileHandleCloser)
	return &Container{
		Processes:             processes,
		Network:               service.NewNetworkService(system, processes),
		Files:                 service.NewFileServiceWithProcessService(system, processes),
		Handles:               service.NewHandleServiceWithProcessService(system, processes),
		Overview:              service.NewOverviewService(processes, system),
		Doctor:                service.NewDoctorService(system),
		Terminator:            service.NewTerminator(system),
		CanReleaseFileHandles: canReleaseHandles,
	}
}
