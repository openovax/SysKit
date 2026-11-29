package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// DoctorService probes what this build may do on this machine. Every probe
// is read-only: it never signals a process it did not start, never closes
// a handle and never writes a file.
type DoctorService struct {
	processes ports.ProcessProvider
	network   ports.NetworkProvider
	files     ports.FileProvider
	handles   ports.HandleProvider
	now       func() time.Time
}

func NewDoctorService(system ports.System) *DoctorService {
	return &DoctorService{
		processes: system,
		network:   system,
		files:     system,
		handles:   system,
		now:       time.Now,
	}
}

// Doctor reports the platform and the outcome of each capability probe.
//
// The probes read this process's own file descriptors and handles rather
// than another process's, so that the report says what privileges allow
// without touching anyone else's data or needing a target the user did not
// name.
func (s *DoctorService) Doctor(ctx context.Context) (domain.DoctorReport, error) {
	if err := ctx.Err(); err != nil {
		return domain.DoctorReport{}, err
	}

	executable, _ := os.Executable()
	report := domain.DoctorReport{
		Platform:   runtime.GOOS,
		Arch:       runtime.GOARCH,
		Executable: executable,
		Elevated:   elevated(),
		Checks: []domain.CapabilityCheck{
			s.checkProcesses(ctx),
			s.checkNetwork(ctx),
			s.checkFiles(ctx),
			s.checkHandles(ctx),
			checkSignalling(),
		},
	}
	if err := ctx.Err(); err != nil {
		return domain.DoctorReport{}, err
	}
	return report, nil
}

func (s *DoctorService) checkProcesses(ctx context.Context) domain.CapabilityCheck {
	processes, err := s.processes.ListProcesses(ctx)
	return probeCheck("process scan", len(processes), err)
}

func (s *DoctorService) checkNetwork(ctx context.Context) domain.CapabilityCheck {
	ports, err := s.network.ListPorts(ctx)
	return probeCheck("network scan", len(ports), err)
}

func (s *DoctorService) checkFiles(ctx context.Context) domain.CapabilityCheck {
	owners, err := s.files.FindProcessFiles(ctx, int32(os.Getpid()))
	return probeCheck("file scan", len(owners), err)
}

func (s *DoctorService) checkHandles(ctx context.Context) domain.CapabilityCheck {
	handles, err := s.handles.ListProcessHandles(ctx, int32(os.Getpid()))
	return probeCheck("handle scan", len(handles), err)
}

// checkSignalling reports whether this process may signal processes. It
// asks the operating system with signal 0, which checks permission without
// delivering anything, and only for this process.
func checkSignalling() domain.CapabilityCheck {
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		return domain.CapabilityCheck{Name: "process signalling", Status: domain.CapabilityFailed, Detail: err.Error()}
	}
	if err := signalZero(self); err != nil {
		return domain.CapabilityCheck{Name: "process signalling", Status: domain.CapabilityDenied, Detail: err.Error()}
	}
	return domain.CapabilityCheck{
		Name:   "process signalling",
		Status: domain.CapabilityOK,
		Detail: "own processes; other users' processes need elevation",
	}
}

func probeCheck(name string, count int, err error) domain.CapabilityCheck {
	switch {
	case err == nil:
		return domain.CapabilityCheck{Name: name, Status: domain.CapabilityOK, Detail: fmt.Sprintf("%d entries", count)}
	case errors.Is(err, domain.ErrPartialResult):
		return domain.CapabilityCheck{
			Name:   name,
			Status: domain.CapabilityPartial,
			Detail: fmt.Sprintf("%d entries; %v", count, err),
		}
	case errors.Is(err, domain.ErrPermissionDenied):
		return domain.CapabilityCheck{Name: name, Status: domain.CapabilityDenied, Detail: err.Error()}
	case errors.Is(err, domain.ErrUnsupported):
		return domain.CapabilityCheck{Name: name, Status: domain.CapabilityUnsupported, Detail: err.Error()}
	default:
		return domain.CapabilityCheck{Name: name, Status: domain.CapabilityFailed, Detail: err.Error()}
	}
}
