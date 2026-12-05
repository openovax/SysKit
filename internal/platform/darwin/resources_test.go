//go:build darwin

package darwin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/openovax/syskit/internal/domain"
)

func TestProcFDInfoLayout(t *testing.T) {
	var fd procFDInfo
	if unsafe.Sizeof(fd) != 8 || unsafe.Offsetof(fd.proc_fdtype) != 4 {
		t.Fatalf("proc_fdinfo layout: size=%d type=%d, want size=8 type=4", unsafe.Sizeof(fd), unsafe.Offsetof(fd.proc_fdtype))
	}

	var bsd procBSDInfo
	if unsafe.Sizeof(bsd) != 136 || unsafe.Offsetof(bsd.pbi_comm) != 48 || unsafe.Offsetof(bsd.pbi_name) != 64 || unsafe.Offsetof(bsd.pbi_start_tvsec) != 120 || unsafe.Offsetof(bsd.pbi_start_tvusec) != 128 {
		t.Fatalf("proc_bsdinfo layout: size=%d comm=%d name=%d sec=%d usec=%d", unsafe.Sizeof(bsd), unsafe.Offsetof(bsd.pbi_comm), unsafe.Offsetof(bsd.pbi_name), unsafe.Offsetof(bsd.pbi_start_tvsec), unsafe.Offsetof(bsd.pbi_start_tvusec))
	}

	var file procFileInfo
	if unsafe.Sizeof(file) != 24 || unsafe.Offsetof(file.fi_offset) != 8 || unsafe.Offsetof(file.fi_type) != 16 || unsafe.Offsetof(file.fi_guardflags) != 20 {
		t.Fatalf("proc_fileinfo layout: size=%d offset=%d type=%d guard=%d", unsafe.Sizeof(file), unsafe.Offsetof(file.fi_offset), unsafe.Offsetof(file.fi_type), unsafe.Offsetof(file.fi_guardflags))
	}

	var stat vinfoStat
	if unsafe.Sizeof(stat) != 136 || unsafe.Offsetof(stat.vst_ino) != 8 || unsafe.Offsetof(stat.vst_atime) != 24 || unsafe.Offsetof(stat.vst_size) != 88 || unsafe.Offsetof(stat.vst_blksize) != 104 || unsafe.Offsetof(stat.vst_qspare) != 120 {
		t.Fatalf("vinfo_stat layout: size=%d ino=%d atime=%d size=%d blksize=%d qspare=%d", unsafe.Sizeof(stat), unsafe.Offsetof(stat.vst_ino), unsafe.Offsetof(stat.vst_atime), unsafe.Offsetof(stat.vst_size), unsafe.Offsetof(stat.vst_blksize), unsafe.Offsetof(stat.vst_qspare))
	}

	var vnode vnodeInfo
	if unsafe.Sizeof(vnode) != 152 || unsafe.Offsetof(vnode.vi_type) != 136 || unsafe.Offsetof(vnode.vi_pad) != 140 || unsafe.Offsetof(vnode.vi_fsid) != 144 {
		t.Fatalf("vnode_info layout: size=%d type=%d pad=%d fsid=%d", unsafe.Sizeof(vnode), unsafe.Offsetof(vnode.vi_type), unsafe.Offsetof(vnode.vi_pad), unsafe.Offsetof(vnode.vi_fsid))
	}

	var path vnodeInfoPath
	if unsafe.Sizeof(path) != 1176 || unsafe.Offsetof(path.Path) != 152 {
		t.Fatalf("vnode_info_path layout: size=%d path=%d", unsafe.Sizeof(path), unsafe.Offsetof(path.Path))
	}

	var withPath vnodeFDInfoWithPath
	if unsafe.Sizeof(withPath) != 1200 || unsafe.Offsetof(withPath.pvip) != 24 || unsafe.Offsetof(withPath.pvip.Path) != 152 {
		t.Fatalf("vnode_fdinfowithpath layout: size=%d pvip=%d path-within-pvip=%d", unsafe.Sizeof(withPath), unsafe.Offsetof(withPath.pvip), unsafe.Offsetof(withPath.pvip.Path))
	}
}

func TestDarwinProviderListsVNodeAndSocket(t *testing.T) {
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds: []procFDInfo{
			{proc_fd: 3, proc_fdtype: proxFdTypeVnode},
			{proc_fd: 4, proc_fdtype: proxFdTypeSocket},
		},
		vnodes: map[int32]vnodeFDInfoWithPath{
			3: {pfi: procFileInfo{fi_openflags: 3}, pvip: vnodeInfoPath{Path: pathBuffer("/tmp/demo")}},
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	wantFiles := []domain.FileOwner{{
		PID:    7,
		Path:   "/tmp/demo",
		FD:     "3",
		Access: "read-write",
	}}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Fatalf("files = %#v, want %#v", files, wantFiles)
	}

	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	wantHandles := []domain.Handle{
		{PID: 7, Type: "file", Name: "/tmp/demo", HandleID: "3"},
		{PID: 7, Type: "socket", HandleID: "4"},
	}
	if !reflect.DeepEqual(handles, wantHandles) {
		t.Fatalf("handles = %#v, want %#v", handles, wantHandles)
	}
	if got := lib.vnodeLookups(); !reflect.DeepEqual(got, []int32{3, 3}) {
		t.Fatalf("vnode lookups = %v, want FD 3 once for each public scan", got)
	}
}

