package cli

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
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
				return newCollectionError(err)
			}
			return writeResult(command, result, renderOverview)
		},
	}
}

func renderOverview(w io.Writer, overview domain.Overview) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	type field struct{ name, value string }
	rows := []field{
		{"Platform", fmt.Sprintf("%s/%s", overview.Platform, overview.Arch)},
		{"Go runtime", runtime.Version()},
		{"Processes", fmt.Sprintf("%d", overview.Processes)},
		// The port list carries listening sockets only, so every TCP port
		// counted here is a listener and no separate count is shown.
		{"TCP ports", fmt.Sprintf("%d", overview.TCPPorts)},
		{"UDP ports", fmt.Sprintf("%d", overview.UDPPorts)},
		{"TCP connections", fmt.Sprintf("%d", overview.TCPConnections)},
		{"UDP connections", fmt.Sprintf("%d", overview.UDPConnections)},
	}
	if network := overview.Network; network.Measured {
		// The command reads the counters once, so it reports the totals a
		// person can trust rather than a rate that has no previous sample.
		rows = append(rows,
			field{"Network received", fmt.Sprintf("%d bytes since boot", network.RecvBytes)},
			field{"Network sent", fmt.Sprintf("%d bytes since boot", network.SendBytes)},
		)
	}
	rows = append(rows, field{"Collected at", overview.CollectedAt.Format(time.RFC3339)})

	if _, err := fmt.Fprintln(writer, "FIELD\tVALUE"); err != nil {
		return err
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(writer, "%s\t%s\n", row.name, row.value); err != nil {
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
	if len(overview.TopDiskApps) > 0 {
		if _, err := fmt.Fprintln(writer, "\nAPP\tPROCESSES\tREAD_BYTES\tWRITE_BYTES"); err != nil {
			return err
		}
		for _, app := range overview.TopDiskApps {
			if _, err := fmt.Fprintf(writer, "%s\t%d\t%d\t%d\n",
				app.Name, app.Processes, app.ReadBytes, app.WriteBytes); err != nil {
				return err
			}
		}
	}
	if len(overview.TopNetworkApps) > 0 {
		if _, err := fmt.Fprintln(writer, "\nAPP\tPROCESSES\tRECV_BYTES\tSEND_BYTES"); err != nil {
			return err
		}
		for _, app := range overview.TopNetworkApps {
			if _, err := fmt.Fprintf(writer, "%s\t%d\t%d\t%d\n",
				app.Name, app.Processes, app.RecvBytes, app.SendBytes); err != nil {
				return err
			}
		}
	}
	return writer.Flush()
}
