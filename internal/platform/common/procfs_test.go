//go:build !windows

package common

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

const procStatFixture = "123 (name with ) paren) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 456 23 0 0"

func TestProcFSProviderListsFilesAndHandles(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
	makeFD(t, root, pid, "4", "socket:[99]", "0200002")

	provider := newProcFSProvider(root)
	files, err := provider.FindProcessFiles(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []domain.FileOwner{{
		PID:    pid,
		Path:   "/tmp/demo",
		FD:     "3",
		Access: "read-write",
	}}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Fatalf("files = %#v, want %#v", files, wantFiles)
	}

	handles, err := provider.ListProcessHandles(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	wantHandles := []domain.Handle{
		{PID: pid, Type: "file", Name: "/tmp/demo", HandleID: "3"},
		{PID: pid, Type: "socket", Name: "socket:[99]", HandleID: "4"},
	}
	if !reflect.DeepEqual(handles, wantHandles) {
		t.Fatalf("handles = %#v, want %#v", handles, wantHandles)
	}
}

func TestProcFSProviderProcessStartHandlesParentheses(t *testing.T) {
	root, pid := makeProcTree(t)
	provider := newProcFSProvider(root)

	start, err := provider.processStart(pid)
	if err != nil {
		t.Fatal(err)
	}
	if start != 456 {
		t.Fatalf("starttime = %d, want 456", start)
	}
}

func TestProcFSProviderProcessStartUsesLinuxField22(t *testing.T) {
	root, pid := makeProcTree(t)
	stat := "123 (name with ) paren) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 456 789"
	if err := os.WriteFile(filepath.Join(root, strconv.Itoa(int(pid)), "stat"), []byte(stat), 0o600); err != nil {
		t.Fatal(err)
	}

	start, err := newProcFSProvider(root).processStart(pid)
	if err != nil {
		t.Fatal(err)
	}
	if start != 456 {
		t.Fatalf("starttime = %d, want field 22 value 456", start)
	}
}

func TestProcFSProviderOrdersNumericFDs(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "10", "/tmp/ten", "0000002")
	makeFD(t, root, pid, "3", "/tmp/three", "0000002")
	makeFD(t, root, pid, "2", "/tmp/two", "0000002")
	makeFD(t, root, pid, "notes", "/tmp/ignored", "0000002")
	makeFD(t, root, pid, "-1", "/tmp/ignored-negative", "0000002")

	provider := newProcFSProvider(root)
	files, err := provider.FindProcessFiles(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileOwnerFDs(files); !reflect.DeepEqual(got, []string{"2", "3", "10"}) {
		t.Fatalf("file FD order = %v, want [2 3 10]", got)
	}
	handles, err := provider.ListProcessHandles(context.Background(), pid)
	if err != nil {
		t.Fatal(err)
	}
	if got := handleIDs(handles); !reflect.DeepEqual(got, []string{"2", "3", "10"}) {
		t.Fatalf("handle ID order = %v, want [2 3 10]", got)
	}
}

func TestProcFSProviderFindFileOwnersMatchesSymlinkAndHardLink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realPath := filepath.Join(dir, "real")
	hardPath := filepath.Join(dir, "hard")
	linkPath := filepath.Join(dir, "link")
	otherPath := filepath.Join(dir, "other")
	writeTestFile(t, realPath)
	writeTestFile(t, otherPath)
	if err := os.Link(realPath, hardPath); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := os.Symlink(realPath, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	root := t.TempDir()
	makeProcess(t, root, 10)
	makeProcess(t, root, 2)
	makeProcess(t, root, 7)
	makeFD(t, root, 10, "10", hardPath, "0000002")
	makeFD(t, root, 2, "2", realPath, "0000000")
	makeFD(t, root, 7, "3", otherPath, "0000000")

	provider := newProcFSProvider(root)
	for _, tt := range []struct {
		name  string
		query string
	}{
		{name: "symlink", query: linkPath},
		{name: "hard_link", query: hardPath},
	} {
		t.Run(tt.name, func(t *testing.T) {
			owners, err := provider.FindFileOwners(context.Background(), tt.query)
			if err != nil {
				t.Fatal(err)
			}
			want := []domain.FileOwner{
				{PID: 2, Path: realPath, FD: "2", Access: "read"},
				{PID: 10, Path: hardPath, FD: "10", Access: "read-write"},
			}
			if !reflect.DeepEqual(owners, want) {
				t.Fatalf("owners = %#v, want %#v", owners, want)
			}
		})
	}
}

func TestProcFSProviderRejectsFDDisappearingBeforeIdentityMatch(t *testing.T) {
	for _, tt := range []struct {
		name           string
		retainOtherPID bool
	}{
		{name: "no_owner_survives"},
		{name: "other_owner_survives", retainOtherPID: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "target")
			writeTestFile(t, target)

			root := t.TempDir()
			disappearingPID := int32(123)
			otherPID := int32(124)
			makeProcess(t, root, disappearingPID)
			makeFD(t, root, disappearingPID, "3", target, "0000002")
			if tt.retainOtherPID {
				makeProcess(t, root, otherPID)
				makeFD(t, root, otherPID, "3", target, "0000002")
			}

			provider := newProcFSProvider(root)
			disappearingFD := filepath.Join(root, strconv.Itoa(int(disappearingPID)), "fd", "3")
			provider.readLink = func(path string) (string, error) {
				target, err := os.Readlink(path)
				if err != nil {
					return "", err
				}
				if path == disappearingFD {
					if err := os.Remove(path); err != nil {
						return "", err
					}
				}
				return target, nil
			}

			owners, err := provider.FindFileOwners(context.Background(), target)
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("owners error = %v, want underlying FD not-found cause", err)
			}
			if tt.retainOtherPID {
				if !errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("owners error = %v, want partial result", err)
				}
				want := []domain.FileOwner{{
					PID:    otherPID,
					Path:   target,
					FD:     "3",
					Access: "read-write",
				}}
				if !reflect.DeepEqual(owners, want) {
					t.Fatalf("owners = %#v, want only surviving owner %#v", owners, want)
				}
			} else {
				if errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("owners error = %v, want underlying error without empty partial result", err)
				}
				if len(owners) != 0 {
					t.Fatalf("owners = %#v, want no stale target", owners)
				}
			}
		})
	}
}