// A PID that answered the listing with ESRCH had already exited: a
// whole-machine scan skips it instead of warning, while a scan of that PID
// alone still answers "no such process".
func TestDarwinWholeScanSkipsPIDGoneBeforeFirstRead(t *testing.T) {
	lib := &fakeLibproc{
		identity:      processIdentity{7, 11},
		identityErr:   syscall.ESRCH,
		identityErrAt: map[int32]int{2: 1},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{2, 7}, nil })
	owners, err := provider.FindFileOwners(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("whole scan reported a PID that ended: %v", err)
	}
	if len(owners) != 0 {
		t.Fatalf("owners = %#v, want none", owners)
	}

	direct := newResourceProvider(&fakeLibproc{
		identityErr:   syscall.ESRCH,
		identityErrAt: map[int32]int{2: 1},
	}, func(context.Context) ([]int32, error) { return []int32{2}, nil })
	if _, err := direct.FindProcessFiles(context.Background(), 2); !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("direct scan error = %v, want process not found", err)
	}
}

func TestDarwinProviderMapsHandleTypesAndSortsFDs(t *testing.T) {
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds: []procFDInfo{
			{proc_fd: 99, proc_fdtype: 99},
			{proc_fd: 11, proc_fdtype: proxFdTypeNexus},
			{proc_fd: 10, proc_fdtype: proxFdTypeChannel},
			{proc_fd: 9, proc_fdtype: proxFdTypeNetPolicy},
			{proc_fd: 7, proc_fdtype: proxFdTypeFSEvents},
			{proc_fd: 6, proc_fdtype: proxFdTypePipe},
			{proc_fd: 5, proc_fdtype: proxFdTypeKqueue},
			{proc_fd: 4, proc_fdtype: proxFdTypePSem},
			{proc_fd: 3, proc_fdtype: proxFdTypePShm},
			{proc_fd: 2, proc_fdtype: proxFdTypeSocket},
			{proc_fd: 0, proc_fdtype: proxFdTypeAtalk},
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := []string{"atalk", "socket", "shared_memory", "semaphore", "kqueue", "pipe", "fsevents", "netpolicy", "channel", "nexus", "unknown"}
	wantIDs := []string{"0", "2", "3", "4", "5", "6", "7", "9", "10", "11", "99"}
	if len(handles) != len(wantTypes) {
		t.Fatalf("handles = %#v, want %d entries", handles, len(wantTypes))
	}
	for i := range handles {
		if handles[i].PID != 7 || handles[i].Process != "" || handles[i].Name != "" || handles[i].Type != wantTypes[i] || handles[i].HandleID != wantIDs[i] {
			t.Errorf("handle %d = %#v, want PID=7 type=%q ID=%q and empty process/name", i, handles[i], wantTypes[i], wantIDs[i])
		}
	}
	if got := lib.vnodeLookups(); len(got) != 0 {
		t.Fatalf("non-vnode scan performed path lookups: %v", got)
	}
}

func TestDarwinProviderKeepsEmptyPathVNodeHandle(t *testing.T) {
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if err != nil || len(files) != 0 {
		t.Fatalf("files = %#v, %v; want complete empty result", files, err)
	}
	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Handle{{PID: 7, Type: "file", HandleID: "3"}}
	if !reflect.DeepEqual(handles, want) {
		t.Fatalf("handles = %#v, want %#v", handles, want)
	}
}

func TestNativeLibprocUsesProcFlavorsAndFullBuffers(t *testing.T) {
	var errnoValue int32
	lib := &nativeLibproc{
		procPidInfo: func(pid, flavor int32, arg uint64, buffer unsafe.Pointer, size int32) int32 {
			if pid != 7 || flavor != procPIDTBSDInfo || arg != 0 || buffer == nil || size != 136 {
				t.Errorf("identity call: pid=%d flavor=%d arg=%d buffer=%p size=%d", pid, flavor, arg, buffer, size)
				return 0
			}
			info := (*procBSDInfo)(buffer)
			info.pbi_start_tvsec = 7
			info.pbi_start_tvusec = 11
			return 136
		},
		procPidFDInfo: func(pid, fd, flavor int32, buffer unsafe.Pointer, size int32) int32 {
			if pid != 7 || fd != 3 || flavor != procPIDFDVNodePathInfo || buffer == nil || size != 1200 {
				t.Errorf("vnode call: pid=%d fd=%d flavor=%d buffer=%p size=%d", pid, fd, flavor, buffer, size)
				return 0
			}
			info := (*vnodeFDInfoWithPath)(buffer)
			info.pfi.fi_openflags = 2
			info.pvip.Path = pathBuffer("/tmp/demo")
			return 1200
		},
		errno: func() *int32 { return &errnoValue },
	}

	identity, err := lib.processIdentity(context.Background(), 7)
	if err != nil || identity != (processIdentity{7, 11}) {
		t.Fatalf("identity = %#v, %v; want {7 11}", identity, err)
	}
	info, err := lib.fdVNodeInfo(context.Background(), 7, 3)
	if err != nil || info.pfi.fi_openflags != 2 || cString(info.pvip.Path) != "/tmp/demo" {
		t.Fatalf("vnode info = %#v, %v", info, err)
	}
}

func TestNativeLibprocListFDsUsesTwoCallsAndTruncatesToActualReturn(t *testing.T) {
	tests := []struct {
		name      string
		probe     int32
		actual    int32
		fill      []procFDInfo
		want      []procFDInfo
		wantCalls int32
	}{
		{
			name:      "short_read",
			probe:     24,
			actual:    16,
			fill:      []procFDInfo{{proc_fd: 2}, {proc_fd: 3}, {proc_fd: 10}},
			want:      []procFDInfo{{proc_fd: 2}, {proc_fd: 3}},
			wantCalls: 2,
		},
		{
			name:      "return_larger_than_buffer",
			probe:     16,
			actual:    24,
			fill:      []procFDInfo{{proc_fd: 2}, {proc_fd: 3}},
			want:      []procFDInfo{{proc_fd: 2}, {proc_fd: 3}},
			wantCalls: 2,
		},
		{
			name:      "zero_fds",
			probe:     0,
			actual:    0,
			want:      []procFDInfo{},
			wantCalls: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errnoValue int32
			var calls int32
			lib := &nativeLibproc{
				procPidInfo: func(pid, flavor int32, arg uint64, buffer unsafe.Pointer, size int32) int32 {
					calls++
					if pid != 7 || flavor != procPIDListFDs || arg != 0 {
						t.Errorf("call %d: pid=%d flavor=%d arg=%d", calls, pid, flavor, arg)
					}
					if calls == 1 {
						if buffer != nil || size != 0 {
							t.Errorf("probe buffer=%p size=%d, want nil/0", buffer, size)
						}
						return tt.probe
					}
					if size != tt.probe {
						t.Errorf("fetch size=%d, want probe result %d", size, tt.probe)
					}
					if size > 0 {
						if buffer == nil {
							t.Error("fetch buffer is nil")
							return 0
						}
						capacity := int(size) / int(unsafe.Sizeof(procFDInfo{}))
						destination := unsafe.Slice((*procFDInfo)(buffer), capacity)
						copy(destination, tt.fill)
					}
					return tt.actual
				},
				errno: func() *int32 { return &errnoValue },
			}

			got, err := lib.listFDs(context.Background(), 7)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("fds = %#v, want %#v", got, tt.want)
			}
			if calls != tt.wantCalls {
				t.Fatalf("native calls = %d, want %d", calls, tt.wantCalls)
			}
		})
	}
}

