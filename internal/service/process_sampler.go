package service

import (
	"time"

	"syskit/internal/domain"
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

type ProcessSampler struct {
	previous map[processKey]processSample
}

func NewProcessSampler() *ProcessSampler {
	return &ProcessSampler{previous: make(map[processKey]processSample)}
}

func (s *ProcessSampler) Calculate(process domain.Process, now time.Time) float64 {
	if process.StartTime.IsZero() {
		return process.CPUPercent
	}
	key := processKey{pid: process.PID, startTime: process.StartTime}
	previous, ok := s.previous[key]
	if !ok {
		s.previous[key] = processSample{
			cpuSeconds: process.CPUTimeSeconds,
			readBytes:  process.DiskReadBytes,
			writeBytes: process.DiskWriteBytes,
			at:         now,
		}
		return process.CPUPercent
	}
	elapsed := now.Sub(previous.at).Seconds()
	cpuDelta := process.CPUTimeSeconds - previous.cpuSeconds
	s.previous[key] = processSample{
		cpuSeconds: process.CPUTimeSeconds,
		readBytes:  process.DiskReadBytes,
		writeBytes: process.DiskWriteBytes,
		at:         now,
	}
	if elapsed <= 0 || cpuDelta < 0 {
		return process.CPUPercent
	}
	return cpuDelta / elapsed * 100
}

// Rates turns cumulative disk counters into bytes per second, from the same
// samples the CPU rate uses: one sample serves every rate a page shows.
//
// A counter that went backwards means the process restarted or the platform
// reset it, and a negative rate is not a thing to show: the rate is zero
// until the next sample.
func (s *ProcessSampler) Rates(process domain.Process, now time.Time) (read, write float64) {
	if process.StartTime.IsZero() {
		return process.DiskReadRate, process.DiskWriteRate
	}
	key := processKey{pid: process.PID, startTime: process.StartTime}
	previous, ok := s.previous[key]
	if !ok {
		return 0, 0
	}
	elapsed := now.Sub(previous.at).Seconds()
	if elapsed <= 0 {
		return 0, 0
	}
	if process.DiskReadBytes >= previous.readBytes {
		read = float64(process.DiskReadBytes-previous.readBytes) / elapsed
	}
	if process.DiskWriteBytes >= previous.writeBytes {
		write = float64(process.DiskWriteBytes-previous.writeBytes) / elapsed
	}
	return read, write
}

func (s *ProcessSampler) Prune(current []domain.Process) {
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
