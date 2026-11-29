package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"syskit/internal/app"
)

type Options struct {
	Version string
	Timeout time.Duration
}

type globalOptions struct {
	json    bool
	csv     bool
	timeout time.Duration
}

func NewRootCommand(container *app.Container, options Options) *cobra.Command {
	timeout := options.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	global := &globalOptions{timeout: timeout}
	command := &cobra.Command{
		Use:           "syskit",
		Short:         "Inspect processes, ports, files, and handles",
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			if global.timeout <= 0 {
				return fmt.Errorf("timeout must be greater than zero")
			}
			if global.json && global.csv {
				return fmt.Errorf("choose one output format: --json or --csv")
			}
			return nil
		},
	}
	command.PersistentFlags().BoolVar(&global.json, "json", false, "output JSON")
	command.PersistentFlags().BoolVar(&global.csv, "csv", false, "output CSV")
	command.PersistentFlags().DurationVar(&global.timeout, "timeout", timeout, "collection timeout")
	command.AddCommand(
		newVersionCommand(options.Version, global),
		newOverviewCommand(container, global),
		newProcessCommand(container, global),
		newPortCommand(container, global),
		newNetworkCommand(container, global),
		newFileCommand(container, global),
		newHandleCommand(container, global),
		newDoctorCommand(container, global),
	)
	return command
}

func Execute(ctx context.Context, version string) error {
	command := NewRootCommand(app.NewContainer(), Options{Version: version})
	command.SetArgs(os.Args[1:])
	return command.ExecuteContext(ctx)
}
