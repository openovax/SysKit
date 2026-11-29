package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type ProcessLister interface {
	ListProcesses(context.Context) (domain.Result[[]domain.Process], error)
}

// processSummarizer is the same listing with the fields a ranking reads.
// Naming a port's owner needs only the name and the executable, so the
// port table asks for the summary where the source offers one: the full
// list reads every command line and thread count, which no port row shows.
type processSummarizer interface {
	ListProcessSummaries(context.Context) (domain.Result[[]domain.Process], error)
}

type PortFilter struct {
	Protocol string
	Port     *uint32
}

type NetworkService struct {
	network   ports.NetworkProvider
	processes ProcessLister
	source    string
	now       func() time.Time
}

func NewNetworkService(network ports.NetworkProvider, processes ProcessLister) *NetworkService {
	return &NetworkService{
		network:   network,
		processes: processes,
		source:    "gopsutil/net",
		now:       time.Now,
	}
}

// PortsWithProcesses is one collection answering both of the ports page's
// questions: which ports are open, and which processes hold them.
//
// The process list is the one the port owners were named from, so returning
// it costs the caller no second read: the page that groups ports by program
// pays one summary scan per refresh rather than two.
type PortsWithProcesses struct {
	Ports domain.Result[[]domain.Port]
	// Processes is nil when the process list could not be read at all. The
	// ports are still returned, with a warning naming what was missed.
	Processes *domain.Result[[]domain.Process]
}

// ListPorts collects the listening ports alone, for callers that ask only
// that question.
func (s *NetworkService) ListPorts(ctx context.Context) (domain.Result[[]domain.Port], error) {
	both, err := s.ListPortsWithProcesses(ctx)
	return both.Ports, err
}

func (s *NetworkService) ListPortsWithProcesses(ctx context.Context) (PortsWithProcesses, error) {
	if err := ctx.Err(); err != nil {
		return PortsWithProcesses{}, err
	}

	items, err := s.network.ListPorts(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return PortsWithProcesses{}, ctxErr
	}
	if isContextError(err) {
		return PortsWithProcesses{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return PortsWithProcesses{}, err
	}
	complete, warnings := networkResultStatus(err)

	if err := ctx.Err(); err != nil {
		return PortsWithProcesses{}, err
	}
	processResult, processErr := readProcessesForPortNames(ctx, s.processes)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return PortsWithProcesses{}, ctxErr
	}
	if isContextError(processErr) {
		return PortsWithProcesses{}, processErr
	}
	processPartial := errors.Is(processErr, domain.ErrPartialResult)
	if processErr != nil {
		complete = false
		warnings = append(warnings, processErr.Error())
	}
	if processErr == nil || processPartial {
		if !processResult.Complete {
			complete = false
		}
		warnings = append(warnings, processResult.Warnings...)
	}

	var namesByPID map[int32]string
	var executablesByPID map[int32]string
	if processErr == nil || processPartial {
		namesByPID = make(map[int32]string, len(processResult.Data))
		executablesByPID = make(map[int32]string, len(processResult.Data))
		for _, process := range processResult.Data {
			if err := ctx.Err(); err != nil {
				return PortsWithProcesses{}, err
			}
			namesByPID[process.PID] = process.Name
			executablesByPID[process.PID] = process.Executable
		}
	}

	result := append([]domain.Port(nil), items...)
	unresolved := 0
	for i := range result {
		if err := ctx.Err(); err != nil {
			return PortsWithProcesses{}, err
		}
		if result[i].PID != 0 {
			if name, ok := namesByPID[result[i].PID]; ok {
				result[i].Process = name
			}
			// The executable travels with the port so that the tree can
			// group by application without asking another page's section.
			if executable, ok := executablesByPID[result[i].PID]; ok {
				result[i].Executable = executable
			}
		}
		if result[i].Process == "" {
			unresolved++
		}
	}
	if unresolved > 0 && (processErr == nil || processPartial) {
		complete = false
		warnings = append(warnings, fmt.Sprintf("process name association failed for %d port entries", unresolved))
	}

	var sortErr error
	sort.Slice(result, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		sortErr = ctx.Err()
		if sortErr != nil {
			return false
		}
		if result[i].Protocol != result[j].Protocol {
			return result[i].Protocol < result[j].Protocol
		}
		if result[i].LocalPort != result[j].LocalPort {
			return result[i].LocalPort < result[j].LocalPort
		}
		if result[i].LocalAddr != result[j].LocalAddr {
			return result[i].LocalAddr < result[j].LocalAddr
		}
		return result[i].PID < result[j].PID
	})
	if sortErr != nil {
		return PortsWithProcesses{}, sortErr
	}
	if err := ctx.Err(); err != nil {
		return PortsWithProcesses{}, err
	}

	both := PortsWithProcesses{
		Ports: domain.Result[[]domain.Port]{
			Data:        result,
			CollectedAt: s.now().UTC(),
			Source:      s.source,
			Complete:    complete,
			Warnings:    warnings,
		},
	}
	if processErr == nil || processPartial {
		both.Processes = &processResult
	}
	return both, nil
}

func (s *NetworkService) ListConnections(ctx context.Context) (domain.Result[[]domain.Connection], error) {
	if err := ctx.Err(); err != nil {
		return domain.Result[[]domain.Connection]{}, err
	}

	connections, err := s.network.ListConnections(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Result[[]domain.Connection]{}, ctxErr
	}
	if isContextError(err) {
		return domain.Result[[]domain.Connection]{}, err
	}
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		return domain.Result[[]domain.Connection]{}, err
	}
	complete, warnings := networkResultStatus(err)

	return domain.Result[[]domain.Connection]{
		Data:        connections,
		CollectedAt: s.now().UTC(),
		Source:      s.source,
		Complete:    complete,
		Warnings:    warnings,
	}, nil
}

func FilterPorts(items []domain.Port, filter PortFilter) []domain.Port {
	filtered := make([]domain.Port, 0, len(items))
	filterProtocol := filter.Protocol != "" && !strings.EqualFold(filter.Protocol, "all")
	for _, item := range items {
		if filterProtocol && !strings.EqualFold(item.Protocol, filter.Protocol) {
			continue
		}
		if filter.Port != nil && item.LocalPort != *filter.Port {
			continue
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// readProcessesForPortNames reads the process rows a port table needs to
// name and group its owners, by the cheapest path the source offers.
func readProcessesForPortNames(ctx context.Context, processes ProcessLister) (domain.Result[[]domain.Process], error) {
	if summarizer, ok := processes.(processSummarizer); ok {
		return summarizer.ListProcessSummaries(ctx)
	}
	return processes.ListProcesses(ctx)
}

func networkResultStatus(err error) (bool, []string) {
	if errors.Is(err, domain.ErrPartialResult) {
		return false, []string{err.Error()}
	}
	return true, nil
}

func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
