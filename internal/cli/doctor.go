package cli

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
)

func newDoctorCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check what this build and these privileges allow",
		Long: "Probe the platform and each read capability, read-only, and report what is available, " +
			"partial or denied. Nothing is killed, closed or written.",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			report, err := container.Doctor.Doctor(ctx)
			if err != nil {
				return err
			}
			return writeDoctorReport(command, report)
		},
	}
}

func writeDoctorReport(command *cobra.Command, report domain.DoctorReport) error {
	format, err := outputFormatOf(command)
	if err != nil {
		return err
	}
	if format == formatCSV {
		return fmt.Errorf("--csv is not available for this command")
	}
	out := command.OutOrStdout()
	if format == formatJSON {
		return writeJSON(out, report)
	}
	return renderDoctorReport(out, report)
}

func renderDoctorReport(w io.Writer, report domain.DoctorReport) error {
	if _, err := fmt.Fprintln(w, "SysKit environment check"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	header := []struct{ field, value string }{
		{"Platform", fmt.Sprintf("%s/%s", report.Platform, report.Arch)},
		{"Executable", report.Executable},
		{"Elevated", yesNo(report.Elevated)},
	}
	if _, err := fmt.Fprintln(writer, "FIELD\tVALUE"); err != nil {
		return err
	}
	for _, row := range header {
		if _, err := fmt.Fprintf(writer, "%s\t%s\n", row.field, row.value); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(writer, "\nCAPABILITY\tSTATUS\tDETAIL"); err != nil {
		return err
	}
	needsElevation := false
	for _, check := range report.Checks {
		if check.Status == domain.CapabilityPartial || check.Status == domain.CapabilityDenied {
			needsElevation = true
		}
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\n", check.Name, check.Status, check.Detail); err != nil {
			return err
		}
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	if needsElevation {
		_, err := fmt.Fprintln(w, "\nSome information may require elevated privileges. SysKit does not elevate itself.")
		return err
	}
	return nil
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
