//go:build darwin

package darwin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
	gprocess "github.com/shirou/gopsutil/v4/process"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/common"
	"github.com/openovax/syskit/internal/ports"
)

const (
	procPIDListFDs         int32 = 1
	procPIDTBSDInfo        int32 = 3
	procPIDFDVNodePathInfo int32 = 2

	proxFdTypeAtalk     uint32 = 0
	proxFdTypeVnode     uint32 = 1
	proxFdTypeSocket    uint32 = 2
	proxFdTypePShm      uint32 = 3
	proxFdTypePSem      uint32 = 4
	proxFdTypeKqueue    uint32 = 5
	proxFdTypePipe      uint32 = 6
	proxFdTypeFSEvents  uint32 = 7
	proxFdTypeNetPolicy uint32 = 9
	proxFdTypeChannel   uint32 = 10
	proxFdTypeNexus     uint32 = 11
)

type procBSDInfo struct {
	pbi_flags   uint32
	pbi_status  uint32
	pbi_xstatus uint32
	pbi_pid     uint32
	pbi_ppid    uint32
	pbi_uid     uint32
	pbi_gid     uint32
	pbi_ruid    uint32
	pbi_rgid    uint32
	pbi_svuid   uint32
	pbi_svgid   uint32
	rfu_1       uint32

	pbi_comm [16]int8
	pbi_name [32]int8

	pbi_nfiles uint32
	pbi_pgid   uint32
	pbi_pjobc  uint32
	e_tdev     uint32
	e_tpgid    uint32
	pbi_nice   int32

	pbi_start_tvsec  uint64
	pbi_start_tvusec uint64
}

type procFDInfo struct {
	proc_fd     int32
	proc_fdtype uint32
}

type procFileInfo struct {
	fi_openflags  uint32
	fi_status     uint32
	fi_offset     int64
	fi_type       int32
	fi_guardflags uint32
}

type vinfoStat struct {
	vst_dev   uint32
	vst_mode  uint16
	vst_nlink uint16
	vst_ino   uint64
	vst_uid   uint32
	vst_gid   uint32

	vst_atime         int64
	vst_atimensec     int64
	vst_mtime         int64
	vst_mtimensec     int64
	vst_ctime         int64
	vst_ctimensec     int64
	vst_birthtime     int64
	vst_birthtimensec int64

	vst_size    int64
	vst_blocks  int64
	vst_blksize int32
	vst_flags   uint32
	vst_gen     uint32
	vst_rdev    uint32
	vst_qspare  [2]int64
}

type fsid struct {
	Val [2]int32
}

type vnodeInfo struct {
	vi_stat vinfoStat
	vi_type int32
	vi_pad  int32
	vi_fsid fsid
}

type vnodeInfoPath struct {
	vi   vnodeInfo
	Path [1024]int8
}

type vnodeFDInfoWithPath struct {
	pfi  procFileInfo
	pvip vnodeInfoPath
}

type processIdentity struct {
	sec  uint64
	usec uint64
}

type procPIDInfoFunc func(int32, int32, uint64, unsafe.Pointer, int32) int32
type procPIDFDInfoFunc func(pid, fd, flavor int32, buffer unsafe.Pointer, size int32) int32
type errnoFunc func() *int32

type libproc interface {
	processIdentity(context.Context, int32) (processIdentity, error)
	listFDs(context.Context, int32) ([]procFDInfo, error)
	fdVNodeInfo(context.Context, int32, int32) (vnodeFDInfoWithPath, error)
}

type nativeLibproc struct {
	procPidInfo   procPIDInfoFunc
	procPidFDInfo procPIDFDInfoFunc
	errno         errnoFunc
}

var (
	systemLibOnce   sync.Once
	systemLibHandle uintptr
	systemLib       libproc
	systemLibErr    error
)

type lazyLibproc struct{}

var _ ports.FileProvider = (*ResourceProvider)(nil)
var _ ports.HandleProvider = (*ResourceProvider)(nil)
var _ libproc = (*nativeLibproc)(nil)
var _ libproc = lazyLibproc{}