func TestNativeLibprocListFDsRejectsInvalidReturns(t *testing.T) {
	tests := []struct {
		name      string
		probe     int32
		actual    int32
		wantCalls int32
	}{
		{name: "negative_probe_without_errno", probe: -1, wantCalls: 1},
		{name: "misaligned_probe", probe: 7, wantCalls: 1},
		{name: "negative_fetch_without_errno", probe: 16, actual: -1, wantCalls: 2},
		{name: "misaligned_fetch", probe: 16, actual: 15, wantCalls: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var errnoValue int32
			var calls int32
			lib := &nativeLibproc{
				procPidInfo: func(int32, int32, uint64, unsafe.Pointer, int32) int32 {
					calls++
					if calls == 1 {
						return tt.probe
					}
					return tt.actual
				},
				errno: func() *int32 { return &errnoValue },
			}
			got, err := lib.listFDs(context.Background(), 7)
			if err == nil || got != nil {
				t.Fatalf("fds = %#v, %v; want nil and an error", got, err)
			}
			if calls != tt.wantCalls {
				t.Fatalf("native calls = %d, want %d", calls, tt.wantCalls)
			}
		})
	}
}

func TestNativeLibprocClearsAndCapturesErrno(t *testing.T) {
	t.Run("success_clears_stale_errno", func(t *testing.T) {
		errnoValue := int32(syscall.EINVAL)
		lib := &nativeLibproc{
			procPidInfo: func(int32, int32, uint64, unsafe.Pointer, int32) int32 {
				return 136
			},
			errno: func() *int32 { return &errnoValue },
		}
		if _, err := lib.processIdentity(context.Background(), 7); err != nil {
			t.Fatalf("stale errno leaked into successful call: %v", err)
		}
	})

	t.Run("failure_preserves_eacces", func(t *testing.T) {
		errnoValue := int32(0)
		lib := &nativeLibproc{
			procPidInfo: func(int32, int32, uint64, unsafe.Pointer, int32) int32 {
				errnoValue = int32(syscall.EACCES)
				return -1
			},
			errno: func() *int32 { return &errnoValue },
		}
		if _, err := lib.processIdentity(context.Background(), 7); !errors.Is(err, syscall.EACCES) {
			t.Fatalf("error = %v, want EACCES", err)
		}
	})

	t.Run("nil_errno_pointer_does_not_call_proc", func(t *testing.T) {
		called := false
		lib := &nativeLibproc{
			procPidInfo: func(int32, int32, uint64, unsafe.Pointer, int32) int32 {
				called = true
				return -1
			},
			errno: func() *int32 { return nil },
		}
		if _, err := lib.listFDs(context.Background(), 7); err == nil || called {
			t.Fatalf("error = %v, proc called = %v; want an error and no proc call", err, called)
		}
	})
}

