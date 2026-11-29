package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/openovax/syskit/internal/cli"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cli.Execute(ctx, version); err != nil {
		fmt.Fprintln(os.Stderr, "syskit:", err)
		os.Exit(exitCode(err))
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	return cli.ExitCode(err)
}
