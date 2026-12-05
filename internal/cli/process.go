package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
	"github.com/openovax/syskit/internal/service"
)

func newProcessCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := group("process", "Inspect processes")
	command.AddCommand(
		newProcessListCommand(container, options),
		newProcessInfoCommand(container, options),
		newProcessSearchCommand(container, options),
	)
	return command
}

func newProcessListCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List processes",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			query, err := command.Flags().GetString("name")
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Processes.ListProcesses(ctx)
			if err != nil {
				return newCollectionError(err)
			}
			parsed := service.ParseQuery(query)
			result.Data = withoutOwnProcess(service.FilterProcesses(result.Data, parsed), parsed)
			return writeList(command, result, renderProcessList, export.Spec[domain.Process]{Columns: processColumns})
		},
	}
	command.Flags().String("name", "", "keep processes whose name, user, executable, command line or PID contains this text")
	return command
}

// newProcessSearchCommand is the search box of the desktop app, for a
// terminal: the same matching, over the same fields.
func newProcessSearchCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "search <text>",
		Short: "Find processes by name, user, executable, command line or PID",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Processes.ListProcesses(ctx)
			if err != nil {
				return newCollectionError(err)
			}
			parsed := service.ParseQuery(args[0])
			result.Data = withoutOwnProcess(service.FilterProcesses(result.Data, parsed), parsed)
			return writeList(command, result, renderProcessList, export.Spec[domain.Process]{Columns: processColumns})
		},
	}
}

func newProcessInfoCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "info <pid>",
		Short:   "Show process details",
		Args:    cobra.ExactArgs(1),
		PreRunE: rejectCSV,
		RunE: func(command *cobra.Command, args []string) error {
			value, err := strconv.ParseInt(args[0], 10, 32)
			if err != nil || value <= 0 {
				return fmt.Errorf("invalid PID %q: must be a positive int32", args[0])
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Processes.GetProcess(ctx, int32(value))
			if err != nil {
				return newCollectionError(err)
			}
			return writeResult(command, result, renderProcessInfo)
		},
	}
}

// withoutOwnProcess drops this invocation when a text filter is in use.
// The command's own command line contains the text being searched for, so
// it would always match and appear as the first hit, which reads as a
// result rather than as the tool looking at itself.
func withoutOwnProcess(processes []domain.Process, query service.Query) []domain.Process {
	if query.Empty() {
		return processes
	}
	own := int32(os.Getpid())
	return slices.DeleteFunc(processes, func(process domain.Process) bool {
		return process.PID == own
	})
}

func renderProcessList(w io.Writer, processes []domain.Process) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "PID\tPPID\tNAME\tCPU%\tRSS_BYTES\tMEMORY%\tUSERNAME\tSTATUS"); err != nil {
		return err
	}
	for _, process := range processes {
		cpu := metricCell(process.MetricsUnknown, fmt.Sprintf("%.2f", process.CPUPercent))
		rss := metricCell(process.MetricsUnknown, strconv.FormatUint(process.MemoryRSS, 10))
		memory := metricCell(process.MetricsUnknown, fmt.Sprintf("%.2f", process.MemoryPercent))
		if _, err := fmt.Fprintf(writer, "%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			process.PID, process.PPID, process.Name, cpu, rss,
			memory, process.Username, process.Status); err != nil {
			return err
		}
	}
	return writer.Flush()
}

// metricCell keeps a counter the platform withheld out of the number
// columns: a person reading 0 would act on a measurement that was never
// taken.
func metricCell(unknown bool, value string) string {
	if unknown {
		return "unknown"
	}
	return value
}

func renderProcessInfo(w io.Writer, process *domain.Process) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "FIELD\tVALUE"); err != nil {
		return err
	}
	if process == nil {
		return writer.Flush()
	}
	cpu := metricCell(process.MetricsUnknown, fmt.Sprintf("%.2f", process.CPUPercent))
	rss := metricCell(process.MetricsUnknown, strconv.FormatUint(process.MemoryRSS, 10))
	memory := metricCell(process.MetricsUnknown, fmt.Sprintf("%.2f", process.MemoryPercent))
	threads := metricCell(process.MetricsUnknown, strconv.FormatInt(int64(process.Threads), 10))
	cpuTime := metricCell(process.MetricsUnknown, fmt.Sprintf("%.2f", process.CPUTimeSeconds))
	// A platform that withheld the start time leaves the zero time, which
	// would otherwise print as year 1: "unknown" says the same thing without
	// pretending it is a date.
	startTime := "unknown"
	if !process.StartTime.IsZero() {
		startTime = process.StartTime.Format(time.RFC3339)
	}
	if _, err := fmt.Fprintf(writer,
		"PID\t%d\nPPID\t%d\nName\t%s\nExecutable\t%s\nCmdline\t%s\nUsername\t%s\nCPU%%\t%s\nRSS bytes\t%s\nMemory%%\t%s\nThreads\t%s\nStart time\t%s\nStatus\t%s\nCPU time seconds\t%s\n",
		process.PID, process.PPID, process.Name, process.Executable, process.Cmdline, process.Username,
		cpu, rss, memory, threads,
		startTime, process.Status, cpuTime); err != nil {
		return err
	}
	return writer.Flush()
}
