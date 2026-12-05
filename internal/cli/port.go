package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
	"github.com/openovax/syskit/internal/service"
)

func newPortCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "port [number]",
		Short: "Inspect listening ports",
		Long:  "List the ports this machine holds open, or, given a number, only the entries bound to that local port.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			filter := service.PortFilter{Protocol: "all"}
			// Naming one port asks a yes/no question; listing everything
			// with a port filter asks for a table that may be empty.
			required := false
			if len(args) == 1 {
				port, err := parsePortNumber(args[0])
				if err != nil {
					return err
				}
				filter.Port = &port
				required = true
			}
			return listPorts(command, container, options, filter, nil, required)
		},
	}
	command.AddCommand(newPortListCommand(container, options))
	return command
}

func newPortListCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "list",
		Short: "List listening ports",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			protocol, err := command.Flags().GetString("protocol")
			if err != nil {
				return err
			}
			protocol = strings.ToLower(protocol)
			switch protocol {
			case "all", "tcp", "udp":
			default:
				return fmt.Errorf("invalid protocol %q: must be all, tcp, or udp", protocol)
			}

			// Read the port as text and parse it here, so the flag and the
			// positional argument share decimal parsing. As a uint flag,
			// cobra parsed it with base 0: --port 010 meant 8 while `port 010`
			// meant 10, and 0x1f90 meant 8080 only through the flag.
			portText, err := command.Flags().GetString("port")
			if err != nil {
				return err
			}
			filter := service.PortFilter{Protocol: protocol}
			if command.Flags().Changed("port") {
				port, err := parsePortNumber(portText)
				if err != nil {
					return err
				}
				filter.Port = &port
			}
			query, err := command.Flags().GetString("search")
			if err != nil {
				return err
			}
			return listPorts(command, container, options, filter, &query, false)
		},
	}
	command.Flags().String("protocol", "all", "protocol filter: all, tcp, or udp")
	command.Flags().String("port", "", "local port filter")
	command.Flags().String("search", "", "keep entries whose address, state, process or PID contains this text")
	return command
}

func listPorts(command *cobra.Command, container *app.Container, options *globalOptions, filter service.PortFilter, query *string, required bool) error {
	ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
	defer cancel()
	result, err := container.Network.ListPorts(ctx)
	if err != nil {
		return newCollectionError(err)
	}
	result.Data = service.FilterPorts(result.Data, filter)
	if query != nil {
		result.Data = service.FilterPortsByQuery(result.Data, service.ParseQuery(*query))
	}
	// An empty answer to "who holds port 8080" is worth saying out loud:
	// headers alone read as a broken table, and a zero exit would tell a
	// script the port was found.
	if required && len(result.Data) == 0 && filter.Port != nil {
		// An incomplete scan that returns nothing has not answered the
		// question: some sockets could not be read, so the empty table may
		// hide the very listener being asked about. That is a failed
		// collection (exit 6), not a "nobody holds it" answer (exit 5).
		if !result.Complete {
			return newCollectionError(fmt.Errorf("port %d: listening sockets could not all be read, so the empty answer is not conclusive", *filter.Port))
		}
		return fmt.Errorf("%w %d", errNoListener, *filter.Port)
	}
	return writeList(command, result, renderPortList, export.Spec[domain.Port]{Columns: portColumns})
}

func parsePortNumber(value string) (uint32, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid port %q: must be a number between 0 and 65535", value)
	}
	return uint32(port), nil
}

func renderPortList(w io.Writer, ports []domain.Port) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "PROTOCOL\tLOCAL ENDPOINT\tPID\tPROCESS\tSTATE"); err != nil {
		return err
	}
	for _, port := range ports {
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%d\t%s\t%s\n",
			port.Protocol, formatEndpoint(port.LocalAddr, port.LocalPort), port.PID, port.Process, port.State); err != nil {
			return err
		}
	}
	return writer.Flush()
}
