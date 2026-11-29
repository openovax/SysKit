package domain

const (
	FileLockStateUnknown  = "unknown"
	FileLockStateLocked   = "locked"
	FileLockStateUnlocked = "unlocked"
)

type FileOwner struct {
	PID       int32  `json:"pid"`
	Process   string `json:"process"`
	Path      string `json:"path"`
	FD        string `json:"fd,omitempty"`
	Access    string `json:"access,omitempty"`
	LockState string `json:"lock_state"`
	LockType  string `json:"lock_type,omitempty"`
}
