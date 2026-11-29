package common

import (
	"context"
	"errors"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestUnsupportedCapabilitiesReturnStableError(t *testing.T) {
	if _, err := (UnsupportedFiles{}).FindFileOwners(context.Background(), "example"); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("FindFileOwners error = %v", err)
	}
	if _, err := (UnsupportedFiles{}).FindProcessFiles(context.Background(), 1); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("FindProcessFiles error = %v", err)
	}
	if _, err := (UnsupportedHandles{}).ListProcessHandles(context.Background(), 1); !errors.Is(err, domain.ErrUnsupported) {
		t.Fatalf("ListProcessHandles error = %v", err)
	}
}

func TestUnsupportedCapabilitiesHonorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (UnsupportedFiles{}).FindFileOwners(ctx, "example"); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