func TestProcFSProviderRejectsMismatchedIdentityWithoutPathFallback(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	otherPath := filepath.Join(dir, "other")
	writeTestFile(t, target)
	writeTestFile(t, otherPath)

	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", target, "0000002")
	provider := newProcFSProvider(root)
	fdPath := filepath.Join(root, strconv.Itoa(int(pid)), "fd", "3")
	provider.stat = func(path string) (os.FileInfo, error) {
		if path != fdPath {
			return os.Stat(path)
		}
		info, err := os.Stat(otherPath)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
		return info, nil
	}

	owners, err := provider.FindFileOwners(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if len(owners) != 0 {
		t.Fatalf("owners = %#v, want no owner after the first identity stat disproved the path match", owners)
	}
}

func TestProcFSProviderOrdersNumericPIDsAndFiltersRootEntries(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	writeTestFile(t, target)

	root := t.TempDir()
	makeProcess(t, root, 10)
	makeProcess(t, root, 2)
	makeFD(t, root, 10, "3", target, "0000002")
	makeFD(t, root, 2, "3", target, "0000002")
	for _, name := range []string{"0", "-1", "self", "12x"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(root, "notes"))

	owners, err := newProcFSProvider(root).FindFileOwners(context.Background(), target)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileOwnerPIDs(owners); !reflect.DeepEqual(got, []int32{2, 10}) {
		t.Fatalf("owner PID order = %v, want [2 10]", got)
	}
}

func TestProcFSProviderFDInfoIsBestEffort(t *testing.T) {
	ioErr := errors.New("injected fdinfo I/O failure")
	tests := []struct {
		name    string
		flags   string
		failure error
		want    string
	}{
		{name: "read", flags: "0000000", want: "read"},
		{name: "write", flags: "0000001", want: "write"},
		{name: "read_write", flags: "0100002", want: "read-write"},
		{name: "invalid_access_mode", flags: "0000003"},
		{name: "malformed", flags: "not-octal"},
		{name: "missing"},
		{name: "permission", flags: "0100002", failure: os.ErrPermission},
		{name: "io_error", flags: "0100002", failure: ioErr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, pid := makeProcTree(t)
			target := "/tmp/demo (deleted)"
			if tt.flags == "" {
				makeFD(t, root, pid, "3", target, "")
			} else {
				makeFD(t, root, pid, "3", target, tt.flags)
			}
			provider := newProcFSProvider(root)
			if tt.failure != nil {
				provider.readFile = func(path string) ([]byte, error) {
					if strings.Contains(path, string(os.PathSeparator)+"fdinfo"+string(os.PathSeparator)) {
						return nil, tt.failure
					}
					return os.ReadFile(path)
				}
			}

			files, err := provider.FindProcessFiles(context.Background(), pid)
			if tt.failure == nil {
				if err != nil {
					t.Fatalf("missing or malformed fdinfo discarded a confirmed target: %v", err)
				}
			} else {
				if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, tt.failure) {
					t.Fatalf("fdinfo error = %v, want partial result preserving %v", err, tt.failure)
				}
				if errors.Is(tt.failure, os.ErrPermission) && !errors.Is(err, domain.ErrPermissionDenied) {
					t.Fatalf("fdinfo error = %v, want ErrPermissionDenied", err)
				}
			}
			want := []domain.FileOwner{{
				PID:    pid,
				Path:   target,
				FD:     "3",
				Access: tt.want,
			}}
			if !reflect.DeepEqual(files, want) {
				t.Fatalf("files = %#v, want %#v", files, want)
			}
		})
	}
}

