package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"syskit/internal/app"
	"syskit/internal/domain"
	"syskit/internal/export"
	"syskit/internal/service"
)

func newPortCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := &cobra.Command{
		Use:   "port [number]",
		Short: "Inspect listening ports",
		Long:  "List the ports this machine holds open, or, given a number, only the entries bound to that local port.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			filter := service.PortFilter{Protocol: "all"}
			if len(args) == 1 {
				port, err := parsePortNumber(args[0])
				if err != nil {
					return err
				}
				filter.Port = &port
			}
			return listPorts(command, container, options, filter, nil)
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

			port, err := command.Flags().GetUint32("port")
			if err != nil {
				return err
			}
			if port > 65535 {
				return fmt.Errorf("invalid port %d: must be between 0 and 65535", port)
			}
			filter := service.PortFilter{Protocol: protocol}
			if command.Flags().Changed("port") {
				value := port
				filter.Port = &value
			}
			query, err := command.Flags().GetString("search")
			if err != nil {
				return err
			}
			return listPorts(command, container, options, filter, &query)
		},
	}
	command.Flags().String("protocol", "all", "protocol filter: all, tcp, or udp")
	command.Flags().Uint32("port", 0, "local port filter")
	command.Flags().String("search", "", "keep entries whose address, state, process or PID contains this text")
	return command
}

func listPorts(command *cobra.Command, container *app.Container, options *globalOptions, filter service.PortFilter, query *string) error {
	ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
	defer cancel()
	result, err := container.Network.ListPorts(ctx)
	if err != nil {
		return err
	}
	result.Data = service.FilterPorts(result.Data, filter)
	if query != nil {
		result.Data = service.FilterPortsByQuery(result.Data, service.ParseQuery(*query))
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