type ResourceProvider struct {
	lib  libproc
	pids func(context.Context) ([]int32, error)
}

func NewResourceProvider() *ResourceProvider {
	return newResourceProvider(lazyLibproc{}, gprocess.PidsWithContext)
}

func newResourceProvider(lib libproc, pids func(context.Context) ([]int32, error)) *ResourceProvider {
	return &ResourceProvider{lib: lib, pids: pids}
}

func (p *ResourceProvider) FindFileOwners(ctx context.Context, path string) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query, err := common.PrepareFileQuery(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("prepare file query %q: %w", path, err)
	}

	pids, err := p.listPIDs(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}

	owners := make([]domain.FileOwner, 0)
	completedPIDs := 0
	var scanErrors []error
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		files, _, scanErr := p.scanProcess(ctx, pid, &query, true, false)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		owners = append(owners, files...)
		if scanErr != nil {
			if errors.Is(scanErr, common.ErrProcessEndedDuringScan) {
				continue
			}
			scanErrors = append(scanErrors, fmt.Errorf("scan process %d: %w", pid, scanErr))
		} else {
			completedPIDs++
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(scanErrors) > 0 {
		// A whole-machine scan meets processes it may not read, which is
		// normal: report it as a count per cause rather than one line per
		// process, so that the one warning worth reading is visible.
		partial := !(completedPIDs == 0 && len(owners) == 0)
		return owners, common.SummarizeScanErrors("file scan", scanErrors, partial)
	}
	return owners, nil
}

func (p *ResourceProvider) FindProcessFiles(ctx context.Context, pid int32) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files, _, err := p.scanProcess(ctx, pid, nil, true, false)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return files, err
}

func (p *ResourceProvider) ListProcessHandles(ctx context.Context, pid int32) ([]domain.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	_, handles, err := p.scanProcess(ctx, pid, nil, false, true)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return handles, err
}

