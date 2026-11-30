package domain

type FileOwner struct {
	PID     int32  `json:"pid"`
	Process string `json:"process"`
	Path    string `json:"path"`
	FD      string `json:"fd,omitempty"`
	Access  string `json:"access,omitempty"`
}