func TestProcFSProviderClassifiesFDDirectoryPermission(t *testing.T) {
	root, pid := makeProcTree(t)
	otherPID := int32(124)
	makeProcess(t, root, otherPID)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	writeTestFile(t, target)
	makeFD(t, root, pid, "3", target, "0000002")
	makeFD(t, root, otherPID, "3", target, "0000002")

	provider := newProcFSProvider(root)
	blockedFDir := filepath.Join(root, strconv.Itoa(int(pid)), "fd")
	provider.readDir = func(path string) ([]os.DirEntry, error) {
		if path == blockedFDir {
			return nil, os.ErrPermission
		}
		return os.ReadDir(path)
	}

	for _, tt := range []struct {
		name string
		call func(context.Context) (int, error)
	}{
		{name: "files", call: func(ctx context.Context) (int, error) {
			data, err := provider.FindProcessFiles(ctx, pid)
			return len(data), err
		}},
		{name: "handles", call: func(ctx context.Context) (int, error) {
			data, err := provider.ListProcessHandles(ctx, pid)
			return len(data), err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			count, err := tt.call(context.Background())
			if count != 0 || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, os.ErrPermission) {
				t.Fatalf("result = %d, %v; want no data, ErrPermissionDenied, and os.ErrPermission", count, err)
			}
		})
	}

	owners, err := provider.FindFileOwners(context.Background(), target)
	if err == nil || !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("owners error = %v, want partial permission result", err)
	}
	want := []domain.FileOwner{{
		PID:    otherPID,
		Path:   target,
		FD:     "3",
		Access: "read-write",
	}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want confirmed owner %#v", owners, want)
	}
}

func TestProcFSProviderAllDeniedReturnsUnderlyingErrors(t *testing.T) {
	root := t.TempDir()
	for _, pid := range []int32{2, 10} {
		makeProcess(t, root, pid)
	}
	provider := newProcFSProvider(root)
	provider.readDir = func(path string) ([]os.DirEntry, error) {
		if filepath.Base(path) == "fd" {
			return nil, os.ErrPermission
		}
		return os.ReadDir(path)
	}

	for _, call := range procProviderCalls(provider, filepath.Join(t.TempDir(), "missing"), 2) {
		t.Run(call.name, func(t *testing.T) {
			count, err := call.call(context.Background())
			if count != 0 || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, os.ErrPermission) {
				t.Fatalf("result = %d, %v; want no data and classified permission error", count, err)
			}
			if errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("result error = %v, want underlying error without empty partial result", err)
			}
		})
	}
}

func TestProcFSProviderWholeScanCompletedPIDWithoutOwnersIsPartial(t *testing.T) {
	root := t.TempDir()
	completedPID := int32(2)
	deniedPID := int32(10)
	makeProcess(t, root, completedPID)
	makeProcess(t, root, deniedPID)
	provider := newProcFSProvider(root)
	deniedFDir := filepath.Join(root, strconv.Itoa(int(deniedPID)), "fd")
	provider.readDir = func(path string) ([]os.DirEntry, error) {
		if path == deniedFDir {
			return nil, os.ErrPermission
		}
		return os.ReadDir(path)
	}

	owners, err := provider.FindFileOwners(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if len(owners) != 0 || !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("owners = %#v, %v; want empty partial result after one PID completed", owners, err)
	}
}