func (p *ResourceProvider) listPIDs(ctx context.Context) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pids, err := p.pids(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("list process IDs: %w", common.ClassifyPermission(err))
	}

	result := make([]int32, 0, len(pids))
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pid > 0 {
			result = append(result, pid)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (p *ResourceProvider) scanProcess(ctx context.Context, pid int32, query *common.FileQuery, wantFiles, wantHandles bool) ([]domain.FileOwner, []domain.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	start, err := p.lib.processIdentity(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		// ESRCH here is the PID ending between the listing and this read.
		// A whole-machine scan skips it; scanning that PID alone still
		// reports "no such process", because the sentinel wraps it.
		if errors.Is(err, syscall.ESRCH) {
			return nil, nil, fmt.Errorf("%w: PID %d: %w", common.ErrProcessEndedDuringScan, pid, err)
		}
		return nil, nil, mapProcError(pid, "read start identity", err)
	}

	fds, err := p.lib.listFDs(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		return nil, nil, mapProcError(pid, "list file descriptors", err)
	}
	sort.Slice(fds, func(i, j int) bool { return fds[i].proc_fd < fds[j].proc_fd })
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	files := make([]domain.FileOwner, 0)
	handles := make([]domain.Handle, 0)
	var scanErrors []error
	for _, fd := range fds {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		fdNumber := strconv.FormatInt(int64(fd.proc_fd), 10)
		if wantHandles {
			handles = append(handles, domain.Handle{
				PID:      pid,
				Type:     darwinHandleType(fd.proc_fdtype),
				HandleID: fdNumber,
			})
		}
		if fd.proc_fdtype != proxFdTypeVnode {
			continue
		}

		info, err := p.lib.fdVNodeInfo(ctx, pid, fd.proc_fd)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, ctxErr
		}
		if err != nil {
			scanErrors = append(scanErrors, mapProcError(pid, fmt.Sprintf("read vnode path for FD %d", fd.proc_fd), err))
			continue
		}
		path := pathFromBuffer(info.pvip.Path)
		if wantHandles {
			handles[len(handles)-1].Name = path
		}
		if !wantFiles || path == "" {
			continue
		}
		if query != nil {
			if query.Info != nil {
				// Compare the file's identity as the descriptor holds it.
				// Statting the path instead made a renamed or deleted file
				// stop matching while a process still held it, and made the
				// answer depend on whether this user could stat a path
				// another user opened.
				if vnode := info.pvip.vi.vi_stat; vnode.vst_dev != 0 || vnode.vst_ino != 0 {
					if !sameVNodeIdentity(query.Info, vnode) {
						continue
					}
				} else {
					candidateInfo, statErr := os.Stat(path)
					if ctxErr := ctx.Err(); ctxErr != nil {
						return nil, nil, ctxErr
					}
					if statErr != nil {
						// A candidate the scan cannot stat is one it cannot
						// compare. When that candidate is the queried path, the
						// file vanished under the scan and the failure is the
						// answer's business; when it is another user's file, it
						// is unreadable here and unrelated, and counting each of
						// those marked every answer partial with a warning per
						// path.
						if absolute, absErr := filepath.Abs(path); absErr == nil && filepath.Clean(absolute) == query.Path {
							scanErrors = append(scanErrors, fmt.Errorf("match FD %d target %q: %w", fd.proc_fd, path, common.ClassifyPermission(statErr)))
						}
						continue
					}
					if !os.SameFile(query.Info, candidateInfo) {
						continue
					}
				}
			} else {
				absolutePath, absErr := filepath.Abs(path)
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, nil, ctxErr
				}
				if absErr != nil {
					scanErrors = append(scanErrors, fmt.Errorf("match FD %d target %q: %w", fd.proc_fd, path, common.ClassifyPermission(absErr)))
					continue
				}
				if query.Path != filepath.Clean(absolutePath) {
					continue
				}
			}
		}
		files = append(files, domain.FileOwner{
			PID:    pid,
			Path:   path,
			FD:     fdNumber,
			Access: darwinAccess(info.pfi.fi_openflags),
		})
	}

	retainedRows := (wantFiles && len(files) > 0) || (wantHandles && len(handles) > 0)
	end, err := p.lib.processIdentity(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, ctxErr
	}
	if err != nil {
		mappedErr := mapProcError(pid, "read end identity", err)
		if errors.Is(err, syscall.ESRCH) {
			if retainedRows {
				return files, handles, errors.Join(domain.ErrPartialResult, mappedErr, errors.Join(scanErrors...))
			}
			return nil, nil, errors.Join(mappedErr, errors.Join(scanErrors...))
		}
		return nil, nil, mappedErr
	}
	if end != start {
		return nil, nil, fmt.Errorf("%w: PID %d start identity changed from %d.%06d to %d.%06d", domain.ErrProcessNotFound, pid, start.sec, start.usec, end.sec, end.usec)
	}
	if len(scanErrors) > 0 {
		// The caller summarizes: this returns the causes as they are, so
		// that they are counted once, at the level that knows whether any
		// data survived.
		joined := errors.Join(scanErrors...)
		if retainedRows {
			return files, handles, errors.Join(domain.ErrPartialResult, joined)
		}
		return files, handles, joined
	}
	return files, handles, nil
}

func mapProcError(pid int32, operation string, err error) error {
	if errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("%w: PID %d: %w", domain.ErrProcessNotFound, pid, err)
	}
	return fmt.Errorf("%s for PID %d: %w", operation, pid, common.ClassifyPermission(err))
}

// darwinAccess names the access a libproc descriptor was opened with.
//
// libproc reports the kernel's FREAD/FWRITE bits, not the O_* values that
// common.POSIXAccess expects: read-only is 1, write-only is 2, and both is
// 3, where O_RDONLY/O_WRONLY/O_RDWR are 0/1/2. Passing the raw bits on
// labelled every read-only descriptor "write" and every read-write one
// "read-write", which is exactly what a person checking a file's holders
// would act on.
func darwinAccess(flags uint32) string {
	switch flags & 3 {
	case 1:
		return "read"
	case 2:
		return "write"
	case 3:
		return "read-write"
	default:
		return ""
	}
}

