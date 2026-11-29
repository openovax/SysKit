package cli

import (
	"fmt"
	"runtime"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

type versionInfo struct {
	Version string `json:"version"`
	Go      string `json:"go"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

func newVersionCommand(version string, options *globalOptions) *cobra.Command {
	if version == "" {
		version = "dev"
	}
	return &cobra.Command{
		Use:   "version",
		Short: "Show version information",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			info := versionInfo{
				Version: version,
				Go:      runtime.Version(),
				OS:      runtime.GOOS,
				Arch:    runtime.GOARCH,
			}
			format, err := outputFormatOf(command)
			if err != nil {
				return err
			}
			if format == formatCSV {
				return fmt.Errorf("--csv is not available for this command")
			}
			if format == formatJSON {
				return writeJSON(command.OutOrStdout(), info)
			}
			writer := tabwriter.NewWriter(command.OutOrStdout(), 0, 4, 2, ' ', 0)
			if _, err := fmt.Fprintln(writer, "VERSION\tGO\tOS\tARCH"); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n", info.Version, info.Go, info.OS, info.Arch); err != nil {
				return err
			}
			return writer.Flush()
		},
	}
}
