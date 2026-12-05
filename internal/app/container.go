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
	// Hosts reads and writes the system hosts file. Writing asks the system
	// for the privileges it needs; it is nil on a platform with no provider.
	Hosts *service.HostsService
	// SSH reads the user's ssh keys and generates isolated ones; it is nil
	// on a platform with no provider.
	SSH *service.SSHService
}

func NewContainer() *Container {
	return NewContainerWithSystem(platform.NewSystem())
}

func NewContainerWithSystem(system ports.System) *Container {
	processes := service.NewProcessService(system)
	// The sampler turns counters into rates against its own previous read.
	// The overview and the ports page scan on their own clocks while the
	// process page is closed, so a shared sampler measured the CPU and disk
	// rates of one page over the gap since another page's scan. Each
	// collector gets its own.
	ranking := service.NewProcessService(system)
	portOwners := service.NewProcessService(system)
	_, canReleaseHandles := system.(ports.FileHandleCloser)
	var hosts *service.HostsService
	if provider, ok := system.(ports.HostsProvider); ok {
		hosts = service.NewHostsService(provider)
	}
	var sshFiles *service.SSHService
	if provider, ok := system.(ports.SSHProvider); ok {
		sshFiles = service.NewSSHService(provider)
	}
	return &Container{
		Processes:             processes,
		Network:               service.NewNetworkService(system, portOwners),
		Files:                 service.NewFileServiceWithProcessService(system, processes),
		Handles:               service.NewHandleServiceWithProcessService(system, processes),
		Overview:              service.NewOverviewService(ranking, system),
		Doctor:                service.NewDoctorService(system),
		Terminator:            service.NewTerminator(system),
		CanReleaseFileHandles: canReleaseHandles,
		Hosts:                 hosts,
		SSH:                   sshFiles,
	}
}
