package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

type fakeProcessProvider struct {
	items []domain.Process
	err   error
}

func (f fakeProcessProvider) ListProcesses(context.Context) ([]domain.Process, error) {
	return f.items, f.err
}
func (f fakeProcessProvider) GetProcess(context.Context, int32) (*domain.Process, error) {
	return nil, domain.ErrProcessNotFound
}
func (f fakeProcessProvider) KillProcess(context.Context, int32) error { return nil }

func (f fakeProcessProvider) TerminateProcess(context.Context, int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

var _ ports.ProcessProvider = fakeProcessProvider{}

type recordingProcessProvider struct {
	items     []domain.Process
	process   *domain.Process
	listErr   error
	getErr    error
	listCalls int
	getCalls  int
	gotPID    int32
	onList    func(context.Context)
	onGet     func(context.Context)
}

func (p *recordingProcessProvider) ListProcesses(ctx context.Context) ([]domain.Process, error) {
	p.listCalls++
	if p.onList != nil {
		p.onList(ctx)
	}
	return p.items, p.listErr
}

func (p *recordingProcessProvider) GetProcess(ctx context.Context, pid int32) (*domain.Process, error) {
	p.getCalls++
	p.gotPID = pid
	if p.onGet != nil {
		p.onGet(ctx)
	}
	return p.process, p.getErr
}

func (p *recordingProcessProvider) KillProcess(context.Context, int32) error { return nil }

func (p *recordingProcessProvider) TerminateProcess(context.Context, int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

var _ ports.ProcessProvider = (*recordingProcessProvider)(nil)

func TestProcessServiceReturnsPartialResultWithoutFatalError(t *testing.T) {
	service := NewProcessService(fakeProcessProvider{
		items: []domain.Process{{PID: 1, Name: "one"}},
		err:   domain.ErrPartialResult,
	})
	service.now = func() time.Time { return time.Unix(200, 0) }
	result, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Warnings) != 1 || len(result.Data) != 1 {
		t.Fatalf("result = %#v", result)
	}
}

func TestProcessServicePropagatesFatalErrors(t *testing.T) {
	service := NewProcessService(fakeProcessProvider{err: context.DeadlineExceeded})
	if _, err := service.ListProcesses(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}

func TestProcessServiceListProcessesSortsCalculatesAndPrunesWithOneTimestamp(t *testing.T) {
	provider := &recordingProcessProvider{}
	service := NewProcessService(provider)
	start := time.Unix(100, 0)
	collectedAt := time.Unix(200, 0)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return collectedAt
	}

	provider.items = []domain.Process{
		{PID: 2, StartTime: start, CPUTimeSeconds: 2},
		{PID: 1, StartTime: start, CPUTimeSeconds: 1},
	}
	first, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if provider.listCalls != 1 || nowCalls != 1 {
		t.Fatalf("list calls = %d, now calls = %d", provider.listCalls, nowCalls)
	}
	if !first.Complete || len(first.Warnings) != 0 || first.Source != "gopsutil/process" || !first.CollectedAt.Equal(collectedAt) {
		t.Fatalf("first result = %#v", first)
	}
	if len(first.Data) != 2 || first.Data[0].PID != 1 || first.Data[1].PID != 2 {
		t.Fatalf("sorted processes = %#v", first.Data)
	}

	collectedAt = time.Unix(210, 0)
	provider.items = []domain.Process{{PID: 1, StartTime: start, CPUTimeSeconds: 3}}
	second, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if provider.listCalls != 2 || nowCalls != 2 {
		t.Fatalf("list calls = %d, now calls = %d", provider.listCalls, nowCalls)
	}
	if len(second.Data) != 1 || second.Data[0].CPUPercent != 20 {
		t.Fatalf("interval CPU result = %#v", second.Data)
	}

	collectedAt = time.Unix(220, 0)
	provider.items = []domain.Process{{PID: 2, StartTime: start, CPUTimeSeconds: 4, CPUPercent: 7}}
	third, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if provider.listCalls != 3 || nowCalls != 3 {
		t.Fatalf("list calls = %d, now calls = %d", provider.listCalls, nowCalls)
	}
	if len(third.Data) != 1 || third.Data[0].CPUPercent != 7 {
		t.Fatalf("pruned process result = %#v, want first-sample CPU 7", third.Data)
	}
}

func TestProcessServiceGetProcessPreservesPartialData(t *testing.T) {
	provider := &recordingProcessProvider{}
	service := NewProcessService(provider)
	start := time.Unix(100, 0)
	collectedAt := time.Unix(200, 0)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return collectedAt
	}

	provider.items = []domain.Process{{PID: 1, StartTime: start, CPUTimeSeconds: 1}}
	if _, err := service.ListProcesses(context.Background()); err != nil {
		t.Fatal(err)
	}

	collectedAt = time.Unix(210, 0)
	provider.process = &domain.Process{PID: 1, Name: "one", StartTime: start, CPUTimeSeconds: 3}
	provider.getErr = errors.Join(domain.ErrPartialResult, errors.New("status unavailable"))
	result, err := service.GetProcess(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if provider.getCalls != 1 || provider.gotPID != 1 || nowCalls != 2 {
		t.Fatalf("get calls = %d, pid = %d, now calls = %d", provider.getCalls, provider.gotPID, nowCalls)
	}
	if result.Complete || len(result.Warnings) != 1 || result.Data == nil || result.Data.PID != 1 {
		t.Fatalf("result = %#v", result)
	}
	if result.Data.CPUPercent != 20 {
		t.Fatalf("CPU = %v, want 20", result.Data.CPUPercent)
	}
	if result.Source != "gopsutil/process" || !result.CollectedAt.Equal(collectedAt) {
		t.Fatalf("metadata = %#v", result)
	}
}

// A detail read borrows the list's baseline without replacing it: the next
// scan must measure the interval between scans, not since the card opened.
func TestProcessServiceDetailReadDoesNotMoveTheListBaseline(t *testing.T) {
	provider := &recordingProcessProvider{}
	service := NewProcessService(provider)
	start := time.Unix(100, 0)
	collectedAt := time.Unix(200, 0)
	service.now = func() time.Time { return collectedAt }

	provider.items = []domain.Process{{PID: 1, StartTime: start, CPUTimeSeconds: 1}}
	if _, err := service.ListProcesses(context.Background()); err != nil {
		t.Fatal(err)
	}

	collectedAt = time.Unix(205, 0)
	provider.process = &domain.Process{PID: 1, StartTime: start, CPUTimeSeconds: 2}
	detail, err := service.GetProcess(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Data.CPUPercent != 20 {
		t.Fatalf("detail CPU = %v, want 20", detail.Data.CPUPercent)
	}

	collectedAt = time.Unix(210, 0)
	provider.items = []domain.Process{{PID: 1, StartTime: start, CPUTimeSeconds: 4}}
	result, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Data[0].CPUPercent; got != 30 {
		t.Fatalf("list CPU after a detail read = %v, want 30", got)
	}
}

func TestProcessServiceGetProcessDoesNotPruneOtherSamples(t *testing.T) {
	provider := &recordingProcessProvider{}
	service := NewProcessService(provider)
	start := time.Unix(100, 0)
	collectedAt := time.Unix(200, 0)
	service.now = func() time.Time { return collectedAt }

	provider.items = []domain.Process{
		{PID: 1, StartTime: start, CPUTimeSeconds: 1},
		{PID: 2, StartTime: start, CPUTimeSeconds: 2},
	}
	if _, err := service.ListProcesses(context.Background()); err != nil {
		t.Fatal(err)
	}

	provider.process = &domain.Process{PID: 1, StartTime: start, CPUTimeSeconds: 2}
	if _, err := service.GetProcess(context.Background(), 1); err != nil {
		t.Fatal(err)
	}

	collectedAt = time.Unix(210, 0)
	provider.items = []domain.Process{{PID: 2, StartTime: start, CPUTimeSeconds: 4, CPUPercent: 7}}
	result, err := service.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].CPUPercent != 20 {
		t.Fatalf("retained sample result = %#v, want interval CPU 20", result.Data)
	}
}

func TestProcessServiceGetProcessPropagatesFatalErrors(t *testing.T) {
	provider := &recordingProcessProvider{getErr: context.DeadlineExceeded}
	service := NewProcessService(provider)
	if _, err := service.GetProcess(context.Background(), 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
}

func TestProcessServiceGetProcessRejectsNilProcess(t *testing.T) {
	service := NewProcessService(&recordingProcessProvider{})
	if _, err := service.GetProcess(context.Background(), 1); !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("error = %v", err)
	}
}

func TestProcessServiceListProcessesChecksPreCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &recordingProcessProvider{items: []domain.Process{{PID: 1, Name: "one"}}}
	service := NewProcessService(provider)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return time.Unix(200, 0)
	}

	result, err := service.ListProcesses(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Process]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
	if provider.listCalls != 0 || nowCalls != 0 || len(service.sampler.previous) != 0 {
		t.Fatalf("list calls = %d, now calls = %d, samples = %d", provider.listCalls, nowCalls, len(service.sampler.previous))
	}
}

func TestProcessServiceGetProcessChecksPreCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	provider := &recordingProcessProvider{process: &domain.Process{PID: 1, Name: "one"}}
	service := NewProcessService(provider)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return time.Unix(200, 0)
	}

	result, err := service.GetProcess(ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(result, domain.Result[*domain.Process]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
	if provider.getCalls != 0 || nowCalls != 0 || len(service.sampler.previous) != 0 {
		t.Fatalf("get calls = %d, now calls = %d, samples = %d", provider.getCalls, nowCalls, len(service.sampler.previous))
	}
}

func TestProcessServiceListProcessesReturnsCancellationAfterProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	provider := &recordingProcessProvider{
		items:  []domain.Process{{PID: 1, Name: "one", StartTime: time.Unix(100, 0), CPUTimeSeconds: 1}},
		onList: func(context.Context) { cancel() },
	}
	service := NewProcessService(provider)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return time.Unix(200, 0)
	}

	result, err := service.ListProcesses(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(result, domain.Result[[]domain.Process]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
	if provider.listCalls != 1 || nowCalls != 0 || len(service.sampler.previous) != 0 {
		t.Fatalf("list calls = %d, now calls = %d, samples = %d", provider.listCalls, nowCalls, len(service.sampler.previous))
	}
}

func TestProcessServiceGetProcessReturnsCancellationAfterProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	process := &domain.Process{PID: 1, Name: "one", StartTime: time.Unix(100, 0), CPUTimeSeconds: 1, CPUPercent: 7}
	provider := &recordingProcessProvider{
		process: process,
		onGet:   func(context.Context) { cancel() },
	}
	service := NewProcessService(provider)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return time.Unix(200, 0)
	}

	result, err := service.GetProcess(ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(result, domain.Result[*domain.Process]{}) {
		t.Fatalf("result = %#v, want zero result", result)
	}
	if provider.getCalls != 1 || nowCalls != 0 || len(service.sampler.previous) != 0 {
		t.Fatalf("get calls = %d, now calls = %d, samples = %d", provider.getCalls, nowCalls, len(service.sampler.previous))
	}
	if process.CPUPercent != 7 {
		t.Fatalf("provider process was mutated: %#v", process)
	}
}

