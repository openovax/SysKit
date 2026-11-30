package i18n

import "strings"

// ProcessStateName says how a process is running, in the reader's
// language.
//
// The platforms report states in their own words and their own spelling:
// gopsutil says "sleep" on macOS, "S" on Linux, and a Windows process may
// say nothing at all. Rather than translate a taxonomy, the few states a
// person acts on are named, and anything else is shown as reported: a
// state this build does not know is still more useful than "unknown".
func (s *Strings) ProcessStateName(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "running", "run", "r", "running,", "runnable":
		return s.ProcessState.Running
	case "sleep", "sleeping", "s":
		return s.ProcessState.Sleeping
	case "stop", "stopped", "t":
		return s.ProcessState.Stopped
	case "suspended":
		return s.ProcessState.Suspended
	case "zombie", "z":
		return s.ProcessState.Zombie
	case "idle", "i":
		return s.ProcessState.Idle
	case "wait", "waiting", "d":
		return s.ProcessState.Waiting
	case "":
		return ""
	default:
		// A state this build has no word for: show what was reported.
		return state
	}
}