// A PID listed a moment ago and gone before its first read is normal on a
// whole-machine scan: skipping it must not make the answer partial. Asking
// about that PID alone still answers "no such process".
func TestProcFSProviderWholeScanSkipsPIDGoneBeforeFirstRead(t *testing.T) {
	root := t.TempDir()
	gonePID, livePID := int32(2), int32(10)
	makeProcess(t, root, gonePID)
	makeProcess(t, root, livePID)
	provider := newProcFSProvider(root)
	goneStat := filepath.Join(root, strconv.Itoa(int(gonePID)), "stat")
	provider.readFile = func(path string) ([]byte, error) {
		if path == goneStat {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}

	owners, err := provider.FindFileOwners(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("whole scan reported a PID that ended: %v", err)
	}
	if len(owners) != 0 {
		t.Fatalf("owners = %#v, want none", owners)
	}

	if _, err := provider.FindProcessFiles(context.Background(), gonePID); !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("direct scan error = %v, want process not found", err)
	}
}

func TestProcFSProviderWholeScanOwnersWithoutCompletedPIDStayPartial(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	writeTestFile(t, target)
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "2", target, "0000002")
	makeFD(t, root, pid, "4", filepath.Join(dir, "other"), "0000002")
	readLinkErr := errors.New("injected readlink failure")
	provider := newProcFSProvider(root)
	provider.readLink = func(path string) (string, error) {
		if filepath.Base(path) == "4" {
			return "", readLinkErr
		}
		return os.Readlink(path)
	}

	owners, err := provider.FindFileOwners(context.Background(), target)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, readLinkErr) {
		t.Fatalf("owners error = %v, want partial result preserving readlink failure", err)
	}
	if len(owners) != 1 || owners[0].FD != "2" {
		t.Fatalf("owners = %#v, want confirmed FD 2", owners)
	}
}

func TestProcFSProviderReadLinkFailuresWithoutRequestedRowsAreNotPartial(t *testing.T) {
	t.Run("all_readlinks_denied", func(t *testing.T) {
		root, pid := makeProcTree(t)
		makeFD(t, root, pid, "3", "/tmp/demo", "0000002")
		readLinkErr := errors.New("injected readlink failure")
		provider := newProcFSProvider(root)
		provider.readLink = func(string) (string, error) { return "", readLinkErr }

		for _, call := range procProviderCalls(provider, "/tmp/demo", pid) {
			t.Run(call.name, func(t *testing.T) {
				count, err := call.call(context.Background())
				if count != 0 || !errors.Is(err, readLinkErr) {
					t.Fatalf("result = %d, %v; want no data and underlying readlink failure", count, err)
				}
				if errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("result error = %v, want underlying error without empty partial result", err)
				}
			})
		}
	})

	t.Run("socket_does_not_count_as_file", func(t *testing.T) {
		root, pid := makeProcTree(t)
		makeFD(t, root, pid, "2", "socket:[99]", "0000002")
		makeFD(t, root, pid, "4", "/tmp/demo", "0000002")
		readLinkErr := errors.New("injected file readlink failure")
		provider := newProcFSProvider(root)
		provider.readLink = func(path string) (string, error) {
			if filepath.Base(path) == "4" {
				return "", readLinkErr
			}
			return os.Readlink(path)
		}

		files, err := provider.FindProcessFiles(context.Background(), pid)
		if len(files) != 0 || !errors.Is(err, readLinkErr) || errors.Is(err, domain.ErrPartialResult) {
			t.Fatalf("files = %#v, %v; want no files and underlying readlink failure", files, err)
		}
		owners, err := provider.FindFileOwners(context.Background(), "/tmp/demo")
		if len(owners) != 0 || !errors.Is(err, readLinkErr) || errors.Is(err, domain.ErrPartialResult) {
			t.Fatalf("owners = %#v, %v; want no owners and underlying readlink failure", owners, err)
		}
		handles, err := provider.ListProcessHandles(context.Background(), pid)
		if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, readLinkErr) {
			t.Fatalf("handles error = %v, want partial result preserving readlink failure", err)
		}
		if got := handleIDs(handles); !reflect.DeepEqual(got, []string{"2"}) {
			t.Fatalf("handle IDs = %v, want retained socket [2]", got)
		}
	})
}

