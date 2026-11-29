package cli

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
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

// group is a command whose children do the work. Run with no argument it
// prints its help; run with a word that names no child it reports that,
// rather than answering a typo with a successful help page that a script
// reads as the command having run.
func group(use, short string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return command.Help()
		},
	}
}