func TestNativeLibprocListFDsHonorsCancellationBetweenCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var errnoValue int32
	calls := 0
	lib := &nativeLibproc{
		procPidInfo: func(int32, int32, uint64, unsafe.Pointer, int32) int32 {
			calls++
			cancel()
			return 16
		},
		errno: func() *int32 { return &errnoValue },
	}
	fds, err := lib.listFDs(ctx, 7)
	if fds != nil || !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("fds = %#v, error = %v, calls = %d; want nil, context.Canceled, and one call", fds, err, calls)
	}
}

func TestDarwinProviderClassifiesIdentityAndListErrors(t *testing.T) {
	tests := []struct {
		name     string
		stage    string
		err      error
		sentinel error
	}{
		{name: "identity_eacces", stage: "identity", err: syscall.EACCES, sentinel: domain.ErrPermissionDenied},
		{name: "identity_eperm", stage: "identity", err: syscall.EPERM, sentinel: domain.ErrPermissionDenied},
		{name: "identity_esrch", stage: "identity", err: syscall.ESRCH, sentinel: domain.ErrProcessNotFound},
		{name: "list_eacces", stage: "list", err: syscall.EACCES, sentinel: domain.ErrPermissionDenied},
		{name: "list_esrch", stage: "list", err: syscall.ESRCH, sentinel: domain.ErrProcessNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lib := &fakeLibproc{identity: processIdentity{7, 11}, fds: []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}}}
			if tt.stage == "identity" {
				lib.identityErr = tt.err
				lib.identityErrAt = map[int32]int{7: 1}
			} else {
				lib.listErr = tt.err
			}
			provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })
			files, err := provider.FindProcessFiles(context.Background(), 7)
			if len(files) != 0 || !errors.Is(err, tt.sentinel) || !errors.Is(err, tt.err) {
				t.Fatalf("files = %#v, error = %v; want no data, %v, and %v", files, err, tt.sentinel, tt.err)
			}
			if errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("error = %v, want no empty partial result", err)
			}
		})
	}
}

func TestDarwinProviderPathFailureRetainsHandleAndConfirmedFiles(t *testing.T) {
	pathErr := syscall.EACCES
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds: []procFDInfo{
			{proc_fd: 10, proc_fdtype: proxFdTypeVnode},
			{proc_fd: 2, proc_fdtype: proxFdTypeVnode},
			{proc_fd: 4, proc_fdtype: proxFdTypeVnode},
		},
		vnodes: map[int32]vnodeFDInfoWithPath{
			2:  {pvip: vnodeInfoPath{Path: pathBuffer("/tmp/two")}},
			10: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer("/tmp/ten")}},
		},
		vnodeErrors: map[darwinVNodeKey]error{{7, 4}: pathErr},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, pathErr) {
		t.Fatalf("files error = %v, want partial classified EACCES", err)
	}
	if got := darwinFileFDs(files); !reflect.DeepEqual(got, []string{"2", "10"}) {
		t.Fatalf("file FDs = %v, want [2 10]", got)
	}

	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, pathErr) {
		t.Fatalf("handles error = %v, want partial EACCES", err)
	}
	want := []domain.Handle{
		{PID: 7, Type: "file", Name: "/tmp/two", HandleID: "2"},
		{PID: 7, Type: "file", HandleID: "4"},
		{PID: 7, Type: "file", Name: "/tmp/ten", HandleID: "10"},
	}
	if !reflect.DeepEqual(handles, want) {
		t.Fatalf("handles = %#v, want %#v", handles, want)
	}
}

func TestDarwinProviderPathFailuresWithoutRequestedRowsAreNotPartial(t *testing.T) {
	pathErr := syscall.EACCES
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds: []procFDInfo{
			{proc_fd: 2, proc_fdtype: proxFdTypeSocket},
			{proc_fd: 4, proc_fdtype: proxFdTypeVnode},
		},
		vnodeErrors: map[darwinVNodeKey]error{{7, 4}: pathErr},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if len(files) != 0 || !errors.Is(err, pathErr) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, %v; want no files and underlying error without partial", files, err)
	}
	owners, err := provider.FindFileOwners(context.Background(), "/tmp/demo")
	if len(owners) != 0 || !errors.Is(err, pathErr) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, %v; want no owners and underlying error without partial", owners, err)
	}
	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, pathErr) || len(handles) != 2 {
		t.Fatalf("handles = %#v, %v; want two retained handles and partial error", handles, err)
	}
}

func TestDarwinProviderIdentityChangeDiscardsDirectResults(t *testing.T) {
	for _, method := range []string{"files", "handles"} {
		for _, change := range []struct {
			name string
			end  processIdentity
		}{
			{name: "seconds", end: processIdentity{8, 11}},
			{name: "microseconds", end: processIdentity{7, 12}},
		} {
			t.Run(method+"_"+change.name, func(t *testing.T) {
				lib := &fakeLibproc{
					identitiesByPID: map[int32][]processIdentity{7: {{7, 11}, change.end}},
					fds:             []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
					vnodes:          map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer("/tmp/demo")}}},
				}
				provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })
				var count int
				var err error
				if method == "files" {
					data, callErr := provider.FindProcessFiles(context.Background(), 7)
					count, err = len(data), callErr
				} else {
					data, callErr := provider.ListProcessHandles(context.Background(), 7)
					count, err = len(data), callErr
				}
				if count != 0 || !errors.Is(err, domain.ErrProcessNotFound) || errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("count = %d, error = %v; want no data and ErrProcessNotFound", count, err)
				}
			})
		}
	}
}

