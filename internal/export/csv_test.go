package export

import (
	"bytes"
	"encoding/csv"
	"errors"
	"strconv"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

type row struct {
	pid  int32
	name string
}

func testSpec() Spec[row] {
	return Spec[row]{Columns: []Column[row]{
		{Header: "PID", Value: func(r row) string { return strconv.FormatInt(int64(r.pid), 10) }},
		{Header: "NAME", Value: func(r row) string { return r.name }},
	}}
}

func TestWriteCSVWritesHeaderAndRows(t *testing.T) {
	var buf bytes.Buffer
	rows := []row{{pid: 1, name: "init"}, {pid: 22, name: "sshd"}}
	if err := WriteCSV(&buf, testSpec(), rows); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	want := "PID,NAME\n1,init\n22,sshd\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestWriteCSVEscapesSeparatorsQuotesAndNewlines(t *testing.T) {
	var buf bytes.Buffer
	name := `a,b"c` + "\n" + `d`
	if err := WriteCSV(&buf, testSpec(), []row{{pid: 7, name: name}}); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	records, err := csv.NewReader(bytes.NewReader(buf.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2: %q", len(records), buf.String())
	}
	if records[1][1] != name {
		t.Errorf("cell %q, want the original %q", records[1][1], name)
	}
}

func TestWriteCSVWritesHeaderWhenThereAreNoRows(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCSV(&buf, testSpec(), nil); err != nil {
		t.Fatalf("WriteCSV: %v", err)
	}
	if got, want := buf.String(), "PID,NAME\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWriteCSVWithoutColumnsFails(t *testing.T) {
	var buf bytes.Buffer
	err := WriteCSV(&buf, Spec[row]{}, []row{{pid: 1}})
	if err == nil {
		t.Fatal("WriteCSV with no columns: got nil error")
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %q for a spec without columns", buf.String())
	}
}

type failingWriter struct{ after int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.after <= 0 {
		return 0, errors.New("write refused")
	}
	w.after -= len(p)
	if w.after < 0 {
		return 0, errors.New("write refused")
	}
	return len(p), nil
}

func TestWriteCSVReportsWriterFailure(t *testing.T) {
	err := WriteCSV(&failingWriter{}, testSpec(), []row{{pid: 1, name: "init"}})
	if err == nil {
		t.Fatal("WriteCSV with a failing writer: got nil error")
	}
}

func TestSpecHeadersAndRowKeepColumnOrder(t *testing.T) {
	spec := testSpec()
	headers := spec.Headers()
	if len(headers) != 2 || headers[0] != "PID" || headers[1] != "NAME" {
		t.Errorf("headers %q, want [PID NAME]", headers)
	}
	cells := spec.Row(row{pid: 5, name: "x"})
	if len(cells) != 2 || cells[0] != "5" || cells[1] != "x" {
		t.Errorf("cells %q, want [5 x]", cells)
	}
}

func TestSpecRowToleratesMissingValueFunc(t *testing.T) {
	spec := Spec[row]{Columns: []Column[row]{{Header: "EMPTY"}, {Header: "NAME", Value: func(r row) string { return r.name }}}}
	cells := spec.Row(row{name: "x"})
	if len(cells) != 2 || cells[0] != "" || cells[1] != "x" {
		t.Errorf("cells %q, want [\"\" x]", cells)
	}
}

func TestProcessSpecLeavesWithheldMetricsBlank(t *testing.T) {
	spec := Processes()
	cells := spec.Row(domain.Process{PID: 1, Name: "launchd", MetricsUnknown: true})
	index := make(map[string]int, len(spec.Columns))
	for i, column := range spec.Columns {
		index[column.Header] = i
	}
	for _, header := range []string{"CPU_PERCENT", "MEMORY_RSS", "MEMORY_PERCENT", "THREADS"} {
		if cells[index[header]] != "" {
			t.Errorf("%s = %q, want blank for an unread counter", header, cells[index[header]])
		}
	}
	if cells[index["NAME"]] != "launchd" {
		t.Errorf("NAME = %q, want the readable field kept", cells[index["NAME"]])
	}
}
