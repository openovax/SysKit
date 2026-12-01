// Package hostsfile parses and writes the system hosts file. It keeps every
// line nobody edited byte for byte, so that a save changes what the page shows
// and nothing else.
package hostsfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

// ErrChanged reports that the file on disk is no longer the one the page
// parsed: the save is refused rather than overwriting someone else's edit.
var ErrChanged = errors.New("the hosts file changed on disk")

const (
	bomUTF8 = "\ufeff"
	// backupsKept is how many of this tool's own backups stay beside the file.
	backupsKept = 5
	backupTag   = ".syskit-backup-"
)

// Parsed is a hosts file split into its lines.
type Parsed struct {
	Lines []domain.HostsLine
	EOL   string
	BOM   bool
}

// Parse reads the file's bytes into lines, keeping each line's text and its
// own line ending, so an untouched line is written back exactly as it was.
// The file is treated as opaque bytes besides the line endings and the BOM: a
// comment in a legacy encoding survives a save.
func Parse(data []byte) Parsed {
	parsed := Parsed{EOL: "\n"}
	if bytes.HasPrefix(data, []byte(bomUTF8)) {
		parsed.BOM = true
		data = data[len(bomUTF8):]
	}
	if len(data) == 0 {
		return parsed
	}
	text := string(data)
	endsWithNewline := strings.HasSuffix(text, "\n")
	segments := strings.Split(text, "\n")
	if endsWithNewline {
		segments = segments[:len(segments)-1]
	}
	parsed.Lines = make([]domain.HostsLine, 0, len(segments))
	for index, segment := range segments {
		ending := ""
		if index < len(segments)-1 || endsWithNewline {
			ending = "\n"
			if strings.HasSuffix(segment, "\r") {
				segment = strings.TrimSuffix(segment, "\r")
				ending = "\r\n"
			}
		}
		line := classify(segment)
		line.EOL = ending
		if ending == "\r\n" {
			parsed.EOL = "\r\n"
		}
		parsed.Lines = append(parsed.Lines, line)
	}
	return parsed
}

// classify says what one line is. A commented-out mapping is kept apart from
// a comment so the page can offer to enable it again.
func classify(line string) domain.HostsLine {
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "":
		return domain.HostsLine{Kind: domain.HostsLineBlank, Raw: line}
	case strings.HasPrefix(trimmed, "#"):
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		if entry, ok := parseEntry(rest); ok {
			entry.Enabled = false
			return domain.HostsLine{Kind: domain.HostsLineDisabled, Raw: line, Entry: entry}
		}
		return domain.HostsLine{Kind: domain.HostsLineComment, Raw: line}
	default:
		if entry, ok := parseEntry(trimmed); ok {
			return domain.HostsLine{Kind: domain.HostsLineEntry, Raw: line, Entry: entry}
		}
		return domain.HostsLine{Kind: domain.HostsLineOther, Raw: line}
	}
}

// parseEntry reads "address name name # comment". A line that does not name at
// least one host is not an entry, and is left alone.
func parseEntry(text string) (domain.HostsEntry, bool) {
	entry := domain.HostsEntry{Enabled: true}
	if index := strings.Index(text, "#"); index >= 0 {
		entry.Comment = strings.TrimSpace(text[index+1:])
		text = text[:index]
	}
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return domain.HostsEntry{}, false
	}
	if net.ParseIP(fields[0]) == nil {
		return domain.HostsEntry{}, false
	}
	entry.Address = fields[0]
	entry.Names = append([]string(nil), fields[1:]...)
	return entry, true
}

// Render writes the lines back. An edited entry is written from its fields;
// every other line is written as it was read, keeping its own line ending, so
// a file with mixed endings keeps them.
func Render(lines []domain.HostsLine, eol string, bom bool) []byte {
	if eol == "" {
		eol = "\n"
	}
	var builder strings.Builder
	if bom {
		builder.WriteString(bomUTF8)
	}
	for index, line := range lines {
		builder.WriteString(lineText(line))
		ending := line.EOL
		if ending == "" && index < len(lines)-1 {
			ending = eol
		}
		builder.WriteString(ending)
	}
	return []byte(builder.String())
}

// lineText is one line as it is written: its own bytes unless the page edited
// the entry.
func lineText(line domain.HostsLine) string {
	if line.Kind != domain.HostsLineEntry && line.Kind != domain.HostsLineDisabled {
		return line.Raw
	}
	if !line.Dirty {
		return line.Raw
	}
	entry := line.Entry
	text := entry.Address
	if len(entry.Names) > 0 {
		text += " " + strings.Join(entry.Names, " ")
	}
	if entry.Comment != "" {
		text += " # " + entry.Comment
	}
	if !entry.Enabled {
		text = "# " + text
	}
	return text
}

