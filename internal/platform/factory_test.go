package platform

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/common"
)

func TestNewSystemAssemblesAllCapabilities(t *testing.T) {
	capabilities, ok := NewSystem().(system)
	if !ok {
		t.Fatalf("NewSystem returned %T, want system", NewSystem())
	}
	process, err := capabilities.GetProcess(context.Background(), int32(os.Getpid()))
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("GetProcess error = %v", err)
	}
	if process == nil || process.PID != int32(os.Getpid()) {
		t.Fatalf("process = %#v", process)
	}
	if _, ok := capabilities.FileProvider.(common.UnsupportedFiles); ok {
		t.Fatal("FileProvider is still the unsupported implementation")
	}
	if _, ok := capabilities.HandleProvider.(common.UnsupportedHandles); ok {
		t.Fatal("HandleProvider is still the unsupported implementation")
	}
	if any(capabilities.FileProvider) != any(capabilities.HandleProvider) {
		t.Fatal("FileProvider and HandleProvider must share one stateless instance")
	}

	ctx := context.Background()
	if _, err := capabilities.FindProcessFiles(ctx, 0); errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("FindProcessFiles(PID 0) error = %v, want a non-unsupported capability", err)
	}
	if _, err := capabilities.ListProcessHandles(ctx, 0); errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("ListProcessHandles(PID 0) error = %v, want a non-unsupported capability", err)
	}
}

func TestTheSystemAnswersTheTableRead(t *testing.T) {
	capabilities, ok := NewSystem().(system)
	if !ok {
		t.Fatalf("NewSystem returned %T, want system", NewSystem())
	}
	rows, err := capabilities.ListProcessTable(context.Background())
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("ListProcessTable error = %v", err)
	}
	for _, row := range rows {
		if row.PID == int32(os.Getpid()) {
			return
		}
	}
	t.Fatalf("the table read is missing PID %d among %d rows", os.Getpid(), len(rows))
}

func TestFactoryHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewSystem().ListPorts(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
