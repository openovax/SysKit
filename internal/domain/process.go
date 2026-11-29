package domain

import "time"

type Process struct {
	PID           int32     `json:"pid"`
	PPID          int32     `json:"ppid"`
	Name          string    `json:"name"`
	Executable    string    `json:"executable"`
	Cmdline       string    `json:"cmdline"`
	Username      string    `json:"username"`
	CPUPercent    float64   `json:"cpu_percent"`
	MemoryRSS     uint64    `json:"memory_rss"`
	MemoryPercent float32   `json:"memory_percent"`
	Threads       int32     `json:"threads"`
	StartTime     time.Time `json:"start_time"`
	Status        string    `json:"status"`
	// MetricsUnknown marks a row whose CPU, memory and thread counters the
	// platform would not report. The numeric fields are then positional
	// zeros, not measurements, and every renderer shows them as unknown
	// rather than as 0.
	MetricsUnknown bool `json:"metrics_unknown,omitempty"`
	// CPUTimeSeconds is a cumulative total the platform reports, kept for
	// the sampler to turn into a rate. It is not part of the model's public
	// shape: what a person reads is the rate.
	CPUTimeSeconds float64 `json:"-"`
	// DiskReadBytes and DiskWriteBytes are the cumulative counters the
	// platform reports, as bytes since the process started. The overview
	// ranks by them because a total is meaningful on the first scan, while
	// a rate needs an earlier sample that a one-shot collection never took.
	DiskReadBytes  uint64 `json:"disk_read_bytes"`
	DiskWriteBytes uint64 `json:"disk_write_bytes"`
	// DiskReadRate and DiskWriteRate are bytes per second since the last
	// sample, for readers that want current throughput.
	DiskReadRate  float64 `json:"disk_read_rate"`
	DiskWriteRate float64 `json:"disk_write_rate"`
}
