package cli

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
)

func newHandleCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := group("handle", "Inspect process handles")
	command.AddCommand(newHandleListCommand(container, options))
	return command
}

func newHandleListCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list <pid>",
		Short: "List handles held by a process",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			pid, err := parseResourcePID(args[0])
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Handles.ListProcessHandles(ctx, pid)
			if err != nil {
				return newCollectionError(err)
			}
			return writeList(command, result, renderHandleList, export.Spec[domain.Handle]{Columns: handleColumns})
		},
	}
}

func renderHandleList(w io.Writer, handles []domain.Handle) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "PID\tPROCESS\tTYPE\tID\tNAME"); err != nil {
		return err
	}
	for _, handle := range handles {
		if _, err := fmt.Fprintf(writer, "%d\t%s\t%s\t%s\t%s\n",
			handle.PID, handle.Process, handle.Type, handle.HandleID, handle.Name); err != nil {
			return err
		}
	}
	return writer.Flush()
}