func TestProcFSProviderSocketOnlyFileScanIsComplete(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "2", "socket:[99]", "0000002")
	provider := newProcFSProvider(root)

	files, err := provider.FindProcessFiles(context.Background(), pid)
	if len(files) != 0 || err != nil {
		t.Fatalf("files = %#v, %v; want complete empty file result", files, err)
	}
	owners, err := provider.FindFileOwners(context.Background(), "/tmp/demo")
	if len(owners) != 0 || err != nil {
		t.Fatalf("owners = %#v, %v; want complete empty owner result", owners, err)
	}
	handles, err := provider.ListProcessHandles(context.Background(), pid)
	if err != nil || !reflect.DeepEqual(handleIDs(handles), []string{"2"}) {
		t.Fatalf("handles = %#v, %v; want socket handle 2", handles, err)
	}
}

func TestProcFSProviderReadLinkFailureReturnsPartialData(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "2", "/tmp/two", "0000002")
	makeFD(t, root, pid, "4", "/tmp/four", "0000002")
	makeFD(t, root, pid, "10", "/tmp/ten", "0000002")
	readLinkErr := errors.New("injected readlink failure")
	provider := newProcFSProvider(root)
	provider.readLink = func(path string) (string, error) {
		if filepath.Base(path) == "4" {
			return "", readLinkErr
		}
		return os.Readlink(path)
	}

	files, err := provider.FindProcessFiles(context.Background(), pid)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, readLinkErr) {
		t.Fatalf("files error = %v, want partial result preserving readlink failure", err)
	}
	if got := fileOwnerFDs(files); !reflect.DeepEqual(got, []string{"2", "10"}) {
		t.Fatalf("confirmed file FDs = %v, want [2 10]", got)
	}
	handles, err := provider.ListProcessHandles(context.Background(), pid)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, readLinkErr) {
		t.Fatalf("handles error = %v, want partial result preserving readlink failure", err)
	}
	if got := handleIDs(handles); !reflect.DeepEqual(got, []string{"2", "10"}) {
		t.Fatalf("confirmed handle IDs = %v, want [2 10]", got)
	}
}

func TestProcFSProviderDisappearingAfterScanReturnsConfirmedPartialData(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
	provider := newProcFSProvider(root)
	statPath := filepath.Join(root, strconv.Itoa(int(pid)), "stat")
	reads := 0
	provider.readFile = func(path string) ([]byte, error) {
		if path == statPath {
			reads++
			if reads == 2 {
				return nil, os.ErrNotExist
			}
		}
		return os.ReadFile(path)
	}

	files, err := provider.FindProcessFiles(context.Background(), pid)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("files error = %v, want partial process-not-found result", err)
	}
	if len(files) != 1 || files[0].FD != "3" {
		t.Fatalf("files = %#v, want confirmed FD 3", files)
	}
}

func TestProcFSProviderDisappearingAfterScanJoinsAccumulatedErrors(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "2", "/tmp/two", "0000002")
	makeFD(t, root, pid, "4", "/tmp/four", "0000002")
	readLinkErr := errors.New("injected readlink failure")
	provider := newProcFSProvider(root)
	provider.readLink = func(path string) (string, error) {
		if filepath.Base(path) == "4" {
			return "", readLinkErr
		}
		return os.Readlink(path)
	}
	statPath := filepath.Join(root, strconv.Itoa(int(pid)), "stat")
	reads := 0
	provider.readFile = func(path string) ([]byte, error) {
		if path == statPath {
			reads++
			if reads == 2 {
				return nil, os.ErrNotExist
			}
		}
		return os.ReadFile(path)
	}

	files, err := provider.FindProcessFiles(context.Background(), pid)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, os.ErrNotExist) || !errors.Is(err, readLinkErr) {
		t.Fatalf("files error = %v, want partial not-found result preserving accumulated readlink failure", err)
	}
	if len(files) != 1 || files[0].FD != "2" {
		t.Fatalf("files = %#v, want confirmed FD 2", files)
	}
}