// sameVNodeIdentity compares a queried file's device and inode with the
// vnode a descriptor holds: the same file even if its path changed.
func sameVNodeIdentity(info os.FileInfo, vnode vinfoStat) bool {
	system, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return uint32(system.Dev) == vnode.vst_dev && uint64(system.Ino) == vnode.vst_ino
}

func darwinHandleType(fdType uint32) string {
	switch fdType {
	case proxFdTypeAtalk:
		return "atalk"
	case proxFdTypeVnode:
		return "file"
	case proxFdTypeSocket:
		return "socket"
	case proxFdTypePShm:
		return "shared_memory"
	case proxFdTypePSem:
		return "semaphore"
	case proxFdTypeKqueue:
		return "kqueue"
	case proxFdTypePipe:
		return "pipe"
	case proxFdTypeFSEvents:
		return "fsevents"
	case proxFdTypeNetPolicy:
		return "netpolicy"
	case proxFdTypeChannel:
		return "channel"
	case proxFdTypeNexus:
		return "nexus"
	default:
		return "unknown"
	}
}

func pathFromBuffer(buffer [1024]int8) string {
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

func (lazyLibproc) processIdentity(ctx context.Context, pid int32) (processIdentity, error) {
	lib, err := loadSystemLibproc()
	if err != nil {
		return processIdentity{}, err
	}
	return lib.processIdentity(ctx, pid)
}

func (lazyLibproc) listFDs(ctx context.Context, pid int32) ([]procFDInfo, error) {
	lib, err := loadSystemLibproc()
	if err != nil {
		return nil, err
	}
	return lib.listFDs(ctx, pid)
}

func (lazyLibproc) fdVNodeInfo(ctx context.Context, pid int32, fd int32) (vnodeFDInfoWithPath, error) {
	lib, err := loadSystemLibproc()
	if err != nil {
		return vnodeFDInfoWithPath{}, err
	}
	return lib.fdVNodeInfo(ctx, pid, fd)
}

func loadSystemLibproc() (libproc, error) {
	systemLibOnce.Do(func() {
		handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			systemLibErr = fmt.Errorf("open libSystem: %w", err)
			return
		}
		systemLibHandle = handle

		pidInfoSymbol, err := resolveNativeSymbol(handle, "proc_pidinfo")
		if err != nil {
			systemLibErr = err
			return
		}
		pidFDInfoSymbol, err := resolveNativeSymbol(handle, "proc_pidfdinfo")
		if err != nil {
			systemLibErr = err
			return
		}
		errnoSymbol, err := resolveNativeSymbol(handle, "__error")
		if err != nil {
			systemLibErr = err
			return
		}

		var pidInfo procPIDInfoFunc
		var pidFDInfo procPIDFDInfoFunc
		var errno errnoFunc
		purego.RegisterFunc(&pidInfo, pidInfoSymbol)
		purego.RegisterFunc(&pidFDInfo, pidFDInfoSymbol)
		purego.RegisterFunc(&errno, errnoSymbol)
		systemLib = &nativeLibproc{procPidInfo: pidInfo, procPidFDInfo: pidFDInfo, errno: errno}
	})
	return systemLib, systemLibErr
}

func resolveNativeSymbol(handle uintptr, name string) (uintptr, error) {
	symbol, err := purego.Dlsym(handle, name)
	if err != nil {
		return 0, fmt.Errorf("resolve libSystem symbol %q: %w", name, err)
	}
	if symbol == 0 {
		return 0, fmt.Errorf("resolve libSystem symbol %q: address is zero", name)
	}
	return symbol, nil
}