// FindingKind names what is wrong with, or worth knowing about, one entry.
type FindingKind int

const (
	// FindingBadAddress is an entry whose address is not an IP.
	FindingBadAddress FindingKind = iota
	// FindingNoNames is an entry naming no host.
	FindingNoNames
	// FindingBadName is a hostname that cannot be written.
	FindingBadName
	// FindingNameTooLong is a hostname past the length hosts allows.
	FindingNameTooLong
	// FindingDuplicate is an entry repeating an earlier one.
	FindingDuplicate
	// FindingNameMultipleAddresses is a hostname mapped to more than one
	// address, where hosts uses the first.
	FindingNameMultipleAddresses
)

// Finding is one line's finding, kept as values rather than a sentence: the
// page says it in the reader's language.
type Finding struct {
	Kind FindingKind
	// Line is the file line the finding is about, used to order findings; it
	// is not shown, because the page lists entries rather than file lines.
	Line    int
	Address string
	// OtherAddress is the second address of a hostname mapped twice.
	OtherAddress string
	Name         string
}

// Validate reads the entries the page can act on, and says what would stop a
// save and what is only worth knowing.
func Validate(lines []domain.HostsLine) (problems, warnings []Finding) {
	type mapping struct {
		line    int
		address string
	}
	addressesByName := make(map[string][]mapping)
	seenPair := make(map[string]int)
	for index, line := range lines {
		if line.Kind != domain.HostsLineEntry && line.Kind != domain.HostsLineDisabled {
			continue
		}
		number := index + 1
		entry := line.Entry
		if net.ParseIP(strings.TrimSpace(entry.Address)) == nil {
			problems = append(problems, Finding{Line: number, Kind: FindingBadAddress, Address: entry.Address})
		}
		if len(entry.Names) == 0 {
			problems = append(problems, Finding{Line: number, Kind: FindingNoNames})
		}
		pair := strings.ToLower(entry.Address) + " " + strings.ToLower(strings.Join(entry.Names, " "))
		if _, ok := seenPair[pair]; ok {
			warnings = append(warnings, Finding{Line: number, Kind: FindingDuplicate, Address: entry.Address})
		} else {
			seenPair[pair] = number
		}
		for _, name := range entry.Names {
			if strings.ContainsAny(name, " \t#") || name == "" {
				problems = append(problems, Finding{Line: number, Kind: FindingBadName, Name: name})
				continue
			}
			if len(name) > 255 {
				problems = append(problems, Finding{Line: number, Kind: FindingNameTooLong, Name: name})
			}
			if entry.Enabled {
				key := strings.ToLower(name)
				addressesByName[key] = append(addressesByName[key], mapping{line: number, address: entry.Address})
			}
		}
	}
	for name, mapped := range addressesByName {
		first := mapped[0].address
		for _, item := range mapped[1:] {
			if item.address != first {
				warnings = append(warnings, Finding{
					Line: mapped[0].line, Kind: FindingNameMultipleAddresses,
					Name: name, Address: first, OtherAddress: item.address,
				})
				break
			}
		}
	}
	sort.Slice(problems, func(i, j int) bool {
		if problems[i].Line != problems[j].Line {
			return problems[i].Line < problems[j].Line
		}
		return problems[i].Kind < problems[j].Kind
	})
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i].Line != warnings[j].Line {
			return warnings[i].Line < warnings[j].Line
		}
		return warnings[i].Kind < warnings[j].Kind
	})
	return problems, warnings
}

// Hash names the bytes a save was based on.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Apply writes the content to the hosts path, provided the file still holds
// the bytes the caller read. It backs the old file up first, and writes
// through a temporary file in the same directory so a failed write leaves the
// old file untouched.
func Apply(hostsPath string, content []byte, expectHash string, now time.Time) error {
	current, err := os.ReadFile(hostsPath)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read hosts file: %w", err)
	}
	switch {
	case expectHash == "":
		if exists && len(current) > 0 {
			return ErrChanged
		}
	case !exists || Hash(current) != expectHash:
		return ErrChanged
	}
	if exists && bytes.Equal(current, content) {
		return nil
	}
	if exists {
		if err := writeBackup(hostsPath, current, now); err != nil {
			return err
		}
	}
	dir := filepath.Dir(hostsPath)
	// The file keeps the mode it had: a temporary file is created 0600, and
	// renaming that over /etc/hosts would leave the system file unreadable
	// to the tools that expect it.
	mode := os.FileMode(0o644)
	if info, statErr := os.Stat(hostsPath); statErr == nil {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(dir, ".hosts.syskit-tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(content); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary file: %w", err)
	}
	_ = os.Chmod(tempPath, mode)
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary file: %w", err)
	}
	if err := os.Rename(tempPath, hostsPath); err != nil {
		return fmt.Errorf("replace hosts file: %w", err)
	}
	return nil
}