func TestProcFSProviderChangedIdentityDiscardsDirectResults(t *testing.T) {
	for _, tt := range []struct {
		name string
		call func(*ProcFSProvider, context.Context, int32) (int, error)
	}{
		{name: "files", call: func(provider *ProcFSProvider, ctx context.Context, pid int32) (int, error) {
			data, err := provider.FindProcessFiles(ctx, pid)
			return len(data), err
		}},
		{name: "handles", call: func(provider *ProcFSProvider, ctx context.Context, pid int32) (int, error) {
			data, err := provider.ListProcessHandles(ctx, pid)
			return len(data), err
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, pid := makeProcTree(t)
			makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
			provider := changeStartAfterFirstRead(t, newProcFSProvider(root), root, pid, "457")

			count, err := tt.call(provider, context.Background(), pid)
			if count != 0 || !errors.Is(err, domain.ErrProcessNotFound) {
				t.Fatalf("result = %d, %v; want no data and ErrProcessNotFound", count, err)
			}
		})
	}
}

func TestProcFSProviderChangedIdentitySkipsPIDInWholeSystemScan(t *testing.T) {
	root, pid := makeProcTree(t)
	otherPID := int32(124)
	makeProcess(t, root, otherPID)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	writeTestFile(t, target)
	makeFD(t, root, pid, "3", target, "0100002")
	makeFD(t, root, otherPID, "3", target, "0100002")
	provider := changeStartAfterFirstRead(t, newProcFSProvider(root), root, pid, "457")

	owners, err := provider.FindFileOwners(context.Background(), target)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("owners error = %v, want partial process-not-found result", err)
	}
	want := []domain.FileOwner{{
		PID:    otherPID,
		Path:   target,
		FD:     "3",
		Access: "read-write",
	}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want only confirmed PID %#v", owners, want)
	}
}

func TestProcFSProviderQueryPreparationErrorYieldsToCancellation(t *testing.T) {
	queryPath := "invalid\x00query"
	_, preparationErr := PrepareFileQuery(queryPath)
	if preparationErr == nil {
		t.Fatal("query fixture did not cause a preparation error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queryCtx := &cancelOnSecondErrCheckContext{Context: ctx, cancel: cancel}
	provider := newProcFSProvider(t.TempDir())

	owners, err := provider.FindFileOwners(queryCtx, queryPath)
	if len(owners) != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("owners = %#v, %v; want no data and context.Canceled", owners, err)
	}
	if errors.Is(err, preparationErr) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners error = %v, want cancellation to take precedence over query error", err)
	}
}

func TestProcFSProviderCancellationReturnsNoData(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
	query := filepath.Join(t.TempDir(), "missing")

	for _, tt := range []struct {
		name string
		ctx  func() (context.Context, context.CancelFunc)
		want error
	}{
		{name: "pre_canceled", ctx: func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx, cancel
		}, want: context.Canceled},
		{name: "deadline_exceeded", ctx: func() (context.Context, context.CancelFunc) {
			return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		}, want: context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := tt.ctx()
			defer cancel()
			provider := newProcFSProvider(root)
			for _, call := range procProviderCalls(provider, query, pid) {
				t.Run(call.name, func(t *testing.T) {
					count, err := call.call(ctx)
					if count != 0 || !errors.Is(err, tt.want) || errors.Is(err, domain.ErrPartialResult) {
						t.Fatalf("result = %d, %v; want no data and %v", count, err, tt.want)
					}
				})
			}
		})
	}
}

func TestNumericFDEntriesCancellationDuringName(t *testing.T) {
	for _, tt := range []struct {
		name       string
		entryCount int
	}{
		{name: "after_sort", entryCount: 1},
		{name: "per_entry", entryCount: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			nameCalls := 0
			entries := make([]os.DirEntry, tt.entryCount)
			for i := range entries {
				entry := &cancelingFDEntry{name: strconv.Itoa(10 - i), nameCalls: &nameCalls}
				if i == 0 {
					entry.cancel = cancel
				}
				entries[i] = entry
			}

			got, err := numericFDEntries(ctx, entries)
			if got != nil || !errors.Is(err, context.Canceled) {
				t.Fatalf("entries = %#v, %v; want no entries and context.Canceled", got, err)
			}
			if nameCalls != 1 {
				t.Fatalf("Name calls = %d, want cancellation to stop FD filtering after the first entry", nameCalls)
			}
		})
	}
}

