//go:build windows

package common

import (
	"testing"
	"unsafe"
)

// The parser reads thread states by offset from each entry: the thread array
// follows the fixed header, and Go's struct layout has to match the
// platform's. This builds the table by hand so the walk and the suspended
// test are checked without depending on what happens to be running.
func TestParseProcessStatesReadsSuspendedThreads(t *testing.T) {
	const (
		suspendedThreads = 2
		runningThreads   = 1
		threadRunning    = 2
	)
	suspendedSize := int(processInfoHeaderSize) + suspendedThreads*int(threadInfoSize)
	runningSize := int(processInfoHeaderSize) + runningThreads*int(threadInfoSize)
	buffer := make([]byte, suspendedSize+runningSize)

	suspended := (*ntProcessInformation)(unsafe.Pointer(&buffer[0]))
	suspended.NextEntryOffset = uint32(suspendedSize)
	suspended.NumberOfThreads = suspendedThreads
	suspended.UniqueProcessID = 100
	fillThreads(buffer[int(processInfoHeaderSize):], suspendedThreads, kthreadStateWaiting, kwaitReasonSuspended)

	running := (*ntProcessInformation)(unsafe.Pointer(&buffer[suspendedSize]))
	running.NextEntryOffset = 0
	running.NumberOfThreads = runningThreads
	running.UniqueProcessID = 200
	fillThreads(buffer[suspendedSize+int(processInfoHeaderSize):], runningThreads, threadRunning, 0)

	states := parseProcessStates(buffer)

	if len(states) != 2 {
		t.Fatalf("parsed %d processes, want 2", len(states))
	}
	if got := states[100]; !got.suspended || got.threads != int32(suspendedThreads) {
		t.Errorf("process 100 = %+v, want %d threads all suspended", got, suspendedThreads)
	}
	if got := states[200]; got.suspended || got.threads != int32(runningThreads) {
		t.Errorf("process 200 = %+v, want %d threads not suspended", got, runningThreads)
	}
}

func fillThreads(raw []byte, count int, threadState, waitReason uint32) {
	for i := 0; i < count; i++ {
		thread := (*ntThreadInformation)(unsafe.Pointer(&raw[i*int(threadInfoSize)]))
		thread.ThreadState = threadState
		thread.WaitReason = waitReason
	}
}
