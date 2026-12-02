package service

import (
	"sync"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

type processKey struct {
	pid       int32
	startTime time.Time
}

type processSample struct {
	cpuSeconds float64
	readBytes  uint64
	writeBytes uint64
	at         time.Time
}

// ProcessSampler turns the cumulative counters a process reports into the
// rates a page shows. Scans of different pages may run at the same time, so
// the samples are guarded.
type ProcessSampler struct {
	mu       sync.Mutex
	previous map[processKey]processSample
}

func NewProcessSampler() *ProcessSampler {
	return &ProcessSampler{previous: make(map[processKey]processSample)}
}

// Sample turns the counters one process reports into the rates the model
// carries, and records them for the next scan. CPU and disk rates come from
// the same sample: computing them in two calls would let the first call
// overwrite the counters the second one needs, and every disk rate would be
// zero.
//
// A counter that went backwards means the process restarted or the platform
// reset it, and a negative rate is not a thing to show: that rate is zero
// until the next sample.
func (s *ProcessSampler) Sample(process domain.Process, now time.Time) (cpu, read, write float64) {
	if process.StartTime.IsZero() {
		return process.CPUPercent, process.DiskReadRate, process.DiskWriteRate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := processKey{pid: process.PID, startTime: process.StartTime}
	previous, ok := s.previous[key]
	s.previous[key] = processSample{
		cpuSeconds: process.CPUTimeSeconds,
		readBytes:  process.DiskReadBytes,
		writeBytes: process.DiskWriteBytes,
		at:         now,
	}
	return rates(process, previous, ok, now)
}

// Peek turns the counters into rates against the last recorded sample
// without recording the read. A detail read lands between two list scans,
// and moving the baseline onto it would leave the next scan measuring only
// the gap since the card was opened.
func (s *ProcessSampler) Peek(process domain.Process, now time.Time) (cpu, read, write float64) {
	if process.StartTime.IsZero() {
		return process.CPUPercent, process.DiskReadRate, process.DiskWriteRate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, ok := s.previous[processKey{pid: process.PID, startTime: process.StartTime}]
	return rates(process, previous, ok, now)
}

func rates(process domain.Process, previous processSample, ok bool, now time.Time) (cpu, read, write float64) {
	if !ok {
		// The first scan has nothing to compare against.
		return process.CPUPercent, 0, 0
	}
	elapsed := now.Sub(previous.at).Seconds()
	if elapsed <= 0 {
		return process.CPUPercent, 0, 0
	}
	if process.CPUTimeSeconds >= previous.cpuSeconds {
		cpu = (process.CPUTimeSeconds - previous.cpuSeconds) / elapsed * 100
	} else {
		cpu = process.CPUPercent
	}
	if process.DiskReadBytes >= previous.readBytes {
		read = float64(process.DiskReadBytes-previous.readBytes) / elapsed
	}
	if process.DiskWriteBytes >= previous.writeBytes {
		write = float64(process.DiskWriteBytes-previous.writeBytes) / elapsed
	}
	return cpu, read, write
}

// Calculate is Sample for a caller that only wants the CPU percentage.
func (s *ProcessSampler) Calculate(process domain.Process, now time.Time) float64 {
	cpu, _, _ := s.Sample(process, now)
	return cpu
}

func (s *ProcessSampler) Prune(current []domain.Process) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[processKey]struct{}, len(current))
	for _, process := range current {
		if !process.StartTime.IsZero() {
			seen[processKey{pid: process.PID, startTime: process.StartTime}] = struct{}{}
		}
	}
	for key := range s.previous {
		if _, ok := seen[key]; !ok {
			delete(s.previous, key)
		}
	}
}
