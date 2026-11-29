package common

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestPrepareFileQueryResolvesSymlinkAndMatchesHardLink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realPath := filepath.Join(dir, "real")
	linkPath := filepath.Join(dir, "link")
	hardPath := filepath.Join(dir, "hard")
	otherPath := filepath.Join(dir, "other")
	for _, path := range []string{realPath, otherPath} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(realPath, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Link(realPath, hardPath); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}

	query, err := PrepareFileQuery(linkPath)
	if err != nil {
		t.Fatal(err)
	}
	if query.Path != realPath {
		t.Fatalf("Path = %q, want canonical path %q", query.Path, realPath)
	}
	if query.Info == nil {
		t.Fatal("Info = nil, want existing file information")
	}
	matched, err := query.Matches(hardPath, hardPath)
	if err != nil || !matched {
		t.Fatalf("hard link not matched: %v %v", matched, err)
	}
	matched, err = query.Matches(hardPath+" (deleted)", hardPath)
	if err != nil || !matched {
		t.Fatalf("file identity did not take precedence over candidate text: %v %v", matched, err)
	}
	matched, err = query.Matches(otherPath, otherPath)
	if err != nil || matched {
		t.Fatalf("different file matched: %v %v", matched, err)
	}
}

func TestPOSIXAccessAndFDLinkType(t *testing.T) {
	accessTests := []struct {
		flags uint32
		want  string
	}{
		{flags: 0, want: "read"},
		{flags: 1, want: "write"},
		{flags: 2, want: "read-write"},
		{flags: 3, want: ""},
		{flags: 0x100, want: "read"},
		{flags: 0x101, want: "write"},
		{flags: 0x102, want: "read-write"},
		{flags: 0x103, want: ""},
	}
	for _, tt := range accessTests {
		if got := POSIXAccess(tt.flags); got != tt.want {
			t.Errorf("POSIXAccess(%#x) = %q, want %q", tt.flags, got, tt.want)
		}
	}

	linkTests := []struct {
		target string
		want   string
	}{
		{target: "socket:[123]", want: "socket"},
		{target: "pipe:[4]", want: "pipe"},
		{target: "anon_inode:[eventpoll]", want: "anon_inode"},
		{target: "/tmp/x (deleted)", want: "file"},
		{target: "", want: "file"},
		{target: "socket", want: "file"},
		{target: " socket:[123]", want: "file"},
	}
	for _, tt := range linkTests {
		if got := FDLinkType(tt.target); got != tt.want {
			t.Errorf("FDLinkType(%q) = %q, want %q", tt.target, got, tt.want)
		}
	}
}

func TestPrepareFileQueryMissingPathAndPermission(t *testing.T) {
	dir := t.TempDir()
	missingPath := filepath.Join(dir, "missing")
	query, err := PrepareFileQuery(missingPath)
	if err != nil || query.Info != nil {
		t.Fatalf("missing path should be queryable: %#v %v", query, err)
	}
	if query.Path != missingPath {
		t.Fatalf("Path = %q, want %q", query.Path, missingPath)
	}
	matched, err := query.Matches(dir+string(os.PathSeparator)+"."+string(os.PathSeparator)+"missing", missingPath)
	if err != nil || !matched {
		t.Fatalf("cleaned missing path not matched: %v %v", matched, err)
	}
	matched, err = query.Matches(filepath.Join(dir, "different"), missingPath)
	if err != nil || matched {
		t.Fatalf("different missing path matched: %v %v", matched, err)
	}
	if !errors.Is(ClassifyPermission(os.ErrPermission), domain.ErrPermissionDenied) {
		t.Fatal("permission not classified")
	}
}

func TestPrepareFileQueryPreservesWhitespaceInPath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	checkPath := func(t *testing.T, name string) {
		t.Helper()
		realPath := filepath.Join(dir, name)
		if err := os.WriteFile(realPath, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		query, err := PrepareFileQuery(realPath)
		if err != nil {
			t.Fatal(err)
		}
		if query.Path != realPath || query.Info == nil {
			t.Fatalf("whitespace path was not preserved: %#v", query)
		}
		candidatePath := dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + name
		matched, err := query.Matches(candidatePath, realPath)
		if err != nil || !matched {
			t.Fatalf("whitespace path not matched: %v %v", matched, err)
		}
	}

	t.Run("leading_and_interior_spaces", func(t *testing.T) {
		checkPath(t, "  report draft")
	})
	if runtime.GOOS != "windows" {
		t.Run("trailing_space", func(t *testing.T) {
			checkPath(t, "  report draft  ")
		})
	}
}

