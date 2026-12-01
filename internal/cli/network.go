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
	"github.com/openovax/syskit/internal/service"
)

func newNetworkCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := group("network", "Inspect network connections")
	command.AddCommand(newNetworkConnectionsCommand(container, options))
	return command
}

func newNetworkConnectionsCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "connections",
		Short: "List established and closing connections",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			query, err := command.Flags().GetString("search")
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Network.ListConnections(ctx)
			if err != nil {
				return newCollectionError(err)
			}
			result.Data = service.FilterConnections(result.Data, service.ParseQuery(query))
			return writeList(command, result, renderConnectionList, export.Spec[domain.Connection]{Columns: connectionColumns})
		},
	}
	command.Flags().String("search", "", "keep connections whose address, state or PID contains this text")
	return command
}

func renderConnectionList(w io.Writer, connections []domain.Connection) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "PROTOCOL\tLOCAL ENDPOINT\tREMOTE ENDPOINT\tPID\tSTATE"); err != nil {
		return err
	}
	for _, connection := range connections {
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\t%d\t%s\n",
			connection.Protocol,
			formatEndpoint(connection.LocalAddr, connection.LocalPort),
			formatEndpoint(connection.RemoteAddr, connection.RemotePort),
			connection.PID, connection.State); err != nil {
			return err
		}
	}
	return writer.Flush()
}
