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
	// CPUTimeSeconds and the disk counters are cumulative totals the
	// platform reports, kept for the sampler to turn into rates. They are
	// not part of the model's public shape: what a person reads is the rate.
	CPUTimeSeconds float64 `json:"-"`
	DiskReadBytes  uint64  `json:"-"`
	DiskWriteBytes uint64  `json:"-"`
	// DiskReadRate and DiskWriteRate are bytes per second since the last
	// sample, which is what a page shows.
	DiskReadRate  float64 `json:"disk_read_rate"`
	DiskWriteRate float64 `json:"disk_write_rate"`
}