// writeBackup copies the file it is about to replace, and drops this tool's
// oldest backups beyond the few kept.
func writeBackup(hostsPath string, current []byte, now time.Time) error {
	dir := filepath.Dir(hostsPath)
	name := filepath.Base(hostsPath) + backupTag + now.UTC().Format("20060102-150405.000000000") + ".bak"
	if err := os.WriteFile(filepath.Join(dir, name), current, 0o644); err != nil {
		return fmt.Errorf("back up hosts file: %w", err)
	}
	return pruneBackups(hostsPath)
}

func pruneBackups(hostsPath string) error {
	dir := filepath.Dir(hostsPath)
	prefix := filepath.Base(hostsPath) + backupTag
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for len(names) > backupsKept {
		_ = os.Remove(filepath.Join(dir, names[0]))
		names = names[1:]
	}
	return nil
}

// ApplyRequest is the document a privileged helper is asked to write. It
// carries no path: the helper resolves the system's own hosts file, so the
// elevation cannot be turned into a write anywhere else.
type ApplyRequest struct {
	Content    []byte `json:"content"`
	ExpectHash string `json:"expect_hash"`
}

type applyResult struct {
	Error string `json:"error,omitempty"`
}

// confirmElevated is the window an elevated write shows before it writes.
// Tests replace it, because no one is at the screen to answer.
var confirmElevated = confirmApply

// RunApply is the privileged side: it reads one request, applies it to the
// hosts file resolved by the caller, and writes the outcome beside the
// request for the process that asked.
//
// The helper runs with the system's privileges and is launched with a
// caller's environment, so it trusts neither: the hosts path is resolved by
// the caller from the system, and the request and its result must live in the
// user's temporary directory under the names this tool writes. Nothing it
// writes can be aimed at a path another program chose.
func RunApply(hostsPath, requestPath string) int {
	resultPath, pathErr := resultPathFor(requestPath)
	if pathErr != nil {
		return 1
	}
	data, err := os.ReadFile(requestPath)
	var request ApplyRequest
	if err == nil {
		err = json.Unmarshal(data, &request)
	}
	if err == nil && !confirmElevated(hostsPath, request.Content) {
		err = errors.New("the elevated write was cancelled at its confirmation")
	}
	if err == nil {
		err = Apply(hostsPath, request.Content, request.ExpectHash, time.Now())
	}
	writeApplyResult(resultPath, err)
	if err != nil {
		return 1
	}
	return 0
}

// resultPathFor refuses a request this tool would not have written: the
// helper's answer goes to a fixed name in the same temporary directory, so an
// elevated run cannot be turned into a write elsewhere.
func resultPathFor(requestPath string) (string, error) {
	if filepath.Base(requestPath) != "request.json" {
		return "", errors.New("the request must be named request.json")
	}
	dir, err := filepath.Abs(filepath.Dir(requestPath))
	if err != nil {
		return "", err
	}
	temp, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(temp, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("the request must live in the temporary directory")
	}
	return filepath.Join(dir, "result.json"), nil
}

func writeApplyResult(path string, applyErr error) {
	result := applyResult{}
	if applyErr != nil {
		result.Error = applyErr.Error()
	}
	data, err := json.Marshal(result)
	if err != nil {
		return
	}
	// Written through a temporary file: the parent polls for this name, and a
	// half-written one would read as a failed write that succeeded.
	temp, err := os.CreateTemp(filepath.Dir(path), ".result-*")
	if err != nil {
		return
	}
	tempPath := temp.Name()
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		os.Remove(tempPath)
		return
	}
	if err := temp.Close(); err != nil {
		os.Remove(tempPath)
		return
	}
	_ = os.Rename(tempPath, path)
}

// ReadApplyResult says what the helper did, and reports a helper that died
// without saying anything.
func ReadApplyResult(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("the elevated write left no result: %w", err)
	}
	var result applyResult
	if err := json.Unmarshal(data, &result); err != nil {
		return fmt.Errorf("read the elevated write's result: %w", err)
	}
	if result.Error != "" {
		if strings.Contains(result.Error, ErrChanged.Error()) {
			return fmt.Errorf("%w: %s", ErrChanged, result.Error)
		}
		return errors.New(result.Error)
	}
	return nil
}