func TestDarwinProviderIdentityChangeDiagnosticIncludesMicroseconds(t *testing.T) {
	lib := &fakeLibproc{
		identitiesByPID: map[int32][]processIdentity{7: {{7, 11}, {7, 12}}},
		fds:             []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes:          map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer("/tmp/demo")}}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if len(files) != 0 || !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("files = %#v, error = %v; want no data and ErrProcessNotFound", files, err)
	}
	if !strings.Contains(err.Error(), "7.000011") || !strings.Contains(err.Error(), "7.000012") {
		t.Fatalf("identity change diagnostic = %q, want full identities 7.000011 and 7.000012", err)
	}
}

func TestDarwinProviderIdentityChangeSkipsPIDInWholeSystemScan(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	writeDarwinTestFile(t, target)
	lib := &fakeLibproc{
		identity:        processIdentity{7, 11},
		identitiesByPID: map[int32][]processIdentity{2: {{7, 11}, {8, 11}}},
		fdsByPID: map[int32][]procFDInfo{
			2:  {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
			10: {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		},
		vnodesByPID: map[int32]map[int32]vnodeFDInfoWithPath{
			2:  {3: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
			10: {3: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{10, 2}, nil })

	owners, err := provider.FindFileOwners(context.Background(), target)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("owners error = %v, want partial ErrProcessNotFound", err)
	}
	want := []domain.FileOwner{{PID: 10, Path: target, FD: "3", Access: "read"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want only confirmed PID 10: %#v", owners, want)
	}
}

func TestDarwinProviderEndIdentityESRCHRetainsConfirmedPartialData(t *testing.T) {
	lib := &fakeLibproc{
		identity:      processIdentity{7, 11},
		identityErr:   syscall.ESRCH,
		identityErrAt: map[int32]int{7: 2},
		fds:           []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes:        map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer("/tmp/demo")}}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("files error = %v, want partial ErrProcessNotFound preserving ESRCH", err)
	}
	if len(files) != 1 || files[0].FD != "3" {
		t.Fatalf("files = %#v, want confirmed FD 3", files)
	}
}

func TestDarwinProviderWholeSystemPermissionAggregation(t *testing.T) {
	query := filepath.Join(t.TempDir(), "missing")

	t.Run("all_denied_preserves_errors_without_partial", func(t *testing.T) {
		lib := &fakeLibproc{
			identity:     processIdentity{7, 11},
			listErrByPID: map[int32]error{2: syscall.EACCES, 10: syscall.EPERM},
		}
		provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{10, 2}, nil })
		owners, err := provider.FindFileOwners(context.Background(), query)
		if len(owners) != 0 || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, syscall.EACCES) || !errors.Is(err, syscall.EPERM) {
			t.Fatalf("owners = %#v, error = %v; want no data and both classified errno causes", owners, err)
		}
		if errors.Is(err, domain.ErrPartialResult) {
			t.Fatalf("error = %v, want no empty partial result", err)
		}
	})

	t.Run("clean_pid_without_owners_makes_failures_partial", func(t *testing.T) {
		lib := &fakeLibproc{
			identity:     processIdentity{7, 11},
			listErrByPID: map[int32]error{2: syscall.EACCES, 10: syscall.EPERM},
			fdsByPID:     map[int32][]procFDInfo{7: {{proc_fd: 2, proc_fdtype: proxFdTypeSocket}}},
		}
		provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{10, 7, 2}, nil })
		owners, err := provider.FindFileOwners(context.Background(), query)
		if len(owners) != 0 || !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, syscall.EACCES) || !errors.Is(err, syscall.EPERM) {
			t.Fatalf("owners = %#v, error = %v; want empty partial classified result", owners, err)
		}
	})

	t.Run("confirmed_owner_makes_failures_partial", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "target")
		writeDarwinTestFile(t, target)
		lib := &fakeLibproc{
			identity:     processIdentity{7, 11},
			listErrByPID: map[int32]error{2: syscall.EACCES},
			fdsByPID:     map[int32][]procFDInfo{7: {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}}},
			vnodes:       map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
		}
		provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7, 2}, nil })
		owners, err := provider.FindFileOwners(context.Background(), target)
		if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, syscall.EACCES) {
			t.Fatalf("owners error = %v, want partial classified EACCES", err)
		}
		if len(owners) != 1 || owners[0].PID != 7 {
			t.Fatalf("owners = %#v, want confirmed PID 7", owners)
		}
	})
}

func TestDarwinProviderNormalizesPIDOrder(t *testing.T) {
	query := filepath.Join(t.TempDir(), "missing")
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fdsByPID: map[int32][]procFDInfo{
			2:  {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
			10: {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		},
		vnodes: map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer(query)}}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{10, 0, -4, 2}, nil })
	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if got := darwinOwnerPIDs(owners); !reflect.DeepEqual(got, []int32{2, 10}) {
		t.Fatalf("owner PIDs = %v, want [2 10]", got)
	}
}

