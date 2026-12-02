//go:build windows

package service

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The job object every tunnel process joins: when the app's last handle to
// it closes, Windows ends the processes, so a crash does not leave an ssh
// behind. A kill the app performs closes the process directly; the job is
// the net for the paths it misses.

var tunnelJob struct {
	once   sync.Once
	handle windows.Handle
}

// tunnelJobHandle creates the job on first use, or returns 0 when the
// system would not give one.
func tunnelJobHandle() windows.Handle {
	tunnelJob.once.Do(func() {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(job)
			return
		}
		tunnelJob.handle = job
	})
	return tunnelJob.handle
}

// assignTunnelJob puts one started process in the job.
func assignTunnelJob(pid int) {
	job := tunnelJobHandle()
	if job == 0 {
		return
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(process)
	_ = windows.AssignProcessToJobObject(job, process)
}

// closeTunnelJob ends what the app ends.
func closeTunnelJob() {
	if tunnelJob.handle != 0 {
		windows.CloseHandle(tunnelJob.handle)
		tunnelJob.handle = 0
	}
}
