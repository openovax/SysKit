package domain

// Capability is what this process may do on this machine right now. It is
// detected, never assumed: a tool that claims to list every process and
// silently shows only its own misleads the person reading it.
type Capability struct {
	ProcessRead bool `json:"process_read"`
	NetworkRead bool `json:"network_read"`
	FileRead    bool `json:"file_read"`
	HandleRead  bool `json:"handle_read"`
	ProcessKill bool `json:"process_kill"`
}

// CapabilityStatus is the result of one capability probe.
type CapabilityStatus string

const (
	// CapabilityOK means the probe returned data without a warning.
	CapabilityOK CapabilityStatus = "ok"
	// CapabilityPartial means the probe returned data but not all of it,
	// as when only this user's processes may be read.
	CapabilityPartial CapabilityStatus = "partial"
	// CapabilityDenied means the operating system refused the probe.
	CapabilityDenied CapabilityStatus = "denied"
	// CapabilityUnsupported means this platform has no such capability.
	CapabilityUnsupported CapabilityStatus = "unsupported"
	// CapabilityFailed means the probe failed for another reason.
	CapabilityFailed CapabilityStatus = "failed"
)

// CapabilityCheck is one probed capability, with the evidence for its
// status: a person deciding whether to elevate needs to know what failed,
// not only that something did.
type CapabilityCheck struct {
	Name   string           `json:"name"`
	Status CapabilityStatus `json:"status"`
	// Detail says what the probe saw: a count, or why it failed.
	Detail string `json:"detail,omitempty"`
}

// DoctorReport is the environment report of `syskit doctor`.
type DoctorReport struct {
	Platform   string `json:"platform"`
	Arch       string `json:"arch"`
	Executable string `json:"executable"`
	Elevated   bool   `json:"elevated"`

	Checks []CapabilityCheck `json:"checks"`
}