func TestProcessServiceDoesNotConvertJoinedContextErrorsToPartialResults(t *testing.T) {
	for _, method := range []string{"list", "get"} {
		for _, contextErr := range []error{context.Canceled, context.DeadlineExceeded} {
			t.Run(method+"/"+contextErr.Error(), func(t *testing.T) {
				providerErr := errors.Join(domain.ErrPartialResult, contextErr)
				provider := &recordingProcessProvider{
					items:   []domain.Process{{PID: 1, Name: "one", StartTime: time.Unix(100, 0)}},
					process: &domain.Process{PID: 1, Name: "one", StartTime: time.Unix(100, 0)},
					listErr: providerErr,
					getErr:  providerErr,
				}
				service := NewProcessService(provider)
				nowCalls := 0
				service.now = func() time.Time {
					nowCalls++
					return time.Unix(200, 0)
				}

				var result any
				var err error
				var zero any
				if method == "list" {
					got, callErr := service.ListProcesses(context.Background())
					result, err, zero = got, callErr, domain.Result[[]domain.Process]{}
				} else {
					got, callErr := service.GetProcess(context.Background(), 1)
					result, err, zero = got, callErr, domain.Result[*domain.Process]{}
				}
				if !errors.Is(err, contextErr) {
					t.Fatalf("error = %v, want %v", err, contextErr)
				}
				if !reflect.DeepEqual(result, zero) {
					t.Fatalf("result = %#v, want zero result", result)
				}
				if provider.listCalls+provider.getCalls != 1 || nowCalls != 0 || len(service.sampler.previous) != 0 {
					t.Fatalf("provider calls = %d, now calls = %d, samples = %d", provider.listCalls+provider.getCalls, nowCalls, len(service.sampler.previous))
				}
			})
		}
	}
}

