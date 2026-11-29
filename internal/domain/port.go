package domain

type Port struct {
	Protocol   string `json:"protocol"`
	LocalAddr  string `json:"local_addr"`
	LocalPort  uint32 `json:"local_port"`
	RemoteAddr string `json:"remote_addr"`
	RemotePort uint32 `json:"remote_port"`
	State      string `json:"state"`
	PID        int32  `json:"pid"`
	Process    string `json:"process"`
	// Executable is the owner's program path, when the listing could read
	// it. The port tree groups by it: without it the tree falls back to the
	// process name, and two unrelated programs called "node" merge into one
	// application row whose "end all" then ends both.
	Executable string `json:"executable,omitempty"`
}
