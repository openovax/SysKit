package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/openovax/syskit/internal/app"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
)

func newFileCommand(container *app.Container, options *globalOptions) *cobra.Command {
	command := group("file", "Inspect files and their owners")
	command.AddCommand(newFileOwnersCommand(container, options), newFileListCommand(container, options))
	return command
}

func newFileOwnersCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "owners <path>",
		Short: "Find processes that own a file",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			// Validate and scan the same value: validating the trimmed path
			// while scanning the raw one let `owners " /etc/hosts"` pass the
			// check and then find nothing, because " /etc/hosts" is not the
			// path any process holds.
			path := strings.TrimSpace(args[0])
			if err := validateResourcePath(path); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Files.FindOwners(ctx, path)
			if err != nil {
				return newCollectionError(err)
			}
			return writeList(command, result, renderFileList, export.Spec[domain.FileOwner]{Columns: fileColumns})
		},
	}
}

func newFileListCommand(container *app.Container, options *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "list <pid>",
		Short: "List files opened by a process",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			pid, err := parseResourcePID(args[0])
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), options.timeout)
			defer cancel()
			result, err := container.Files.ListProcessFiles(ctx, pid)
			if err != nil {
				return newCollectionError(err)
			}
			return writeList(command, result, renderFileList, export.Spec[domain.FileOwner]{Columns: fileColumns})
		},
	}
}

// validateResourcePath checks a path once, at the edge, before a scan runs.
// Without it a mistyped path scans the whole machine, finds nothing, and
// prints a table whose emptiness reads as "nobody holds this file" rather
// than "this path does not exist".
func validateResourcePath(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("invalid path: must not be blank")
	}
	if _, err := os.Stat(trimmed); err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return fmt.Errorf("path does not exist: %s", trimmed)
		case errors.Is(err, os.ErrPermission):
			return fmt.Errorf("%w: stat %s: %v", domain.ErrPermissionDenied, trimmed, err)
		default:
			return fmt.Errorf("stat %s: %w", trimmed, err)
		}
	}
	return nil
}

func parseResourcePID(value string) (int32, error) {
	pid, err := strconv.ParseInt(value, 10, 32)
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid PID %q: must be a positive int32", value)
	}
	return int32(pid), nil
}

func renderFileList(w io.Writer, files []domain.FileOwner) error {
	writer := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, "PID\tPROCESS\tPATH\tFD\tACCESS"); err != nil {
		return err
	}
	for _, file := range files {
		if _, err := fmt.Fprintf(writer, "%d\t%s\t%s\t%s\t%s\n",
			file.PID, file.Process, file.Path, file.FD, file.Access); err != nil {
			return err
		}
	}
	return writer.Flush()
}
