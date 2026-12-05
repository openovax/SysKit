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

	// TopMemoryProcesses and TopCPUProcesses hold up to five processes each,
	// ranked by what they are using: what the CLI reports when a person
	// needs a PID to act on. The desktop page shows applications instead,
	// through TopCPUApps and TopMemoryApps. They come from the overview's
	// summary scan, so they carry the name, PID and usage but not the user,
	// command line, threads or state that "process info" reads.
	TopMemoryProcesses []Process `json:"top_memory_processes,omitempty"`
	TopCPUProcesses    []Process `json:"top_cpu_processes,omitempty"`

	// TopCPUApps and TopMemoryApps rank applications over the processes
	// they run, as TopDiskApps and TopNetworkApps do: a browser's renderers
	// are summed under the browser, which is what a person recognizes as
	// using the machine. A process whose counters the platform withheld is
	// left out rather than summed as a zero.
	TopCPUApps    []AppUsage `json:"top_cpu_apps,omitempty"`
	TopMemoryApps []AppUsage `json:"top_memory_apps,omitempty"`

	// TopDiskApps and TopNetworkApps rank applications rather than
	// processes: the helper processes of one app (a browser's renderers)
	// are summed under the app a person recognizes. Disk ranks by the bytes
	// read and written since each process started, because a total is
	// correct on the first scan a one-shot window takes. Network is filled
	// only where the platform reports per-process byte counters; elsewhere
	// it is empty and the renderer falls back to the machine-wide figure.
	TopDiskApps    []AppIO      `json:"top_disk_apps,omitempty"`
	TopNetworkApps []AppTraffic `json:"top_network_apps,omitempty"`

	// Network is the machine's own network traffic, which is what the
	// overview can measure: per-process counters are not portable.
	Network NetworkStats `json:"network"`
	// NetworkPerApp says whether the platform reported per-process byte
	// counters, so TopNetworkApps is a ranking rather than a section the
	// platform cannot fill. Linux and Windows report only machine-wide
	// totals; the page then says the figure covers the machine, not each
	// application, instead of implying nothing moved traffic.
	NetworkPerApp bool `json:"network_per_app"`
	// NetworkPerAppFailed says the platform does report per-process
	// counters but this collection could not read them, which is a failed
	// measurement to retry, not a platform that cannot measure.
	NetworkPerAppFailed bool `json:"network_per_app_failed"`

	CollectedAt time.Time `json:"collected_at"`
}

// AppIO is one application's disk activity, summed over every process that
// belongs to it. Processes are grouped by the bundle or executable they run
// from, so an app's helper processes count under the app.
type AppIO struct {
	Name       string `json:"name"`
	Processes  int    `json:"processes"`
	ReadBytes  uint64 `json:"read_bytes"`
	WriteBytes uint64 `json:"write_bytes"`
	// PIDs are the processes the totals are summed over, in PID order: the
	// desktop page offers to end the application from the row that ranks
	// it, and a group confirmation needs to name what it will end.
	PIDs []int32 `json:"pids,omitempty"`
}

// AppTraffic is one application's network traffic, summed over the
// processes the platform reported counters for. Only a platform with
// per-process byte counters fills it in.
type AppTraffic struct {
	Name      string `json:"name"`
	Processes int    `json:"processes"`
	RecvBytes uint64 `json:"recv_bytes"`
	SendBytes uint64 `json:"send_bytes"`
	// PIDs are the processes the counters came from, in PID order; see
	// AppIO.PIDs.
	PIDs []int32 `json:"pids,omitempty"`
}

// AppUsage is one application's use of the processor and of memory, summed
// over every process that belongs to it: a browser's renderers count under
// the browser, a pool of workers under its program.
//
// Resident memory is summed as the platform reports it, process by process:
// pages an application's processes share are counted for each of them, so
// the total reads as what the application costs the machine rather than as
// how much physical memory it holds alone.
type AppUsage struct {
	Name       string  `json:"name"`
	Processes  int     `json:"processes"`
	CPUPercent float64 `json:"cpu_percent"`
	MemoryRSS  uint64  `json:"memory_rss"`
	// PIDs are the processes the totals are summed over, in PID order; see
	// AppIO.PIDs.
	PIDs []int32 `json:"pids,omitempty"`
}

// ProcessNetworkUsage is the traffic one process has moved, as the platform
// reports it: cumulative bytes since the process started.
type ProcessNetworkUsage struct {
	PID       int32  `json:"pid"`
	RecvBytes uint64 `json:"recv_bytes"`
	SendBytes uint64 `json:"send_bytes"`
}

// NetworkStats is a machine's network traffic at one moment: the rate since
// the previous collection, and the cumulative totals the counters report.
// Measured is false on a platform that reports no such counters, so a
// renderer can say so instead of showing a zero it did not read. RateKnown
// is false on the first collection, which has no earlier sample: the rate is
// then unknown, not zero.
type NetworkStats struct {
	Measured  bool    `json:"measured"`
	RateKnown bool    `json:"rate_known"`
	RecvRate  float64 `json:"recv_rate"`
	SendRate  float64 `json:"send_rate"`
	RecvBytes uint64  `json:"recv_bytes"`
	SendBytes uint64  `json:"send_bytes"`
}
