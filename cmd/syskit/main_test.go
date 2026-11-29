package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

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