func TestPrepareFileQueryMatchesDeletedPathByCleanedAbsolutePath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realPath := filepath.Join(dir, "real")
	if err := os.WriteFile(realPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	query, err := PrepareFileQuery(realPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(realPath); err != nil {
		t.Fatal(err)
	}

	candidatePath := dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + "real"
	matched, err := query.Matches(candidatePath, realPath)
	if err != nil || !matched {
		t.Fatalf("deleted path did not fall back to path comparison: %v %v", matched, err)
	}
	matched, err = query.Matches(filepath.Join(dir, "different"), realPath)
	if err != nil || matched {
		t.Fatalf("different deleted path matched: %v %v", matched, err)
	}
}

func TestPrepareFileQueryRejectsInvalidPaths(t *testing.T) {
	dir := t.TempDir()
	if _, err := PrepareFileQuery(filepath.Join(dir, "bad\x00name")); err == nil {
		t.Fatal("PrepareFileQuery accepted an invalid path")
	} else if errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("invalid path classified as permission denied: %v", err)
	}

	realPath := filepath.Join(dir, "real")
	if err := os.WriteFile(realPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	query, err := PrepareFileQuery(realPath)
	if err != nil {
		t.Fatal(err)
	}
	matched, err := query.Matches(realPath, realPath+"\x00")
	if err == nil || matched {
		t.Fatalf("invalid stat path result = %v, %v; want false and an error", matched, err)
	}
	if errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("invalid stat path classified as permission denied: %v", err)
	}
}

func TestPrepareFileQueryPermissionErrorsWrapDomainSentinel(t *testing.T) {
	blockedDir := filepath.Join(t.TempDir(), "blocked")
	if err := os.Mkdir(blockedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blockedDir, 0o700) })
	target := filepath.Join(blockedDir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	query, err := PrepareFileQuery(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blockedDir, 0); err != nil {
		t.Fatal(err)
	}
	if _, probeErr := os.Stat(target); probeErr == nil {
		t.Skip("filesystem does not enforce directory permissions for this user")
	} else if !errors.Is(probeErr, os.ErrPermission) {
		t.Skipf("filesystem returned a non-permission probe error: %v", probeErr)
	}

	if _, err := PrepareFileQuery(target); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("PrepareFileQuery error = %v, want ErrPermissionDenied", err)
	}
	matched, err := query.Matches(target, target)
	if matched || !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("Matches result = %v, %v; want false and ErrPermissionDenied", matched, err)
	}
}

func TestClassifyPermission(t *testing.T) {
	tests := []struct {
		name           string
		input          error
		wantPermission bool
	}{
		{name: "nil", input: nil},
		{name: "os permission", input: os.ErrPermission, wantPermission: true},
		{name: "eacces", input: syscall.EACCES, wantPermission: true},
		{name: "eperm", input: syscall.EPERM, wantPermission: true},
		{name: "wrapped eacces", input: fmt.Errorf("open: %w", syscall.EACCES), wantPermission: true},
		{name: "wrapped eperm", input: fmt.Errorf("open: %w", syscall.EPERM), wantPermission: true},
		{name: "missing", input: os.ErrNotExist},
		{name: "invalid", input: syscall.EINVAL},
		{name: "other", input: errors.New("other")},
		{name: "already classified", input: domain.ErrPermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyPermission(tt.input)
			if tt.wantPermission {
				if !errors.Is(got, domain.ErrPermissionDenied) {
					t.Fatalf("ClassifyPermission(%v) = %v, want ErrPermissionDenied", tt.input, got)
				}
				if !errors.Is(got, tt.input) {
					t.Fatalf("ClassifyPermission(%v) lost the original error: %v", tt.input, got)
				}
				return
			}
			if got != tt.input {
				t.Fatalf("ClassifyPermission(%v) = %v, want original error", tt.input, got)
			}
		})
	}
}