func (l *nativeLibproc) processIdentity(ctx context.Context, pid int32) (processIdentity, error) {
	var info procBSDInfo
	ret, err := callProcPIDInfo(ctx, l.procPidInfo, l.errno, pid, procPIDTBSDInfo, 0, unsafe.Pointer(&info), int32(unsafe.Sizeof(info)))
	if err != nil {
		return processIdentity{}, err
	}
	if ret != int32(unsafe.Sizeof(info)) {
		return processIdentity{}, fmt.Errorf("proc_pidinfo(TBSDINFO) returned %d bytes, want %d", ret, unsafe.Sizeof(info))
	}
	return processIdentity{sec: info.pbi_start_tvsec, usec: info.pbi_start_tvusec}, nil
}

func (l *nativeLibproc) listFDs(ctx context.Context, pid int32) ([]procFDInfo, error) {
	probe, err := callProcPIDInfo(ctx, l.procPidInfo, l.errno, pid, procPIDListFDs, 0, nil, 0)
	if err != nil {
		return nil, err
	}
	if probe < 0 || probe%int32(unsafe.Sizeof(procFDInfo{})) != 0 {
		return nil, fmt.Errorf("proc_pidinfo(LISTFDS) probe returned invalid byte count %d", probe)
	}

	fds := make([]procFDInfo, int(probe)/int(unsafe.Sizeof(procFDInfo{})))
	var buffer unsafe.Pointer
	if len(fds) > 0 {
		buffer = unsafe.Pointer(&fds[0])
	}
	ret, err := callProcPIDInfo(ctx, l.procPidInfo, l.errno, pid, procPIDListFDs, 0, buffer, probe)
	if err != nil {
		return nil, err
	}
	if ret < 0 || ret%int32(unsafe.Sizeof(procFDInfo{})) != 0 {
		return nil, fmt.Errorf("proc_pidinfo(LISTFDS) returned invalid byte count %d", ret)
	}
	count := int(ret) / int(unsafe.Sizeof(procFDInfo{}))
	if count > len(fds) {
		count = len(fds)
	}
	return fds[:count], nil
}

func (l *nativeLibproc) fdVNodeInfo(ctx context.Context, pid int32, fd int32) (vnodeFDInfoWithPath, error) {
	var info vnodeFDInfoWithPath
	ret, err := callProcPIDFDInfo(ctx, l.procPidFDInfo, l.errno, pid, fd, procPIDFDVNodePathInfo, unsafe.Pointer(&info), int32(unsafe.Sizeof(info)))
	if err != nil {
		return vnodeFDInfoWithPath{}, err
	}
	if ret != int32(unsafe.Sizeof(info)) {
		return vnodeFDInfoWithPath{}, fmt.Errorf("proc_pidfdinfo(FDVNODEPATHINFO) returned %d bytes, want %d", ret, unsafe.Sizeof(info))
	}
	return info, nil
}

func callProcPIDInfo(ctx context.Context, proc procPIDInfoFunc, errnoFn errnoFunc, pid, flavor int32, arg uint64, buffer unsafe.Pointer, size int32) (int32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	runtime.LockOSThread()
	ret, callErr := func() (int32, error) {
		defer runtime.UnlockOSThread()
		errnoPointer := errnoFn()
		if errnoPointer == nil {
			return 0, errors.New("libSystem __error returned a nil pointer")
		}
		*errnoPointer = 0
		ret := proc(pid, flavor, arg, buffer, size)
		errno := *errnoPointer
		if errno != 0 {
			return ret, syscall.Errno(errno)
		}
		return ret, nil
	}()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, ctxErr
	}
	return ret, callErr
}

func callProcPIDFDInfo(ctx context.Context, proc procPIDFDInfoFunc, errnoFn errnoFunc, pid, fd, flavor int32, buffer unsafe.Pointer, size int32) (int32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	runtime.LockOSThread()
	ret, callErr := func() (int32, error) {
		defer runtime.UnlockOSThread()
		errnoPointer := errnoFn()
		if errnoPointer == nil {
			return 0, errors.New("libSystem __error returned a nil pointer")
		}
		*errnoPointer = 0
		ret := proc(pid, fd, flavor, buffer, size)
		errno := *errnoPointer
		if errno != 0 {
			return ret, syscall.Errno(errno)
		}
		return ret, nil
	}()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return 0, ctxErr
	}
	return ret, callErr
}