func TestDarwinProviderClassifiesPIDListerPermission(t *testing.T) {
	provider := newResourceProvider(&fakeLibproc{}, func(context.Context) ([]int32, error) { return nil, syscall.EACCES })
	owners, err := provider.FindFileOwners(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if owners != nil || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("owners = %#v, error = %v; want nil and classified EACCES", owners, err)
	}
}

func TestDarwinProviderFindFileOwnersMatchesSymlinkAndHardLink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	realPath := filepath.Join(dir, "real")
	hardPath := filepath.Join(dir, "hard")
	linkPath := filepath.Join(dir, "link")
	otherPath := filepath.Join(dir, "other")
	writeDarwinTestFile(t, realPath)
	writeDarwinTestFile(t, otherPath)
	if err := os.Link(realPath, hardPath); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := os.Symlink(realPath, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fdsByPID: map[int32][]procFDInfo{
			10: {{proc_fd: 10, proc_fdtype: proxFdTypeVnode}},
			2:  {{proc_fd: 2, proc_fdtype: proxFdTypeVnode}},
			7:  {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		},
		vnodesByPID: map[int32]map[int32]vnodeFDInfoWithPath{
			10: {10: {pfi: procFileInfo{fi_openflags: 3}, pvip: vnodeInfoPath{Path: pathBuffer(hardPath)}}},
			2:  {2: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(realPath)}}},
			7:  {3: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(otherPath)}}},
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{10, 2, 7}, nil })

	for _, query := range []string{linkPath, hardPath} {
		t.Run(filepath.Base(query), func(t *testing.T) {
			owners, err := provider.FindFileOwners(context.Background(), query)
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

func TestDarwinProviderExistingQueryDoesNotFallBackAfterCandidateRemoval(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "target")
	writeDarwinTestFile(t, target)
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes:   map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) {
		if err := os.Remove(target); err != nil {
			return nil, err
		}
		return []int32{7}, nil
	})

	owners, err := provider.FindFileOwners(context.Background(), target)
	if len(owners) != 0 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owners = %#v, error = %v; want no owners and an error preserving os.ErrNotExist", owners, err)
	}
}

func TestDarwinProviderMissingQueryUsesCleanedAbsolutePath(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	query := filepath.Join(dir, "missing")
	candidate := dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + "missing"
	other := filepath.Join(dir, "other")
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fdsByPID: map[int32][]procFDInfo{
			2: {{proc_fd: 2, proc_fdtype: proxFdTypeVnode}},
			3: {{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		},
		vnodesByPID: map[int32]map[int32]vnodeFDInfoWithPath{
			2: {2: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(candidate)}}},
			3: {3: {pfi: procFileInfo{fi_openflags: 1}, pvip: vnodeInfoPath{Path: pathBuffer(other)}}},
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{3, 2}, nil })
	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.FileOwner{{PID: 2, Path: candidate, FD: "2", Access: "read"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want %#v", owners, want)
	}
}

func TestDarwinProviderCancellationReturnsNoData(t *testing.T) {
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
			return context.WithDeadline(context.Background(), timeNowMinusSecond())
		}, want: context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lib := &fakeLibproc{identity: processIdentity{7, 11}, fds: []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}}}
			listerCalls := 0
			provider := newResourceProvider(lib, func(context.Context) ([]int32, error) {
				listerCalls++
				return []int32{7}, nil
			})
			ctx, cancel := tt.ctx()
			defer cancel()
			assertDarwinProviderCancellation(t, provider, ctx, filepath.Join(t.TempDir(), "missing"), 7, tt.want)
			identityCalls, listCalls, _ := lib.callCounts()
			if listerCalls != 0 || identityCalls != 0 || listCalls != 0 {
				t.Fatalf("pre-canceled call performed work: pids=%d identity=%d list=%d", listerCalls, identityCalls, listCalls)
			}
		})
	}
}

func TestDarwinProviderQueryPreparationYieldsToCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queryCtx := &cancelOnSecondErrCheckContext{Context: ctx, cancel: cancel}
	listerCalls := 0
	provider := newResourceProvider(&fakeLibproc{}, func(context.Context) ([]int32, error) {
		listerCalls++
		return []int32{7}, nil
	})
	owners, err := provider.FindFileOwners(queryCtx, "invalid\x00query")
	if owners != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, error = %v; want nil and context.Canceled", owners, err)
	}
	if listerCalls != 0 {
		t.Fatalf("PID lister called %d times after query cancellation", listerCalls)
	}
}

func TestDarwinProviderCancellationDuringFDScanReturnsNoData(t *testing.T) {
	for _, method := range []string{"files", "handles", "owners"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			target := filepath.Join(t.TempDir(), "target")
			lib := &fakeLibproc{
				identity: processIdentity{7, 11},
				fds: []procFDInfo{
					{proc_fd: 2, proc_fdtype: proxFdTypeVnode},
					{proc_fd: 4, proc_fdtype: proxFdTypeVnode},
				},
				vnodes: map[int32]vnodeFDInfoWithPath{
					2: {pvip: vnodeInfoPath{Path: pathBuffer(target)}},
					4: {pvip: vnodeInfoPath{Path: pathBuffer(target)}},
				},
				beforeVNode: func(_ int32, fd int32) {
					if fd == 4 {
						cancel()
					}
				},
			}
			provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })
			assertDarwinProviderCancellation(t, provider, ctx, target, 7, context.Canceled)
		})
	}
}