func TestProcFSProviderCancellationDuringFDScanReturnsNoData(t *testing.T) {
	for _, method := range []string{"files", "handles", "owners"} {
		t.Run(method, func(t *testing.T) {
			root, pid := makeProcTree(t)
			makeFD(t, root, pid, "2", "/tmp/two", "0000002")
			makeFD(t, root, pid, "3", "/tmp/three", "0000002")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			provider := newProcFSProvider(root)
			provider.readLink = func(path string) (string, error) {
				cancel()
				return os.Readlink(path)
			}

			var count int
			var err error
			switch method {
			case "files":
				var data []domain.FileOwner
				data, err = provider.FindProcessFiles(ctx, pid)
				count = len(data)
			case "handles":
				var data []domain.Handle
				data, err = provider.ListProcessHandles(ctx, pid)
				count = len(data)
			case "owners":
				var data []domain.FileOwner
				data, err = provider.FindFileOwners(ctx, "/tmp/two")
				count = len(data)
			}
			if count != 0 || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("result = %d, %v; want no data and context.Canceled", count, err)
			}
		})
	}
}

func TestProcFSProviderCancellationAfterIdentityReadReturnsNoData(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := newProcFSProvider(root)
	statPath := filepath.Join(root, strconv.Itoa(int(pid)), "stat")
	reads := 0
	provider.readFile = func(path string) ([]byte, error) {
		data, err := os.ReadFile(path)
		if path == statPath {
			reads++
			if reads == 2 {
				cancel()
			}
		}
		return data, err
	}

	files, err := provider.FindProcessFiles(ctx, pid)
	if len(files) != 0 || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, %v; want no data and context.Canceled", files, err)
	}
}

func TestProcFSProviderMissingPIDAndProcRoot(t *testing.T) {
	t.Run("missing_pid", func(t *testing.T) {
		root, _ := makeProcTree(t)
		provider := newProcFSProvider(root)
		files, err := provider.FindProcessFiles(context.Background(), 9999)
		if len(files) != 0 || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("files = %#v, %v; want ErrProcessNotFound preserving os.ErrNotExist", files, err)
		}
		handles, err := provider.ListProcessHandles(context.Background(), 9999)
		if len(handles) != 0 || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("handles = %#v, %v; want ErrProcessNotFound preserving os.ErrNotExist", handles, err)
		}
	})

	t.Run("missing_proc_root", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "missing-proc")
		provider := newProcFSProvider(root)
		for _, call := range procProviderCalls(provider, t.TempDir(), 123) {
			t.Run(call.name, func(t *testing.T) {
				count, err := call.call(context.Background())
				if count != 0 || !errors.Is(err, domain.ErrUnsupported) || !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("result = %d, %v; want ErrUnsupported preserving os.ErrNotExist", count, err)
				}
			})
		}
	})
}

func TestProcFSProviderProcRootPermission(t *testing.T) {
	root, pid := makeProcTree(t)
	provider := newProcFSProvider(root)
	provider.stat = func(string) (os.FileInfo, error) {
		return nil, os.ErrPermission
	}
	for _, call := range procProviderCalls(provider, t.TempDir(), pid) {
		t.Run(call.name, func(t *testing.T) {
			count, err := call.call(context.Background())
			if count != 0 || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, os.ErrPermission) {
				t.Fatalf("result = %d, %v; want ErrPermissionDenied preserving os.ErrPermission", count, err)
			}
		})
	}
}