func TestProcessServiceListProcessesReturnsCancellationDuringProcessing(t *testing.T) {
	tests := []struct {
		name        string
		cancelAt    int
		wantSamples int
	}{
		{name: "sorting", cancelAt: 3, wantSamples: 0},
		{name: "CPU sampling", cancelAt: 5, wantSamples: 1},
		{name: "after CPU sampling", cancelAt: 6, wantSamples: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &cancelOnErrCheckContext{Context: context.Background(), cancelAt: tt.cancelAt}
			provider := &recordingProcessProvider{items: []domain.Process{
				{PID: 2, StartTime: time.Unix(100, 0), CPUTimeSeconds: 2},
				{PID: 1, StartTime: time.Unix(100, 0), CPUTimeSeconds: 1},
			}}
			service := NewProcessService(provider)
			service.now = func() time.Time { return time.Unix(200, 0) }

			result, err := service.ListProcesses(ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if !reflect.DeepEqual(result, domain.Result[[]domain.Process]{}) {
				t.Fatalf("result = %#v, want zero result", result)
			}
			if ctx.checks != tt.cancelAt {
				t.Fatalf("context checks = %d, want %d", ctx.checks, tt.cancelAt)
			}
			if len(service.sampler.previous) != tt.wantSamples {
				t.Fatalf("samples = %d, want %d", len(service.sampler.previous), tt.wantSamples)
			}
		})
	}
}

func TestProcessServiceGetProcessReturnsCancellationAroundSampling(t *testing.T) {
	tests := []struct {
		name        string
		cancelAt    int
		wantNow     int
		wantSamples int
	}{
		{name: "before sampling", cancelAt: 3, wantNow: 0, wantSamples: 0},
		// The read borrows the list's baseline, so it records no sample of
		// its own for the list to inherit.
		{name: "after sampling", cancelAt: 4, wantNow: 1, wantSamples: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &cancelOnErrCheckContext{Context: context.Background(), cancelAt: tt.cancelAt}
			provider := &recordingProcessProvider{process: &domain.Process{
				PID:            1,
				StartTime:      time.Unix(100, 0),
				CPUTimeSeconds: 1,
			}}
			service := NewProcessService(provider)
			nowCalls := 0
			service.now = func() time.Time {
				nowCalls++
				return time.Unix(200, 0)
			}

			result, err := service.GetProcess(ctx, 1)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			if !reflect.DeepEqual(result, domain.Result[*domain.Process]{}) {
				t.Fatalf("result = %#v, want zero result", result)
			}
			if ctx.checks != tt.cancelAt || nowCalls != tt.wantNow || len(service.sampler.previous) != tt.wantSamples {
				t.Fatalf("context checks = %d, now calls = %d, samples = %d; want %d, %d, %d", ctx.checks, nowCalls, len(service.sampler.previous), tt.cancelAt, tt.wantNow, tt.wantSamples)
			}
		})
	}
}

