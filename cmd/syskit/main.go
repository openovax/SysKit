package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/openovax/syskit/internal/cli"
)

// version is set at build time with -ldflags "-X main.version=...". A plain
// go build or go install leaves it empty, and buildVersion then falls back
// to the module version Go stamps into the binary.
var version = ""

func main() {
	// SIGTERM is how a service manager stops a command; it is a cancellation,
	// not a crash, and must produce the same "cancelled" status as Ctrl-C.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli.Execute(ctx, buildVersion(version)); err != nil {
		fmt.Fprintln(os.Stderr, "syskit:", err)
		os.Exit(exitCode(err))
	}
}

// buildVersion reports the version linked at build time, else the module
// version Go embeds (go install example.com/cmd@v1.2.3), else "dev".
func buildVersion(linked string) string {
	if linked != "" {
		return linked
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if stamped := info.Main.Version; stamped != "" && stamped != "(devel)" {
			return stamped
		}
	}
	return "dev"
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	return cli.ExitCode(err)
}
