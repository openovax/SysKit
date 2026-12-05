package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
)

// outputFormat is how a command prints its result. The default is a table
// for people; the other two are for scripts and spreadsheets.
type outputFormat int

const (
	formatTable outputFormat = iota
	formatJSON
	formatCSV
)

// outputFormatOf reads the persistent output flags. Asking for two formats
// at once is an error rather than a silent choice between them.
func outputFormatOf(command *cobra.Command) (outputFormat, error) {
	jsonOutput, err := boolFlag(command, "json")
	if err != nil {
		return formatTable, err
	}
	csvOutput, err := boolFlag(command, "csv")
	if err != nil {
		return formatTable, err
	}
	switch {
	case jsonOutput && csvOutput:
		return formatTable, fmt.Errorf("choose one output format: --json or --csv")
	case jsonOutput:
		return formatJSON, nil
	case csvOutput:
		return formatCSV, nil
	default:
		return formatTable, nil
	}
}

// boolFlag reads a flag the command may not have, as a command built by a
// test without the root's persistent flags does: an absent format flag
// means that format was not asked for.
func boolFlag(command *cobra.Command, name string) (bool, error) {
	if command.Flags().Lookup(name) == nil {
		return false, nil
	}
	return command.Flags().GetBool(name)
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func writeWarnings(w io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}

func writeWarningsChecked(w io.Writer, warnings []string) error {
	for _, warning := range warnings {
		if _, err := fmt.Fprintf(w, "warning: %s\n", warning); err != nil {
			return err
		}
	}
	return nil
}

// rejectCSV refuses --csv for a single-item command before the collection
// runs. Checking only in writeResult meant the command scanned the machine,
// refused the answer, and threw it away.
func rejectCSV(command *cobra.Command, _ []string) error {
	format, err := outputFormatOf(command)
	if err != nil {
		return err
	}
	if format == formatCSV {
		return fmt.Errorf("--csv is not available for this command")
	}
	return nil
}

// writeResult prints a single item: JSON as it stands, otherwise the
// command's own table. A single item has no CSV form, because what a
// spreadsheet opens is a list.
func writeResult[T any](command *cobra.Command, result domain.Result[T], render func(io.Writer, T) error) error {
	format, err := outputFormatOf(command)
	if err != nil {
		return err
	}
	if format == formatCSV {
		return fmt.Errorf("--csv is not available for this command")
	}
	if format == formatJSON {
		err = writeJSON(command.OutOrStdout(), result)
	} else {
		err = render(command.OutOrStdout(), result.Data)
	}
	if err != nil {
		return err
	}
	return writeWarningsChecked(command.ErrOrStderr(), result.Warnings)
}

// writeList prints a list in the format asked for, with one shared column
// definition for CSV so that a header means the same in every command.
func writeList[T any](command *cobra.Command, result domain.Result[[]T], render func(io.Writer, []T) error, spec export.Spec[T]) error {
	format, err := outputFormatOf(command)
	if err != nil {
		return err
	}
	switch format {
	case formatJSON:
		err = writeJSON(command.OutOrStdout(), result)
	case formatCSV:
		if len(spec.Columns) == 0 {
			return fmt.Errorf("--csv is not available for this command")
		}
		err = export.WriteCSV(command.OutOrStdout(), spec, result.Data)
	default:
		err = render(command.OutOrStdout(), result.Data)
	}
	if err != nil {
		return err
	}
	return writeWarningsChecked(command.ErrOrStderr(), result.Warnings)
}

func formatEndpoint(address string, port uint32) string {
	return net.JoinHostPort(address, strconv.FormatUint(uint64(port), 10))
}
