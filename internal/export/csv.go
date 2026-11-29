// Package export renders collected data for files and pipes: CSV for
// spreadsheets, and the shared column definitions the CLI and the desktop
// export both use so that a column means the same thing everywhere.
package export

import (
	"encoding/csv"
	"fmt"
	"io"
)

// Column is one column of a CSV export: its header, and how to read the
// cell of a row. Cells are written verbatim, so that a path or a command
// line can be pasted back; a spreadsheet may read a leading '=' as a
// formula, which matters only when the source of a name is untrusted.
type Column[T any] struct {
	Header string
	Value  func(T) string
}

// Spec is a whole export of rows of T.
type Spec[T any] struct {
	Columns []Column[T]
}

// Headers returns the column headers, in order.
func (s Spec[T]) Headers() []string {
	headers := make([]string, len(s.Columns))
	for i, column := range s.Columns {
		headers[i] = column.Header
	}
	return headers
}

// Row renders one row, in column order.
func (s Spec[T]) Row(item T) []string {
	cells := make([]string, len(s.Columns))
	for i, column := range s.Columns {
		if column.Value == nil {
			continue
		}
		cells[i] = column.Value(item)
	}
	return cells
}

// WriteCSV writes the spec's header and one record per row. A row whose
// cells the writer refuses stops the export and returns the error: a
// partial file that looks complete would be worse than none.
func WriteCSV[T any](w io.Writer, spec Spec[T], rows []T) error {
	if len(spec.Columns) == 0 {
		return fmt.Errorf("export: no columns")
	}
	writer := csv.NewWriter(w)
	if err := writer.Write(spec.Headers()); err != nil {
		return err
	}
	for _, item := range rows {
		if err := writer.Write(spec.Row(item)); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}
