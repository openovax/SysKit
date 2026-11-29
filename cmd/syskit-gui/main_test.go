package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"testing"

	"syskit/internal/desktopui"
)

func TestLaunchExitCodeTreatsHelpAsSuccess(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "help", err: flag.ErrHelp, want: 0},
		{name: "wrapped help", err: fmt.Errorf("launch: %w", flag.ErrHelp), want: 0},
		{name: "unknown flag", err: errors.New("flag provided but not defined: -nope"), want: 2},
		{name: "bad value", err: errors.New("invalid PID"), want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := launchExitCode(tt.err); got != tt.want {
				t.Fatalf("launchExitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestParseLaunchHelpIsTheHelpSentinel(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		t.Run(arg, func(t *testing.T) {
			_, err := desktopui.ParseLaunch([]string{arg}, io.Discard)
			if !errors.Is(err, flag.ErrHelp) {
				t.Fatalf("ParseLaunch(%q) error = %v, want flag.ErrHelp", arg, err)
			}
		})
	}
}
