package hostsfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

func TestParseClassifiesAndKeepsTheLines(t *testing.T) {
	input := "\ufeff# a comment\r\n127.0.0.1 localhost local # note\r\n# 10.0.0.5 db.dev\r\nnonsense line\r\n\r\n::1 ip6.local"
	parsed := Parse([]byte(input))
	if !parsed.BOM || parsed.EOL != "\r\n" {
		t.Fatalf("parsed head = %+v, want a BOM and CRLF endings", parsed)
	}
	if len(parsed.Lines) != 6 {
		t.Fatalf("%d lines, want 6", len(parsed.Lines))
	}
	wantKinds := []domain.HostsLineKind{
		domain.HostsLineComment, domain.HostsLineEntry, domain.HostsLineDisabled,
		domain.HostsLineOther, domain.HostsLineBlank, domain.HostsLineEntry,
	}
	for i, want := range wantKinds {
		if parsed.Lines[i].Kind != want {
			t.Errorf("line %d kind = %v, want %v", i, parsed.Lines[i].Kind, want)
		}
	}
	entry := parsed.Lines[1].Entry
	if entry.Address != "127.0.0.1" || !entry.Enabled || entry.Comment != "note" ||
		strings.Join(entry.Names, ",") != "localhost,local" {
		t.Fatalf("entry = %#v", entry)
	}
	disabled := parsed.Lines[2].Entry
	if disabled.Address != "10.0.0.5" || disabled.Enabled || strings.Join(disabled.Names, ",") != "db.dev" {
		t.Fatalf("disabled entry = %#v", disabled)
	}
	if parsed.Lines[5].Entry.Address != "::1" {
		t.Fatalf("ipv6 entry = %#v", parsed.Lines[5].Entry)
	}
}

func TestRenderWritesUntouchedLinesByteForByte(t *testing.T) {
	input := "127.0.0.1   localhost  # keep spacing\n#\tcomment\nbroken line"
	parsed := Parse([]byte(input))
	got := Render(parsed.Lines, parsed.EOL, parsed.BOM)
	if string(got) != input {
		t.Fatalf("round trip = %q, want %q", got, input)
	}
}

func TestRenderWritesEditedEntriesCanonically(t *testing.T) {
	parsed := Parse([]byte("127.0.0.1   localhost"))
	parsed.Lines[0].Entry.Names = []string{"localhost", "api.local"}
	parsed.Lines[0].Entry.Comment = "dev"
	parsed.Lines[0].Dirty = true
	if got, want := string(Render(parsed.Lines, "\n", false)), "127.0.0.1 localhost api.local # dev"; got != want {
		t.Fatalf("edited = %q, want %q", got, want)
	}
	parsed.Lines[0].Entry.Enabled = false
	if got, want := string(Render(parsed.Lines, "\n", false)), "# 127.0.0.1 localhost api.local # dev"; got != want {
		t.Fatalf("disabled = %q, want %q", got, want)
	}
}

func TestValidateFindsProblemsAndWarnings(t *testing.T) {
	lines := []domain.HostsLine{
		{Kind: domain.HostsLineEntry, Entry: domain.HostsEntry{Address: "127.0.0.1", Names: []string{"a"}, Enabled: true}},
		{Kind: domain.HostsLineEntry, Entry: domain.HostsEntry{Address: "10.0.0.1", Names: []string{"a"}, Enabled: true}},
		{Kind: domain.HostsLineEntry, Entry: domain.HostsEntry{Address: "not-an-ip", Names: []string{"b"}, Enabled: true}},
		{Kind: domain.HostsLineEntry, Entry: domain.HostsEntry{Address: "10.0.0.2", Enabled: true}},
	}
	problems, warnings := Validate(lines)
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want the bad address and the missing name", problems)
	}
	if problems[0].Kind != FindingBadAddress || problems[0].Line != 3 || problems[0].Address != "not-an-ip" {
		t.Fatalf("first problem = %+v, want the bad address on line 3", problems[0])
	}
	if problems[1].Kind != FindingNoNames || problems[1].Line != 4 {
		t.Fatalf("second problem = %+v, want no names on line 4", problems[1])
	}
	if len(warnings) != 1 || warnings[0].Kind != FindingNameMultipleAddresses ||
		warnings[0].Name != "a" || warnings[0].Line != 1 ||
		warnings[0].Address != "127.0.0.1" || warnings[0].OtherAddress != "10.0.0.1" {
		t.Fatalf("warnings = %v, want the two addresses of a", warnings)
	}
}