func TestProcFSProviderProcessStartRejectsMalformedStat(t *testing.T) {
	for _, contents := range []string{
		"",
		"123 no closing parenthesis",
		"123 (name) S 1 2",
		"123 (name) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 invalid",
	} {
		root, pid := makeProcTree(t)
		if err := os.WriteFile(filepath.Join(root, strconv.Itoa(int(pid)), "stat"), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := newProcFSProvider(root).processStart(pid); err == nil {
			t.Fatalf("processStart accepted malformed stat %q", contents)
		}
	}
}

func TestProcFSProviderCanBeSharedByConcurrentScans(t *testing.T) {
	root, pid := makeProcTree(t)
	makeFD(t, root, pid, "3", "/tmp/demo", "0100002")
	provider := newProcFSProvider(root)

	const scans = 16
	errs := make(chan error, scans)
	var wg sync.WaitGroup
	wg.Add(scans)
	for i := 0; i < scans; i++ {
		go func(index int) {
			defer wg.Done()
			if index%2 == 0 {
				files, err := provider.FindProcessFiles(context.Background(), pid)
				if err != nil {
					errs <- err
					return
				}
				if len(files) != 1 || files[0].FD != "3" || files[0].Path != "/tmp/demo" {
					errs <- errors.New("concurrent file scan returned incorrect data")
				}
				return
			}
			handles, err := provider.ListProcessHandles(context.Background(), pid)
			if err != nil {
				errs <- err
				return
			}
			if len(handles) != 1 || handles[0].HandleID != "3" || handles[0].Type != "file" {
				errs <- errors.New("concurrent handle scan returned incorrect data")
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

type cancelOnSecondErrCheckContext struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func (c *cancelOnSecondErrCheckContext) Err() error {
	c.checks++
	if c.checks == 2 {
		c.cancel()
	}
	return c.Context.Err()
}

type cancelingFDEntry struct {
	name      string
	cancel    context.CancelFunc
	nameCalls *int
}

func (e *cancelingFDEntry) Name() string {
	(*e.nameCalls)++
	if e.cancel != nil {
		e.cancel()
	}
	return e.name
}

func (*cancelingFDEntry) IsDir() bool { return false }

func (*cancelingFDEntry) Type() os.FileMode { return 0 }

func (*cancelingFDEntry) Info() (os.FileInfo, error) { return nil, nil }

type procProviderCall struct {
	name string
	call func(context.Context) (int, error)
}

func procProviderCalls(provider *ProcFSProvider, query string, pid int32) []procProviderCall {
	return []procProviderCall{
		{name: "files", call: func(ctx context.Context) (int, error) {
			data, err := provider.FindProcessFiles(ctx, pid)
			return len(data), err
		}},
		{name: "handles", call: func(ctx context.Context) (int, error) {
			data, err := provider.ListProcessHandles(ctx, pid)
			return len(data), err
		}},
		{name: "owners", call: func(ctx context.Context) (int, error) {
			data, err := provider.FindFileOwners(ctx, query)
			return len(data), err
		}},
	}
}

func makeProcTree(t *testing.T) (string, int32) {
	t.Helper()
	root := t.TempDir()
	pid := int32(123)
	makeProcess(t, root, pid)
	return root, pid
}

func makeProcess(t *testing.T, root string, pid int32) {
	t.Helper()
	processDir := filepath.Join(root, strconv.Itoa(int(pid)))
	for _, dir := range []string{processDir, filepath.Join(processDir, "fd"), filepath.Join(processDir, "fdinfo")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(processDir, "stat"), []byte(procStatFixture), 0o600); err != nil {
		t.Fatal(err)
	}
}

func makeFD(t *testing.T, root string, pid int32, fd, target, flags string) {
	t.Helper()
	processDir := filepath.Join(root, strconv.Itoa(int(pid)))
	if err := os.Symlink(target, filepath.Join(processDir, "fd", fd)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if flags != "" {
		contents := "pos:\t0\nflags:\t" + flags + "\n"
		if err := os.WriteFile(filepath.Join(processDir, "fdinfo", fd), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func changeStartAfterFirstRead(t *testing.T, provider *ProcFSProvider, root string, pid int32, start string) *ProcFSProvider {
	t.Helper()
	statPath := filepath.Join(root, strconv.Itoa(int(pid)), "stat")
	reads := 0
	provider.readFile = func(path string) ([]byte, error) {
		if path == statPath {
			reads++
			if reads == 2 {
				return []byte(strings.Replace(procStatFixture, "456", start, 1)), nil
			}
		}
		return os.ReadFile(path)
	}
	return provider
}

func fileOwnerFDs(owners []domain.FileOwner) []string {
	fds := make([]string, len(owners))
	for i, owner := range owners {
		fds[i] = owner.FD
	}
	return fds
}

func fileOwnerPIDs(owners []domain.FileOwner) []int32 {
	pids := make([]int32, len(owners))
	for i, owner := range owners {
		pids[i] = owner.PID
	}
	return pids
}

func handleIDs(handles []domain.Handle) []string {
	ids := make([]string, len(handles))
	for i, handle := range handles {
		ids[i] = handle.HandleID
	}
	return ids
}
