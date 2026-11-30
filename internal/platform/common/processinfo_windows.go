//go:build windows

package common

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows reports a process's state only through its threads: gopsutil's
// StatusWithContext answers a not-implemented error, and there is no
// per-process call that says "suspended". One system-wide query gives the
// whole table, and a process whose every thread sits in the suspended wait
// is the suspended process Task Manager shows.

const (
	// systemProcessInformation is SYSTEM_INFORMATION_CLASS.SystemProcessInformation.
	systemProcessInformationClass = 5
	// statusInfoLengthMismatch is STATUS_INFO_LENGTH_MISMATCH as an NTSTATUS.
	statusInfoLengthMismatch = 0xC0000004
	// kthreadStateWaiting and kwaitReasonSuspended are KTHREAD_STATE.Waiting
	// and KWAIT_REASON.Suspended: every thread of a suspended process waits
	// for this reason.
	kthreadStateWaiting  = 5
	kwaitReasonSuspended = 5
)

// processRuntimeState is what the thread table says about one process beyond
// the fields the rest of the scan reads.
type processRuntimeState struct {
	threads   int32
	suspended bool
}

type ntUnicodeString struct {
	Length        uint16
	MaximumLength uint16
	Buffer        *uint16
}

// ntThreadInformation mirrors SYSTEM_THREAD_INFORMATION.
type ntThreadInformation struct {
	KernelTime      int64
	UserTime        int64
	CreateTime      int64
	WaitTime        uint32
	StartAddress    uintptr
	ClientID        [2]uintptr
	Priority        int32
	BasePriority    int32
	ContextSwitches uint32
	ThreadState     uint32
	WaitReason      uint32
}

// ntProcessInformation mirrors SYSTEM_PROCESS_INFORMATION, which is a header
// followed by an array of threads. Only the first thread is declared; the
// rest are read by offset.
type ntProcessInformation struct {
	NextEntryOffset              uint32
	NumberOfThreads              uint32
	WorkingSetPrivateSize        int64
	HardFaultCount               uint32
	NumberOfThreadsHighWatermark uint32
	CycleTime                    uint64
	CreateTime                   int64
	UserTime                     int64
	KernelTime                   int64
	ImageName                    ntUnicodeString
	BasePriority                 int32
	UniqueProcessID              uintptr
	InheritedFromUniqueProcessID uintptr
	HandleCount                  uint32
	SessionID                    uint32
	UniqueProcessKey             uintptr
	PeakVirtualSize              uintptr
	VirtualSize                  uintptr
	PageFaultCount               uint32
	PeakWorkingSetSize           uintptr
	WorkingSetSize               uintptr
	QuotaPeakPagedPoolUsage      uintptr
	QuotaPagedPoolUsage          uintptr
	QuotaPeakNonPagedPoolUsage   uintptr
	QuotaNonPagedPoolUsage       uintptr
	PagefileUsage                uintptr
	PeakPagefileUsage            uintptr
	PrivatePageCount             uintptr
	ReadOperationCount           int64
	WriteOperationCount          int64
	OtherOperationCount          int64
	ReadTransferCount            int64
	WriteTransferCount           int64
	OtherTransferCount           int64
	Threads                      [1]ntThreadInformation
}

var (
	ntdll                        = windows.NewLazySystemDLL("ntdll.dll")
	procNtQuerySystemInformation = ntdll.NewProc("NtQuerySystemInformation")

	sampleProcessInfo = ntProcessInformation{}
	sampleThreadInfo  = ntThreadInformation{}
	// processInfoHeaderSize is the size of one entry before its thread array.
	processInfoHeaderSize = unsafe.Offsetof(sampleProcessInfo.Threads)
	threadInfoSize        = unsafe.Sizeof(sampleThreadInfo)
)

// queryProcessStates reads the system process table once, growing the buffer
// until it fits, and reports per process ID its thread count and whether
// every thread is suspended.
func queryProcessStates() (map[int32]processRuntimeState, error) {
	size := uint32(64 * 1024)
	for attempt := 0; attempt < 8; attempt++ {
		buffer := make([]byte, size)
		var returned uint32
		status, _, _ := procNtQuerySystemInformation.Call(
			systemProcessInformationClass,
			uintptr(unsafe.Pointer(&buffer[0])),
			uintptr(size),
			uintptr(unsafe.Pointer(&returned)),
		)
		switch uint32(status) {
		case 0:
			if uintptr(returned) > uintptr(len(buffer)) {
				return nil, errors.New("query system process information: filled more than the buffer holds")
			}
			return parseProcessStates(buffer[:returned]), nil
		case statusInfoLengthMismatch:
			if returned > size {
				size = returned + 64*1024
			} else {
				size *= 2
			}
		default:
			return nil, fmt.Errorf("query system process information: NTSTATUS 0x%08X", uint32(status))
		}
	}
	return nil, errors.New("query system process information: buffer kept growing")
}

// parseProcessStates walks the entries of the table. Each entry's
// NextEntryOffset is the distance to the next, and the last one is zero.
func parseProcessStates(buffer []byte) map[int32]processRuntimeState {
	states := make(map[int32]processRuntimeState, 512)
	for offset := uintptr(0); ; {
		if offset+processInfoHeaderSize > uintptr(len(buffer)) {
			break
		}
		entry := (*ntProcessInformation)(unsafe.Pointer(&buffer[offset]))
		threadCount := int(entry.NumberOfThreads)
		if threadCount > 0 && offset+processInfoHeaderSize+uintptr(threadCount)*threadInfoSize <= uintptr(len(buffer)) {
			if pid := int32(entry.UniqueProcessID); pid > 0 {
				states[pid] = processRuntimeState{
					threads:   int32(threadCount),
					suspended: everyThreadSuspended(entry, threadCount),
				}
			}
		}
		if entry.NextEntryOffset == 0 {
			break
		}
		offset += uintptr(entry.NextEntryOffset)
	}
	return states
}

// everyThreadSuspended reports whether the process has threads and all of
// them wait for the suspended reason.
func everyThreadSuspended(entry *ntProcessInformation, threadCount int) bool {
	base := unsafe.Add(unsafe.Pointer(entry), processInfoHeaderSize)
	for i := 0; i < threadCount; i++ {
		thread := (*ntThreadInformation)(unsafe.Add(base, uintptr(i)*threadInfoSize))
		if thread.ThreadState != kthreadStateWaiting || thread.WaitReason != kwaitReasonSuspended {
			return false
		}
	}
	return threadCount > 0
}
