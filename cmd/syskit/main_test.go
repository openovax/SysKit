package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestBuildVersionPrefersTheLinkedStampAndFallsBackToDev(t *testing.T) {
	if got := buildVersion("1.2.3"); got != "1.2.3" {
		t.Fatalf("buildVersion(%q) = %q, want the linked stamp", "1.2.3", got)
	}
	// A test binary carries no module version: ReadBuildInfo reports
	// "(devel)" or nothing, and both must degrade to "dev" rather than leak
	// a placeholder to `syskit version`.
	if got := buildVersion(""); got != "dev" {
		t.Fatalf("buildVersion(\"\") = %q, want dev when nothing is stamped", got)
	}
}

func TestExitCodeUsesCLIClassification(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "nil", want: 0},
		{name: "permission", err: fmt.Errorf("wrapped: %w", domain.ErrPermissionDenied), want: 2},
		{name: "deadline", err: context.DeadlineExceeded, want: 4},
		{name: "other", err: errors.New("bad flag"), want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitCode(tt.err); got != tt.want {
				t.Fatalf("exitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}