// A file with mixed line endings keeps each line's own ending byte for byte.
func TestRenderKeepsMixedLineEndings(t *testing.T) {
	input := "one\r\ntwo\nthree\r\n"
	parsed := Parse([]byte(input))
	if parsed.EOL != "\r\n" {
		t.Fatalf("EOL = %q, want CRLF for the new lines", parsed.EOL)
	}
	want := []string{"\r\n", "\n", "\r\n"}
	for index, ending := range want {
		if parsed.Lines[index].EOL != ending {
			t.Fatalf("line %d ending = %q, want %q", index, parsed.Lines[index].EOL, ending)
		}
	}
	if got := string(Render(parsed.Lines, parsed.EOL, false)); got != input {
		t.Fatalf("round trip = %q, want %q", got, input)
	}
}

func TestApplyChecksHashBacksUpAndWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := []byte("127.0.0.1 localhost\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	content := []byte("127.0.0.1 localhost\n10.0.0.5 db.dev\n")
	if err := Apply(path, content, Hash(original), now); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, content) {
		t.Fatalf("file = %q, want %q", got, content)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "hosts.syskit-backup-*.bak"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v, want one", backups)
	}
	if got, _ := os.ReadFile(backups[0]); !bytes.Equal(got, original) {
		t.Fatalf("backup = %q, want the original", got)
	}

	if err := Apply(path, []byte("x"), Hash(original), now); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale hash error = %v, want ErrChanged", err)
	}
	if err := Apply(path, content, Hash(content), now); err != nil {
		t.Fatalf("unchanged Apply: %v", err)
	}
	if backups, _ := filepath.Glob(filepath.Join(dir, "hosts.syskit-backup-*.bak")); len(backups) != 1 {
		t.Fatalf("backups = %v, want no backup for an unchanged file", backups)
	}

	newPath := filepath.Join(dir, "hosts2")
	if err := Apply(newPath, []byte("a\n"), "", now); err != nil {
		t.Fatalf("create Apply: %v", err)
	}
	if err := Apply(newPath, []byte("b\n"), "", now); !errors.Is(err, ErrChanged) {
		t.Fatalf("create over an existing file = %v, want ErrChanged", err)
	}
}

func TestRunApplyReportsBesideTheRequest(t *testing.T) {
	previous := confirmElevated
	confirmElevated = func(string, []byte) bool { return true }
	t.Cleanup(func() { confirmElevated = previous })

	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := []byte("127.0.0.1 localhost\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	requestDir := filepath.Join(dir, "write")
	if err := os.MkdirAll(requestDir, 0o700); err != nil {
		t.Fatal(err)
	}
	requestPath := filepath.Join(requestDir, "request.json")
	content := []byte("10.0.0.5 db.dev\n")
	request, err := json.Marshal(ApplyRequest{Content: content, ExpectHash: Hash(original)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(requestPath, request, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := RunApply(path, requestPath); code != 0 {
		t.Fatalf("RunApply code = %d, want 0", code)
	}
	if err := ReadApplyResult(filepath.Join(requestDir, "result.json")); err != nil {
		t.Fatalf("result = %v", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, content) {
		t.Fatalf("file = %q, want %q", got, content)
	}

	// A stale hash is reported through the result file, as ErrChanged.
	staleDir := filepath.Join(dir, "stale")
	if err := os.MkdirAll(staleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stalePath := filepath.Join(staleDir, "request.json")
	request, _ = json.Marshal(ApplyRequest{Content: []byte("x\n"), ExpectHash: Hash(original)})
	if err := os.WriteFile(stalePath, request, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := RunApply(path, stalePath); code == 0 {
		t.Fatal("RunApply accepted a stale hash")
	}
	if err := ReadApplyResult(filepath.Join(staleDir, "result.json")); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale result = %v, want ErrChanged", err)
	}
}

// The helper answers only a request this tool writes: a file by another name
// is not answered, let alone written.
func TestRunApplyRefusesARequestItWouldNotHaveWritten(t *testing.T) {
	previous := confirmElevated
	confirmElevated = func(string, []byte) bool { return true }
	t.Cleanup(func() { confirmElevated = previous })

	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := []byte("keep\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	request, _ := json.Marshal(ApplyRequest{Content: []byte("new\n"), ExpectHash: Hash(original)})
	bad := filepath.Join(dir, "other.json")
	if err := os.WriteFile(bad, request, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := RunApply(path, bad); code == 0 {
		t.Fatal("RunApply accepted a request by another name")
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, original) {
		t.Fatalf("file = %q, want it untouched", got)
	}
}