func TestProcessServiceGetProcessPreservesNilPartialData(t *testing.T) {
	provider := &recordingProcessProvider{getErr: domain.ErrPartialResult}
	service := NewProcessService(provider)
	nowCalls := 0
	service.now = func() time.Time {
		nowCalls++
		return time.Unix(200, 0)
	}

	result, err := service.GetProcess(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.Data != nil || result.Complete || !reflect.DeepEqual(result.Warnings, []string{domain.ErrPartialResult.Error()}) {
		t.Fatalf("result = %#v", result)
	}
	if provider.getCalls != 1 || nowCalls != 1 {
		t.Fatalf("get calls = %d, now calls = %d", provider.getCalls, nowCalls)
	}
}

type fakeSummaryProvider struct {
	fakeProcessProvider
	summaryItems []domain.Process
	summaryCalls int
}

func (f *fakeSummaryProvider) ListProcessSummaries(context.Context) ([]domain.Process, error) {
	f.summaryCalls++
	return f.summaryItems, nil
}

var _ ports.ProcessSummaryProvider = (*fakeSummaryProvider)(nil)

func TestListProcessSummariesPrefersTheProvidersSummary(t *testing.T) {
	provider := &fakeSummaryProvider{
		fakeProcessProvider: fakeProcessProvider{items: []domain.Process{{PID: 1, Name: "full"}}},
		summaryItems:        []domain.Process{{PID: 2, Name: "summary"}},
	}
	service := NewProcessService(provider)
	service.now = func() time.Time { return time.Unix(200, 0) }

	result, err := service.ListProcessSummaries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if provider.summaryCalls != 1 {
		t.Fatalf("summary calls = %d, want 1", provider.summaryCalls)
	}
	if len(result.Data) != 1 || result.Data[0].PID != 2 {
		t.Fatalf("rows = %#v, want the provider's summary rows", result.Data)
	}
}

func TestListProcessSummariesFallsBackToTheFullList(t *testing.T) {
	service := NewProcessService(fakeProcessProvider{items: []domain.Process{{PID: 1, Name: "one"}}})
	service.now = func() time.Time { return time.Unix(200, 0) }

	result, err := service.ListProcessSummaries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].Name != "one" {
		t.Fatalf("rows = %#v, want the full list", result.Data)
	}
}

type fakeTableProvider struct {
	fakeProcessProvider
	tableItems []domain.Process
	tableCalls int
}

func (f *fakeTableProvider) ListProcessTable(context.Context) ([]domain.Process, error) {
	f.tableCalls++
	return f.tableItems, nil
}

var _ ports.ProcessTableProvider = (*fakeTableProvider)(nil)

func TestListProcessTablePrefersTheProvidersTableRead(t *testing.T) {
	provider := &fakeTableProvider{
		fakeProcessProvider: fakeProcessProvider{items: []domain.Process{{PID: 1, Name: "full"}}},
		tableItems:          []domain.Process{{PID: 2, Name: "table"}},
	}
	service := NewProcessService(provider)
	service.now = func() time.Time { return time.Unix(200, 0) }

	result, err := service.ListProcessTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if provider.tableCalls != 1 {
		t.Fatalf("table calls = %d, want 1", provider.tableCalls)
	}
	if len(result.Data) != 1 || result.Data[0].PID != 2 {
		t.Fatalf("rows = %#v, want the provider's table rows", result.Data)
	}
}

func TestListProcessTableFallsBackToTheFullList(t *testing.T) {
	service := NewProcessService(fakeProcessProvider{items: []domain.Process{{PID: 1, Name: "one"}}})
	service.now = func() time.Time { return time.Unix(200, 0) }

	result, err := service.ListProcessTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 1 || result.Data[0].Name != "one" {
		t.Fatalf("rows = %#v, want the full list", result.Data)
	}
}
