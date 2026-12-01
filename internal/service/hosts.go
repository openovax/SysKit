package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/hostsfile"
	"github.com/openovax/syskit/internal/ports"
)

// HostsApplyFunc writes content to the hosts file through whatever consent
// the platform needs. It is a value so that a test can watch the write.
type HostsApplyFunc func(ctx context.Context, content []byte, expectHash string) error

type HostsService struct {
	provider ports.HostsProvider
	apply    HostsApplyFunc
	now      func() time.Time
}

func NewHostsService(provider ports.HostsProvider) *HostsService {
	return NewHostsServiceWith(provider, hostsfile.ApplyElevated)
}

func NewHostsServiceWith(provider ports.HostsProvider, apply HostsApplyFunc) *HostsService {
	return &HostsService{provider: provider, apply: apply, now: time.Now}
}

// Load reads and parses the hosts file. A missing file is an empty document
// that a save creates, not an error.
func (s *HostsService) Load(ctx context.Context) (domain.HostsFile, error) {
	path := s.provider.HostsPath()
	data, err := s.provider.ReadHosts(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return domain.HostsFile{Path: path, EOL: defaultHostsEOL()}, nil
	}
	if err != nil {
		return domain.HostsFile{}, err
	}
	parsed := hostsfile.Parse(data)
	return domain.HostsFile{
		Path:   path,
		Lines:  parsed.Lines,
		EOL:    parsed.EOL,
		BOM:    parsed.BOM,
		Hash:   hostsfile.Hash(data),
		Exists: true,
	}, nil
}

func defaultHostsEOL() string {
	if runtime.GOOS == "windows" {
		return "\r\n"
	}
	return "\n"
}

// Validate says what would stop a save and what is only worth knowing.
func (s *HostsService) Validate(file domain.HostsFile) (problems, warnings []hostsfile.Finding) {
	return hostsfile.Validate(file.Lines)
}

// Save writes the parsed document back, through the platform's elevation.
func (s *HostsService) Save(ctx context.Context, file domain.HostsFile) error {
	if problems, _ := hostsfile.Validate(file.Lines); len(problems) > 0 {
		return fmt.Errorf("hosts file has %d problem(s); fix them first", len(problems))
	}
	content := hostsfile.Render(file.Lines, file.EOL, file.BOM)
	return s.SaveContent(ctx, content, file.Hash)
}

// SaveContent writes bytes the page prepared, through the platform's
// elevation. The page renders them on its own thread, so that a save never
// reads the document while an edit changes it.
func (s *HostsService) SaveContent(ctx context.Context, content []byte, expectHash string) error {
	return s.apply(ctx, content, expectHash)
}

// SaveRaw writes the raw editor's text as typed, after checking that it
// parses. The BOM the file had is put back, since the editor shows text.
func (s *HostsService) SaveRaw(ctx context.Context, file domain.HostsFile, text string) error {
	parsed := hostsfile.Parse([]byte(text))
	if problems, _ := hostsfile.Validate(parsed.Lines); len(problems) > 0 {
		return fmt.Errorf("hosts file has %d problem(s); fix them first", len(problems))
	}
	content := []byte(text)
	if file.BOM {
		content = append([]byte("\ufeff"), content...)
	}
	return s.SaveContent(ctx, content, file.Hash)
}

// ParseRaw turns the raw editor's text into a document for the list view,
// keeping the provenance a save still needs.
func (s *HostsService) ParseRaw(file domain.HostsFile, text string) domain.HostsFile {
	parsed := hostsfile.Parse([]byte(text))
	return domain.HostsFile{
		Path:   file.Path,
		Lines:  parsed.Lines,
		EOL:    parsed.EOL,
		BOM:    file.BOM,
		Hash:   file.Hash,
		Exists: file.Exists,
	}
}

// RenderRaw is the list document as the raw editor shows it: the text a save
// from that editor would write, without the BOM.
func (s *HostsService) RenderRaw(file domain.HostsFile) string {
	return string(hostsfile.Render(file.Lines, file.EOL, false))
}

// RawProblems validates raw text without building a document.
func (s *HostsService) RawProblems(text string) (problems, warnings []hostsfile.Finding) {
	parsed := hostsfile.Parse([]byte(text))
	return hostsfile.Validate(parsed.Lines)
}
