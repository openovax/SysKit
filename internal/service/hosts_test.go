package service

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/hostsfile"
)

// hostsFake is the read side the service needs.
type hostsFake struct {
	path string
	data []byte
	err  error
}

func (f *hostsFake) HostsPath() string { return f.path }

func (f *hostsFake) ReadHosts(context.Context) ([]byte, error) { return f.data, f.err }

func TestHostsLoadParsesAndMissingIsEmpty(t *testing.T) {
	data := []byte("127.0.0.1 localhost\n")
	service := NewHostsService(&hostsFake{path: `C:\hosts`, data: data})
	file, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !file.Exists || file.Path != `C:\hosts` || len(file.Lines) != 1 || file.Hash != hostsfile.Hash(data) {
		t.Fatalf("file = %+v", file)
	}

	missing := NewHostsService(&hostsFake{path: `C:\hosts`, err: os.ErrNotExist})
	file, err = missing.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if file.Exists || file.Path != `C:\hosts` || file.EOL == "" {
		t.Fatalf("missing file = %+v, want an empty document that a save creates", file)
	}
}

func TestHostsSaveWritesRenderedContentWithTheOriginalHash(t *testing.T) {
	original := []byte("127.0.0.1 localhost\n")
	var applied []byte
	var appliedHash string
	service := NewHostsServiceWith(&hostsFake{path: `C:\hosts`, data: original},
		func(_ context.Context, content []byte, expectHash string) error {
			applied = append([]byte(nil), content...)
			appliedHash = expectHash
			return nil
		})

	file, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	file.Lines[0].Entry.Names = []string{"localhost", "api.local"}
	file.Lines[0].Dirty = true
	if err := service.Save(context.Background(), file); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(applied), "localhost api.local") {
		t.Fatalf("applied = %q", applied)
	}
	if appliedHash != hostsfile.Hash(original) {
		t.Fatalf("hash = %q, want the hash of what was read", appliedHash)
	}

	// A document that would not parse is refused before the write.
	file.Lines[0].Entry.Address = "not-an-ip"
	before := len(applied)
	if err := service.Save(context.Background(), file); err == nil {
		t.Fatal("an invalid document was saved")
	}
	if len(applied) != before {
		t.Fatal("an invalid document reached the applier")
	}
}

func TestHostsSaveRawKeepsBOMAndValidates(t *testing.T) {
	var applied []byte
	service := NewHostsServiceWith(&hostsFake{path: `C:\hosts`, data: []byte("\ufeff127.0.0.1 localhost\n")},
		func(_ context.Context, content []byte, _ string) error {
			applied = append([]byte(nil), content...)
			return nil
		})
	file, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !file.BOM {
		t.Fatal("fixture lost its BOM")
	}
	if err := service.SaveRaw(context.Background(), file, "127.0.0.1 localhost\n10.0.0.5 db.dev\n"); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(applied, []byte("\ufeff")) {
		t.Fatalf("applied = %q, want the BOM put back", applied)
	}
	if !strings.Contains(string(applied), "10.0.0.5 db.dev") {
		t.Fatalf("applied = %q", applied)
	}
	// A line the parser does not understand is the person's text, kept as
	// typed rather than refused: raw mode exists for exactly that.
	applied = nil
	if err := service.SaveRaw(context.Background(), file, "nonsense\n"); err != nil {
		t.Fatalf("unknown line refused: %v", err)
	}
	if string(applied) != "\ufeffnonsense\n" {
		t.Fatalf("applied = %q, want the text with the BOM", applied)
	}
}

func TestHostsRawRoundTripKeepsProvenance(t *testing.T) {
	provider := &hostsFake{path: `C:\hosts`, data: []byte("127.0.0.1 localhost\n")}
	service := NewHostsServiceWith(provider, func(context.Context, []byte, string) error { return nil })
	file, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	parsed := service.ParseRaw(file, "127.0.0.1 localhost\n10.0.0.5 db.dev\n")
	if len(parsed.Lines) != 2 {
		t.Fatalf("%d lines after parse, want 2", len(parsed.Lines))
	}
	if parsed.Hash != file.Hash || parsed.Path != file.Path {
		t.Fatalf("provenance = %+v, want the original hash and path", parsed)
	}
	if got := service.RenderRaw(file); !strings.Contains(got, "127.0.0.1 localhost") {
		t.Fatalf("raw = %q", got)
	}
}
