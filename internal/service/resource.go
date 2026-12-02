package service

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

func resourceSource() string {
	switch runtime.GOOS {
	case "linux":
		return "linux-procfs"
	case "darwin":
		return "darwin-libproc"
	case "windows":
		return "windows-nt"
	default:
		return runtime.GOOS
	}
}

func resourceStatus(err error) (bool, []string) {
	if errors.Is(err, domain.ErrPartialResult) {
		return false, []string{err.Error()}
	}
	return true, nil
}

func resolveProcessNames(ctx context.Context, service *ProcessService, pids []int32) (map[int32]string, []string, bool, error) {
	names := make(map[int32]string)
	var warnings []string
	complete := true

	for _, pid := range uniqueSortedPIDs(pids) {
		if err := ctx.Err(); err != nil {
			return nil, nil, false, err
		}
		result, err := service.GetProcess(ctx, pid)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, false, ctxErr
		}
		if isContextError(err) {
			return nil, nil, false, err
		}
		if err != nil {
			complete = false
			warnings = append(warnings, fmt.Sprintf("PID %d: process name unavailable: %v", pid, err))
			continue
		}
		if !result.Complete {
			complete = false
			warnings = append(warnings, result.Warnings...)
		}
		if result.Data == nil {
			complete = false
			reason := domain.ErrProcessNotFound.Error()
			if len(result.Warnings) > 0 {
				reason = strings.Join(result.Warnings, "; ")
			}
			warnings = append(warnings, fmt.Sprintf("PID %d: process name unavailable: %s", pid, reason))
			continue
		}
		if strings.TrimSpace(result.Data.Name) == "" {
			complete = false
			warnings = append(warnings, fmt.Sprintf("PID %d: process name is empty", pid))
			continue
		}
		names[pid] = result.Data.Name
	}
	return names, warnings, complete, nil
}

func uniqueSortedPIDs(pids []int32) []int32 {
	seen := make(map[int32]struct{}, len(pids))
	unique := make([]int32, 0, len(pids))
	for _, pid := range pids {
		if _, ok := seen[pid]; ok {
			continue
		}
		seen[pid] = struct{}{}
		unique = append(unique, pid)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	return unique
}

func sortFileOwners(ctx context.Context, owners []domain.FileOwner) error {
	var sortErr error
	sort.Slice(owners, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if sortErr = ctx.Err(); sortErr != nil {
			return false
		}
		if owners[i].PID != owners[j].PID {
			return owners[i].PID < owners[j].PID
		}
		if owners[i].Path != owners[j].Path {
			return owners[i].Path < owners[j].Path
		}
		return compareIDs(owners[i].FD, owners[j].FD) < 0
	})
	return sortErr
}

// compareIDs orders identifiers by number when both are numbers, so that
// FD 9 comes before FD 10; a value that is not a number keeps text order.
func compareIDs(a, b string) int {
	left, leftErr := strconv.Atoi(a)
	right, rightErr := strconv.Atoi(b)
	if leftErr == nil && rightErr == nil {
		switch {
		case left < right:
			return -1
		case left > right:
			return 1
		}
		return 0
	}
	return strings.Compare(a, b)
}

func sortHandles(ctx context.Context, handles []domain.Handle) error {
	var sortErr error
	sort.Slice(handles, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if sortErr = ctx.Err(); sortErr != nil {
			return false
		}
		if handles[i].PID != handles[j].PID {
			return handles[i].PID < handles[j].PID
		}
		if handles[i].HandleID != handles[j].HandleID {
			return compareIDs(handles[i].HandleID, handles[j].HandleID) < 0
		}
		if handles[i].Type != handles[j].Type {
			return handles[i].Type < handles[j].Type
		}
		return handles[i].Name < handles[j].Name
	})
	return sortErr
}
