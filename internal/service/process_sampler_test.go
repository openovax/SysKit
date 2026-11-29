package service

import (
	"testing"
	"time"

	"syskit/internal/domain"
)

func TestSamplerUsesLifetimeAverageForFirstSample(t *testing.T) {
	sampler := NewProcessSampler()
	process := domain.Process{PID: 10, StartTime: time.Unix(100, 0), CPUPercent: 12.5, CPUTimeSeconds: 4}
	if got := sampler.Calculate(process, time.Unix(110, 0)); got != 12.5 {
		t.Fatalf("first sample = %v, want 12.5", got)
	}
}

func TestSamplerCalculatesIntervalAndHandlesPIDReuse(t *testing.T) {
	sampler := NewProcessSampler()
	start := time.Unix(100, 0)
	sampler.Calculate(domain.Process{PID: 10, StartTime: start, CPUTimeSeconds: 4}, time.Unix(110, 0))
	process := domain.Process{PID: 10, StartTime: start, CPUTimeSeconds: 6, CPUPercent: 99}
	if got := sampler.Calculate(process, time.Unix(112, 0)); got != 100 {
		t.Fatalf("interval CPU = %v, want 100", got)
	}
	reused := domain.Process{PID: 10, StartTime: time.Unix(111, 0), CPUTimeSeconds: 1, CPUPercent: 7}
	if got := sampler.Calculate(reused, time.Unix(112, 0)); got != 7 {
		t.Fatalf("reused PID CPU = %v, want lifetime average 7", got)
	}
}

func TestSamplerResetsOnBackwardClockAndPrunesVanishedProcesses(t *testing.T) {
	sampler := NewProcessSampler()
	start := time.Unix(100, 0)
	sampler.Calculate(domain.Process{PID: 1, StartTime: start, CPUTimeSeconds: 2}, time.Unix(110, 0))
	sampler.Calculate(domain.Process{PID: 2, StartTime: start, CPUTimeSeconds: 2}, time.Unix(110, 0))
	reset := domain.Process{PID: 1, StartTime: start, CPUTimeSeconds: 1, CPUPercent: 8}
	if got := sampler.Calculate(reset, time.Unix(109, 0)); got != 8 {
		t.Fatalf("reset CPU = %v, want 8", got)
	}
	sampler.Prune([]domain.Process{reset})
	if got := sampler.Calculate(domain.Process{PID: 2, StartTime: start, CPUTimeSeconds: 3, CPUPercent: 4}, time.Unix(111, 0)); got != 4 {
		t.Fatalf("pruned PID CPU = %v, want first-sample value 4", got)
	}
}

func TestSamplerDoesNotCacheMissingStartTime(t *testing.T) {
	sampler := NewProcessSampler()
	process := domain.Process{PID: 1, CPUPercent: 5, CPUTimeSeconds: 2}
	if got := sampler.Calculate(process, time.Unix(110, 0)); got != 5 {
		t.Fatalf("CPU = %v, want 5", got)
	}
	if got := sampler.Calculate(process, time.Unix(111, 0)); got != 5 {
		t.Fatalf("second CPU = %v, want 5", got)
	}
}
