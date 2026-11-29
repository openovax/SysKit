//go:build darwin

package common

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Reading one process's counters straight from libproc.
//
// gopsutil reaches the same kernel calls through purego's typed wrappers,
// which rebuild a reflect trampoline and allocate a C string for every
// process. Measured on a 550-process machine that overhead was most of the
// scan's CPU. The symbols below are resolved once and called through
// purego.SyscallN, one cgo transition each, into buffers a worker reuses for
// every process it reads.

const (
	procPIDPathInfoMaxSize = 4096 // PROC_PIDPATHINFO_MAXSIZE
	procPIDTaskInfoFlavor  = 4    // PROC_PIDTASKINFO
	rusageInfoV2Flavor     = 2    // RUSAGE_INFO_V2

	ctlKern       = 1  // CTL_KERN
	kernProcArgs2 = 49 // KERN_PROCARGS2
	// The kernel caps a process's arguments and environment at ARG_MAX,
	// 1 MiB on macOS; a record reported larger than this is not a command
	// line worth reading.
	procArgsMaxSize = 4 << 20
)

// procTaskInfo mirrors struct proc_taskinfo (sys/proc_info.h): six 64-bit
// counts, then twelve 32-bit ones. 96 bytes; the offsets the scan reads were
// checked against the system header.
type procTaskInfo struct {
	virtualSize      uint64 // 0
	residentSize     uint64 // 8
	totalUser        uint64 // 16
	totalSystem      uint64 // 24
	threadsUser      uint64
	threadsSystem    uint64
	policy           int32
	faults           int32
	pageins          int32
	cowFaults        int32
	messagesSent     int32
	messagesReceived int32
	syscallsMach     int32
	syscallsUnix     int32
	csw              int32
	threadnum        int32 // 84
	numrunning       int32
	priority         int32
}

// rusageInfoV2 mirrors struct rusage_info_v2 (sys/resource.h): a 16-byte
// UUID, then eighteen 64-bit counters. 160 bytes.
type rusageInfoV2 struct {
	uuid                [16]byte
	userTime            uint64 // 16
	systemTime          uint64 // 24
	pkgIdleWkups        uint64
	interruptWkups      uint64
	pageins             uint64
	wiredSize           uint64
	residentSize        uint64 // 64
	physFootprint       uint64
	procStartAbstime    uint64
	procExitAbstime     uint64
	childUserTime       uint64
	childSystemTime     uint64
	childPkgIdleWkups   uint64
	childInterruptWkups uint64
	childPageins        uint64
	childElapsedAbstime uint64
	diskBytesRead       uint64 // 144
	diskBytesWritten    uint64 // 152
}

// procInfoLib is the libSystem entry points a scan needs.
type procInfoLib struct {
	pidPath   uintptr
	pidRusage uintptr
	pidInfo   uintptr
	sysctl    uintptr
	// errno reads the thread's error number. purego's SyscallN reports
	// something else in its third value, so a failed call is read here, on
	// the thread that made the call.
	errno func() *int32
}

var (
	procInfoOnce sync.Once
	procInfo     *procInfoLib
	procInfoErr  error
)

func loadProcInfoLib() (*procInfoLib, error) {
	procInfoOnce.Do(func() {
		handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			procInfoErr = fmt.Errorf("open libSystem: %w", err)
			return
		}
		var lib procInfoLib
		for _, symbol := range []struct {
			name string
			hold *uintptr
		}{
			{"proc_pidpath", &lib.pidPath},
			{"proc_pid_rusage", &lib.pidRusage},
			{"proc_pidinfo", &lib.pidInfo},
			{"sysctl", &lib.sysctl},
		} {
			address, err := purego.Dlsym(handle, symbol.name)
			if err != nil {
				procInfoErr = fmt.Errorf("resolve libSystem symbol %q: %w", symbol.name, err)
				return
			}
			if address == 0 {
				procInfoErr = fmt.Errorf("resolve libSystem symbol %q: address is zero", symbol.name)
				return
			}
			*symbol.hold = address
		}
		errnoSymbol, err := purego.Dlsym(handle, "__error")
		if err != nil {
			procInfoErr = fmt.Errorf("resolve libSystem symbol %q: %w", "__error", err)
			return
		}
		if errnoSymbol == 0 {
			procInfoErr = fmt.Errorf("resolve libSystem symbol %q: address is zero", "__error")
			return
		}
		var errno func() *int32
		purego.RegisterFunc(&errno, errnoSymbol)
		lib.errno = errno
		procInfo = &lib
	})
	return procInfo, procInfoErr
}

// errnoNow reads the error number the thread's last failed call set.
func (l *procInfoLib) errnoNow() syscall.Errno {
	if l.errno == nil {
		return 0
	}
	if pointer := l.errno(); pointer != nil {
		return syscall.Errno(*pointer)
	}
	return 0
}

// clearErrno resets the thread's error number, so that a call that fails
// without setting it is not read as the previous failure.
func (l *procInfoLib) clearErrno() {
	if l.errno == nil {
		return
	}
	if pointer := l.errno(); pointer != nil {
		*pointer = 0
	}
}

