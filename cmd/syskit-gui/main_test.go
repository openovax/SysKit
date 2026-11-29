package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"testing"

	"github.com/openovax/syskit/internal/desktopui"
)

func TestBuildVersionPrefersTheVersionThatWasLinked(t *testing.T) {
	// A package links mygo.json's version through MyGo rather than through
	// -X main.version, and a plain build links neither: the window must
	// report 0.1.0 rather than "dev" in the first case, and "dev" only in
	// the second.
	tests := []struct {
		linked, packaged, want string
	}{
		{linked: "1.2.3", packaged: "0.1.0", want: "1.2.3"},
		{linked: "", packaged: "0.1.0", want: "0.1.0"},
		{linked: "", packaged: "", want: "dev"},
	}
	for _, tt := range tests {
		if got := buildVersion(tt.linked, tt.packaged); got != tt.want {
			t.Errorf("buildVersion(%q, %q) = %q, want %q", tt.linked, tt.packaged, got, tt.want)
		}
	}
}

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

func TestAQuitIsNotTakenForTheCloseButton(t *testing.T) {
	// The close button hides the window to the tray when there is one. A
	// quit closes the window too, and preventing that close cancels the
	// quit: the tray's Quit, Cmd-Q and SIGTERM all left the app running.
	if hidesOnClose(false, false) {
		t.Error("a window with no tray hides instead of closing")
	}
	if !hidesOnClose(true, false) {
		t.Error("the close button did not hide to the tray")
	}
	if hidesOnClose(true, true) {
		t.Error("a quit's own close is taken for the close button")
	}
}