func TestDarwinProviderCancellationAfterEndIdentityReturnsNoData(t *testing.T) {
	for _, method := range []string{"files", "handles"} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			lib := &fakeLibproc{
				identity: processIdentity{7, 11},
				fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
				vnodes:   map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer("/tmp/demo")}}},
				beforeIdentity: func(_ int32, call int) {
					if call == 2 {
						cancel()
					}
				},
			}
			provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })
			if method == "files" {
				files, err := provider.FindProcessFiles(ctx, 7)
				if files != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("files = %#v, error = %v; want nil and context.Canceled", files, err)
				}
				return
			}
			handles, err := provider.ListProcessHandles(ctx, 7)
			if handles != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("handles = %#v, error = %v; want nil and context.Canceled", handles, err)
			}
		})
	}
}

func TestDarwinProviderCancellationDuringPIDLoopReturnsNoData(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	target := filepath.Join(t.TempDir(), "target")
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes:   map[int32]vnodeFDInfoWithPath{3: {pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
		beforeIdentity: func(pid int32, _ int) {
			if pid == 10 {
				cancel()
			}
		},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{2, 10}, nil })
	owners, err := provider.FindFileOwners(ctx, target)
	if owners != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, error = %v; want nil and context.Canceled", owners, err)
	}
}

func TestDarwinProviderCancellationAfterPIDListingReturnsNoData(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lib := &fakeLibproc{identity: processIdentity{7, 11}}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) {
		cancel()
		return []int32{7}, nil
	})
	owners, err := provider.FindFileOwners(ctx, filepath.Join(t.TempDir(), "missing"))
	if owners != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("owners = %#v, error = %v; want nil and context.Canceled", owners, err)
	}
	identityCalls, listCalls, _ := lib.callCounts()
	if identityCalls != 0 || listCalls != 0 {
		t.Fatalf("canceled PID list continued scanning: identity=%d list=%d", identityCalls, listCalls)
	}
}