// procInfoProbe holds one worker's buffers, reused for every process it
// reads.
type procInfoProbe struct {
	path  [procPIDPathInfoMaxSize]byte
	task  procTaskInfo
	usage rusageInfoV2
	args  []byte
}

// procArgs reads the record the kernel keeps of one process's arguments:
// the executable's path, then the arguments the program received. One read
// answers both, where a path call plus a command-line call resolved the
// same record twice.
func (p *procInfoProbe) procArgs(lib *procInfoLib, pid int32) (string, []string, error) {
	mib := [3]int32{ctlKern, kernProcArgs2, pid}
	size := uintptr(0)
	lib.clearErrno()
	if ret, _, _ := purego.SyscallN(lib.sysctl,
		uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)), 0,
		uintptr(unsafe.Pointer(&size)), 0, 0); ret != 0 {
		return "", nil, procCallError("sysctl kern.procargs2", uintptr(lib.errnoNow()))
	}
	if size == 0 {
		return "", nil, nil
	}
	if size > procArgsMaxSize {
		return "", nil, fmt.Errorf("sysctl kern.procargs2: %d-byte record over %d", size, procArgsMaxSize)
	}
	if cap(p.args) < int(size) {
		p.args = make([]byte, size)
	}
	p.args = p.args[:size]
	read := size
	lib.clearErrno()
	if ret, _, _ := purego.SyscallN(lib.sysctl,
		uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)),
		uintptr(unsafe.Pointer(&p.args[0])), uintptr(unsafe.Pointer(&read)), 0, 0); ret != 0 {
		return "", nil, procCallError("sysctl kern.procargs2", uintptr(lib.errnoNow()))
	}
	if read > size {
		read = size
	}
	return parseProcArgs(p.args[:read])
}

// parseProcArgs reads what kern.procargs2 wrote: a 32-bit argument count,
// the executable's path NUL-terminated and padded with NULs to alignment,
// then the arguments as the program received them, then the environment,
// which no page shows.
func parseProcArgs(buf []byte) (string, []string, error) {
	if len(buf) < 4 {
		return "", nil, errors.New("kern.procargs2 record shorter than its count")
	}
	nargs := int(binary.LittleEndian.Uint32(buf[:4]))
	rest := buf[4:]
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return "", nil, errors.New("kern.procargs2 record has no executable path")
	}
	executable := string(rest[:end])
	// The path is followed by the padding that aligns the arguments; an
	// empty argument after them is one the program received and is kept.
	rest = rest[end:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	argv := make([]string, 0, min(nargs, 16))
	for i := 0; i < nargs && len(rest) > 0; i++ {
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			argv = append(argv, string(rest))
			break
		}
		argv = append(argv, string(rest[:end]))
		rest = rest[end+1:]
	}
	return executable, argv, nil
}

// executable reads pid's executable path into the reusable buffer.
//
// proc_pidpath returns the length of the path it wrote, or 0 with errno
// set; the path names nothing for a process the caller may not inspect.
func (p *procInfoProbe) executable(lib *procInfoLib, pid int32) (string, error) {
	lib.clearErrno()
	n, _, _ := purego.SyscallN(lib.pidPath,
		uintptr(pid), uintptr(unsafe.Pointer(&p.path[0])), procPIDPathInfoMaxSize)
	if n == 0 || n > procPIDPathInfoMaxSize {
		return "", procCallError("proc_pidpath", uintptr(lib.errnoNow()))
	}
	// The kernel terminates the path, and the count may include that byte.
	length := int(n)
	if length > len(p.path) {
		length = len(p.path)
	}
	for i := 0; i < length; i++ {
		if p.path[i] == 0 {
			length = i
			break
		}
	}
	return string(p.path[:length]), nil
}

// taskInfo reads memory, threads and CPU time in one call.
func (p *procInfoProbe) taskInfo(lib *procInfoLib, pid int32) error {
	size := int32(unsafe.Sizeof(p.task))
	lib.clearErrno()
	n, _, _ := purego.SyscallN(lib.pidInfo,
		uintptr(pid), procPIDTaskInfoFlavor, 0, uintptr(unsafe.Pointer(&p.task)), uintptr(size))
	if int32(n) != size {
		return procCallError("proc_pidinfo", uintptr(lib.errnoNow()))
	}
	return nil
}

// rusage reads the cumulative CPU and disk counters in one call.
func (p *procInfoProbe) rusage(lib *procInfoLib, pid int32) error {
	lib.clearErrno()
	n, _, _ := purego.SyscallN(lib.pidRusage,
		uintptr(pid), rusageInfoV2Flavor, uintptr(unsafe.Pointer(&p.usage)))
	if int32(n) != 0 {
		return procCallError("proc_pid_rusage", uintptr(lib.errnoNow()))
	}
	return nil
}

// procCallError turns the errno the failed call left on the thread into an
// error, reporting the call by name when no error number was set.
func procCallError(name string, errno uintptr) error {
	if errno != 0 {
		return fmt.Errorf("%s: %w", name, syscall.Errno(errno))
	}
	return fmt.Errorf("%s: call returned no data", name)
}
