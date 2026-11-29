package domain

import "time"

// Overview is a summary of the system at one moment: how many processes
// exist, which ports listen, and how many connections they hold. It is a
// summary of one collection pass, never a stored history.
type Overview struct {
	Platform string `json:"platform"`
	Arch     string `json:"arch"`

	Processes int `json:"processes"`

	TCPPorts int `json:"tcp_ports"`
	UDPPorts int `json:"udp_ports"`
	// ListeningPorts counts the TCP entries in a listening state, which is
	// what a person means by "an open port".
	ListeningPorts int `json:"listening_ports"`

	TCPConnections int `json:"tcp_connections"`
	UDPConnections int `json:"udp_connections"`

	// TopMemoryProcesses, TopCPUProcesses and TopDiskProcesses hold up to
	// five processes each, ranked by what they are using: what a dashboard
	// shows when it has room for a short list and no space for a table.
	// Disk ranks by bytes read and written per second together.
	TopMemoryProcesses []Process `json:"top_memory_processes,omitempty"`
	TopCPUProcesses    []Process `json:"top_cpu_processes,omitempty"`
	TopDiskProcesses   []Process `json:"top_disk_processes,omitempty"`

	CollectedAt time.Time `json:"collected_at"`
}