func TestDarwinProviderCanBeSharedByConcurrentScans(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes:   map[int32]vnodeFDInfoWithPath{3: {pfi: procFileInfo{fi_openflags: 2}, pvip: vnodeInfoPath{Path: pathBuffer(target)}}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	const scans = 24
	errs := make(chan error, scans)
	var wg sync.WaitGroup
	wg.Add(scans)
	for i := 0; i < scans; i++ {
		go func(index int) {
			defer wg.Done()
			switch index % 3 {
			case 0:
				files, err := provider.FindProcessFiles(context.Background(), 7)
				if err != nil || len(files) != 1 || files[0].FD != "3" || files[0].Path != target {
					errs <- errors.New("concurrent file scan returned incorrect data")
				}
			case 1:
				handles, err := provider.ListProcessHandles(context.Background(), 7)
				if err != nil || len(handles) != 1 || handles[0].HandleID != "3" || handles[0].Type != "file" {
					errs <- errors.New("concurrent handle scan returned incorrect data")
				}
			case 2:
				owners, err := provider.FindFileOwners(context.Background(), target)
				if err != nil || len(owners) != 1 || owners[0].PID != 7 {
					errs <- errors.New("concurrent owner scan returned incorrect data")
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func pathBuffer(value string) [1024]int8 {
	var buffer [1024]int8
	for i := 0; i < len(value) && i < len(buffer); i++ {
		buffer[i] = int8(value[i])
	}
	return buffer
}

func cString(buffer [1024]int8) string {
	length := 0
	for length < len(buffer) && buffer[length] != 0 {
		length++
	}
	bytes := make([]byte, length)
	for i := 0; i < length; i++ {
		bytes[i] = byte(buffer[i])
	}
	return string(bytes)
}

type darwinVNodeKey struct {
	pid int32
	fd  int32
}

type fakeLibproc struct {
	mu sync.Mutex

	identity        processIdentity
	identities      []processIdentity
	identitiesByPID map[int32][]processIdentity
	identityErr     error
	identityErrAt   map[int32]int

	fds          []procFDInfo
	fdsByPID     map[int32][]procFDInfo
	listErr      error
	listErrByPID map[int32]error

	vnodes         map[int32]vnodeFDInfoWithPath
	vnodesByPID    map[int32]map[int32]vnodeFDInfoWithPath
	vnodeErr       error
	vnodeErrors    map[darwinVNodeKey]error
	beforeIdentity func(int32, int)
	beforeListFDs  func(int32)
	beforeVNode    func(int32, int32)

	identityCalls      int
	identityCallsByPID map[int32]int
	listFDCalls        int
	vnodeFDs           []int32
}

func (f *fakeLibproc) processIdentity(_ context.Context, pid int32) (processIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.identityCalls++
	if f.identityCallsByPID == nil {
		f.identityCallsByPID = make(map[int32]int)
	}
	f.identityCallsByPID[pid]++
	call := f.identityCallsByPID[pid]
	if f.beforeIdentity != nil {
		f.beforeIdentity(pid, call)
	}
	if f.identityErr != nil && f.identityErrAt[pid] == call {
		return processIdentity{}, f.identityErr
	}
	sequence := f.identitiesByPID[pid]
	if sequence == nil {
		sequence = f.identities
	}
	if len(sequence) > 0 {
		index := call - 1
		if index >= len(sequence) {
			index = len(sequence) - 1
		}
		return sequence[index], nil
	}
	return f.identity, nil
}

func (f *fakeLibproc) listFDs(_ context.Context, pid int32) ([]procFDInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listFDCalls++
	if f.beforeListFDs != nil {
		f.beforeListFDs(pid)
	}
	if err := f.listErrByPID[pid]; err != nil {
		return nil, err
	}
	if f.listErr != nil {
		return nil, f.listErr
	}
	fds := f.fdsByPID[pid]
	if fds == nil {
		fds = f.fds
	}
	return append([]procFDInfo(nil), fds...), nil
}

func (f *fakeLibproc) fdVNodeInfo(_ context.Context, pid int32, fd int32) (vnodeFDInfoWithPath, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vnodeFDs = append(f.vnodeFDs, fd)
	if f.beforeVNode != nil {
		f.beforeVNode(pid, fd)
	}
	key := darwinVNodeKey{pid: pid, fd: fd}
	if err := f.vnodeErrors[key]; err != nil {
		return vnodeFDInfoWithPath{}, err
	}
	if f.vnodeErr != nil {
		return vnodeFDInfoWithPath{}, f.vnodeErr
	}
	if info, ok := f.vnodesByPID[pid][fd]; ok {
		return info, nil
	}
	return f.vnodes[fd], nil
}

func (f *fakeLibproc) vnodeLookups() []int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int32(nil), f.vnodeFDs...)
}

func (f *fakeLibproc) callCounts() (identity, list, vnode int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.identityCalls, f.listFDCalls, len(f.vnodeFDs)
}

func assertDarwinProviderCancellation(t *testing.T, provider *ResourceProvider, ctx context.Context, query string, pid int32, want error) {
	t.Helper()
	files, err := provider.FindProcessFiles(ctx, pid)
	if files != nil || !errors.Is(err, want) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, error = %v; want nil and %v", files, err, want)
	}
	handles, err := provider.ListProcessHandles(ctx, pid)
	if handles != nil || !errors.Is(err, want) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("handles = %#v, error = %v; want nil and %v", handles, err, want)
	}
	owners, err := provider.FindFileOwners(ctx, query)
	if owners != nil || !errors.Is(err, want) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, error = %v; want nil and %v", owners, err, want)
	}
}

func darwinFileFDs(files []domain.FileOwner) []string {
	fds := make([]string, len(files))
	for i := range files {
		fds[i] = files[i].FD
	}
	return fds
}

func darwinOwnerPIDs(owners []domain.FileOwner) []int32 {
	pids := make([]int32, len(owners))
	for i := range owners {
		pids[i] = owners[i].PID
	}
	return pids
}

func writeDarwinTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// vnodeStatFor is the identity libproc reports for the file at path.
func vnodeStatFor(t *testing.T, path string) vinfoStat {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	system, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat %s has no syscall.Stat_t", path)
	}
	return vinfoStat{vst_dev: uint32(system.Dev), vst_ino: uint64(system.Ino)}
}

// The descriptor's vnode identity, not its path, says which file it holds: a
// file renamed or unlinked while open still matches the queried file, while
// statting the stored path found nothing.
func TestDarwinProviderMatchesByVNodeIdentityNotPath(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	writeDarwinTestFile(t, target)
	oldPath := filepath.Join(dir, "old-name")
	lib := &fakeLibproc{
		identity: processIdentity{7, 11},
		fds:      []procFDInfo{{proc_fd: 3, proc_fdtype: proxFdTypeVnode}},
		vnodes: map[int32]vnodeFDInfoWithPath{3: {
			pfi: procFileInfo{fi_openflags: 1},
			pvip: vnodeInfoPath{
				vi:   vnodeInfo{vi_stat: vnodeStatFor(t, target)},
				Path: pathBuffer(oldPath),
			},
		}},
	}
	provider := newResourceProvider(lib, func(context.Context) ([]int32, error) { return []int32{7}, nil })

	owners, err := provider.FindFileOwners(context.Background(), target)
	if err != nil {
		t.Fatalf("owners error = %v", err)
	}
	want := []domain.FileOwner{{PID: 7, Path: oldPath, FD: "3", Access: "read"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want %#v", owners, want)
	}
}

func timeNowMinusSecond() time.Time {
	return time.Now().Add(-time.Second)
}

func TestDarwinAccessNamesTheKernelAccessBits(t *testing.T) {
	// libproc's fi_openflags carries FREAD/FWRITE, not the O_* values:
	// a read-only descriptor is 1, not 0. Checked against lsof on a real
	// machine, where a shell's `exec 3<file` read-only descriptor reports
	// fi_openflags 1 and lsof's MODE column shows 3r.
	tests := []struct {
		flags uint32
		want  string
	}{
		{0, ""},
		{1, "read"},
		{2, "write"},
		{3, "read-write"},
	}
	for _, tt := range tests {
		if got := darwinAccess(tt.flags); got != tt.want {
			t.Errorf("darwinAccess(%d) = %q, want %q", tt.flags, got, tt.want)
		}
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
