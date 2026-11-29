package service

import (
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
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

func TestSamplerReturnsCPUAndDiskRatesFromOneSample(t *testing.T) {
	// The report: every disk rate read 0 B/s. CPU and disk must be read from
	// the same previous sample; computing them one after the other used to
	// overwrite the counters the disk rate needed.
	sampler := NewProcessSampler()
	start := time.Unix(100, 0)
	sampler.Sample(domain.Process{
		PID: 10, StartTime: start,
		CPUTimeSeconds: 4, DiskReadBytes: 1000, DiskWriteBytes: 2000,
	}, time.Unix(110, 0))

	process := domain.Process{
		PID: 10, StartTime: start,
		CPUTimeSeconds: 6, DiskReadBytes: 1000 + 4096, DiskWriteBytes: 2000 + 2048,
	}
	cpu, read, write := sampler.Sample(process, time.Unix(112, 0))
	if cpu != 100 {
		t.Errorf("CPU = %v, want 100", cpu)
	}
	if read != 2048 {
		t.Errorf("read rate = %v, want 2048", read)
	}
	if write != 1024 {
		t.Errorf("write rate = %v, want 1024", write)
	}
}

func TestSamplerReportsNoNegativeDiskRateAfterAReset(t *testing.T) {
	sampler := NewProcessSampler()
	start := time.Unix(100, 0)
	sampler.Sample(domain.Process{PID: 10, StartTime: start, DiskReadBytes: 5000, DiskWriteBytes: 5000}, time.Unix(110, 0))
	_, read, write := sampler.Sample(domain.Process{PID: 10, StartTime: start, DiskReadBytes: 100, DiskWriteBytes: 200}, time.Unix(111, 0))
	if read != 0 || write != 0 {
		t.Errorf("rates after a reset = %v/%v, want 0/0", read, write)
	}
}
