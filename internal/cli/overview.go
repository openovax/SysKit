package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"syskit/internal/app"
	"syskit/internal/domain"
)

func newOverviewCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "overview",
		Short: "Summarize the machine: processes, ports and connections",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Overview.Overview(ctx)
			if err != nil {
				return err
			}
			return writeResult(command, result, renderOverview)
		},
	}
}

func renderOverview(w io.Writer, overview domain.Overview) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	rows := []struct{ field, value string }{
		{"Platform", fmt.Sprintf("%s/%s", overview.Platform, overview.Arch)},
		{"Go runtime", runtime.Version()},
		{"Processes", fmt.Sprintf("%d", overview.Processes)},
		{"TCP ports", fmt.Sprintf("%d (listening %d)", overview.TCPPorts, overview.ListeningPorts)},
		{"UDP ports", fmt.Sprintf("%d", overview.UDPPorts)},
		{"TCP connections", fmt.Sprintf("%d", overview.TCPConnections)},
		{"UDP connections", fmt.Sprintf("%d", overview.UDPConnections)},
		{"Collected at", overview.CollectedAt.Format(time.RFC3339)},
	}
	if _, err := fmt.Fprintln(writer, "FIELD\tVALUE"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(writer, "%s\t%s\n", row.field, row.value); err != nil {
			return err
		}
	}
	if len(overview.TopMemoryProcesses) > 0 {
		if _, err := fmt.Fprintln(writer, "\nPID\tNAME\tRSS_BYTES\tMEMORY%"); err != nil {
			return err
		}
		for _, process := range overview.TopMemoryProcesses {
			if _, err := fmt.Fprintf(writer, "%d\t%s\t%d\t%.2f\n",
				process.PID, process.Name, process.MemoryRSS, process.MemoryPercent); err != nil {
				return err
			}
		}
	}
	return writer.Flush()
}
