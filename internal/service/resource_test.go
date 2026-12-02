package service

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

type resourceFakeSystem struct {
	files         []domain.FileOwner
	fileErr       error
	processFiles  []domain.FileOwner
	processErr    error
	handles       []domain.Handle
	handleErr     error
	processes     map[int32]*domain.Process
	processErrs   map[int32]error
	onGetProcess  func(context.Context, int32)
	gotPaths      []string
	gotPIDs       []int32
	listCalls     int
	fileCalls     int
	handleCalls   int
	processCalls  int
	getCalls      int
	networkCalled int

	releasedPIDs    []int32
	releasedHandles []uint64
	releasedPaths   []string
	releaseErr      error
}

func (f *resourceFakeSystem) ListProcesses(context.Context) ([]domain.Process, error) {
	f.listCalls++
	return nil, errors.New("full process list must not be used")
}

func (f *resourceFakeSystem) GetProcess(ctx context.Context, pid int32) (*domain.Process, error) {
	f.getCalls++
	f.gotPIDs = append(f.gotPIDs, pid)
	if f.onGetProcess != nil {
		f.onGetProcess(ctx, pid)
	}
	return f.processes[pid], f.processErrs[pid]
}

func (f *resourceFakeSystem) KillProcess(context.Context, int32) error { return nil }

// CloseFileHandle makes the fake a system a release can run on, and records
// what it was asked to close.
func (f *resourceFakeSystem) CloseFileHandle(_ context.Context, pid int32, handle uint64, path string) error {
	f.releasedPIDs = append(f.releasedPIDs, pid)
	f.releasedHandles = append(f.releasedHandles, handle)
	f.releasedPaths = append(f.releasedPaths, path)
	return f.releaseErr
}

func (f *resourceFakeSystem) TerminateProcess(context.Context, int32, domain.TerminationKind) error {
	return domain.ErrUnsupportedTermination
}

func (f *resourceFakeSystem) ListPorts(context.Context) ([]domain.Port, error) {
	f.networkCalled++
	return nil, nil
}

func (f *resourceFakeSystem) ListConnections(context.Context) ([]domain.Connection, error) {
	f.networkCalled++
	return nil, nil
}

func (f *resourceFakeSystem) FindFileOwners(_ context.Context, path string) ([]domain.FileOwner, error) {
	f.fileCalls++
	f.gotPaths = append(f.gotPaths, path)
	return f.files, f.fileErr
}

func (f *resourceFakeSystem) FindProcessFiles(_ context.Context, pid int32) ([]domain.FileOwner, error) {
	f.processCalls++
	f.gotPIDs = append(f.gotPIDs, pid)
	return f.processFiles, f.processErr
}

func (f *resourceFakeSystem) ListProcessHandles(_ context.Context, pid int32) ([]domain.Handle, error) {
	f.handleCalls++
	f.gotPIDs = append(f.gotPIDs, pid)
	return f.handles, f.handleErr
}

func TestResourceServicesUseProvidedProcessService(t *testing.T) {
	system := &resourceFakeSystem{}
	processes := NewProcessService(system)
	files := NewFileServiceWithProcessService(system, processes)
	handles := NewHandleServiceWithProcessService(system, processes)
	if files.processes != processes || handles.processes != processes {
		t.Fatalf("file processes = %p, handle processes = %p, want shared %p", files.processes, handles.processes, processes)
	}
}

func TestFileServicePreservesPartialRowsAndAssociatesNames(t *testing.T) {
	system := &resourceFakeSystem{
		files:     []domain.FileOwner{{PID: 9, Path: "/tmp/a", FD: "3"}},
		fileErr:   domain.ErrPartialResult,
		processes: map[int32]*domain.Process{9: {PID: 9, Name: "demo"}},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || result.Data[0].Process != "demo" || len(result.Warnings) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestFileServiceResolvesEachUniquePIDOnceAndUsesOnlyGetProcess(t *testing.T) {
	system := &resourceFakeSystem{
		files: []domain.FileOwner{
			{PID: 9, Path: "/tmp/b", FD: "4"},
			{PID: 9, Path: "/tmp/a", FD: "3"},
			{PID: 3, Path: "/tmp/c", FD: "5"},
		},
		processes: map[int32]*domain.Process{
			3: {PID: 3, Name: "three"},
			9: {PID: 9, Name: "nine"},
		},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if system.listCalls != 0 || system.getCalls != 2 {
		t.Fatalf("list calls = %d, get calls = %d; want 0/2", system.listCalls, system.getCalls)
	}
	if !reflect.DeepEqual(system.gotPIDs, []int32{3, 9}) {
		t.Fatalf("name lookup order = %v, want sorted unique PIDs", system.gotPIDs)
	}
	if len(result.Data) != 3 || result.Data[0].Process != "three" || result.Data[1].Process != "nine" || result.Data[2].Process != "nine" {
		t.Fatalf("unexpected data: %#v", result.Data)
	}
}

func TestFileServiceKeepsRowsWhenProcessNameLookupFails(t *testing.T) {
	system := &resourceFakeSystem{
		files: []domain.FileOwner{
			{PID: 1, Path: "/a", FD: "1"},
			{PID: 2, Path: "/b", FD: "2"},
			{PID: 3, Path: "/c", FD: "3"},
		},
		processes: map[int32]*domain.Process{
			1: {PID: 1, Name: ""},
			2: nil,
			3: nil,
		},
		processErrs: map[int32]error{
			2: domain.ErrProcessNotFound,
			3: domain.ErrPermissionDenied,
		},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 3 {
		t.Fatalf("result = %#v, want incomplete rows preserved", result)
	}
	if len(result.Warnings) != 3 {
		t.Fatalf("warnings = %#v, want one per unresolved PID", result.Warnings)
	}
	want := []struct {
		pid    string
		reason string
	}{
		{"PID 1", "process name is empty"},
		{"PID 2", "process not found"},
		{"PID 3", "permission denied"},
	}
	for _, tt := range want {
		found := false
		for _, warning := range result.Warnings {
			if strings.Contains(warning, tt.pid) && strings.Contains(warning, tt.reason) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("warnings = %#v, want %s with reason %q", result.Warnings, tt.pid, tt.reason)
		}
	}
}

func TestFileServiceEmitsOneAssociationWarningPerUnresolvedPID(t *testing.T) {
	system := &resourceFakeSystem{
		files: []domain.FileOwner{
			{PID: 2, Path: "/a", FD: "1"},
			{PID: 2, Path: "/b", FD: "2"},
		},
		processErrs: map[int32]error{2: domain.ErrProcessNotFound},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 2 || len(result.Warnings) != 1 || system.getCalls != 1 {
		t.Fatalf("result = %#v, get calls = %d; want two rows and one warning", result, system.getCalls)
	}
}

func TestFileServiceEmptyPartialNameCarriesProcessWarnings(t *testing.T) {
	system := &resourceFakeSystem{
		files:       []domain.FileOwner{{PID: 5, Path: "/a", FD: "1"}},
		processes:   map[int32]*domain.Process{5: {PID: 5, Name: ""}},
		processErrs: map[int32]error{5: errors.Join(domain.ErrPartialResult, errors.New("status unavailable"))},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || len(result.Warnings) != 2 {
		t.Fatalf("result = %#v, want empty-name and process warnings", result)
	}
	if !containsWarning(result.Warnings, "PID 5") || !containsWarning(result.Warnings, "status unavailable") {
		t.Fatalf("warnings = %#v", result.Warnings)
	}
}

func TestFileServiceNilPartialProcessDataCarriesProcessWarnings(t *testing.T) {
	processErr := errors.Join(domain.ErrPartialResult, errors.New("status unavailable"))
	system := &resourceFakeSystem{
		files:       []domain.FileOwner{{PID: 5, Path: "/a", FD: "1"}},
		processes:   map[int32]*domain.Process{5: nil},
		processErrs: map[int32]error{5: processErr},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || len(result.Warnings) != 2 {
		t.Fatalf("result = %#v, want nil-data process warning plus association warning", result)
	}
	if !containsWarning(result.Warnings, "status unavailable") || !containsWarning(result.Warnings, "PID 5") {
		t.Fatalf("warnings = %#v, want process warning and PID association warning", result.Warnings)
	}
}

func TestFileServiceUsesPartialProcessDataAndCarriesProcessWarnings(t *testing.T) {
	processErr := errors.Join(domain.ErrPartialResult, errors.New("status unavailable"))
	system := &resourceFakeSystem{
		files:       []domain.FileOwner{{PID: 7, Path: "/tmp/a", FD: "8"}},
		processes:   map[int32]*domain.Process{7: {PID: 7, Name: "demo"}},
		processErrs: map[int32]error{7: processErr},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Data) != 1 || result.Data[0].Process != "demo" {
		t.Fatalf("result = %#v, want partial name association", result)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "status unavailable") {
		t.Fatalf("warnings = %#v, want process partial warning", result.Warnings)
	}
}

func TestFileServiceSortsOwners(t *testing.T) {
	system := &resourceFakeSystem{
		files: []domain.FileOwner{
			{PID: 9, Path: "/b", FD: "2"},
			{PID: 9, Path: "/a", FD: "10"},
			{PID: 9, Path: "/a", FD: "9"},
			{PID: 1, Path: "/z", FD: "1"},
		},
		processes: map[int32]*domain.Process{1: {PID: 1, Name: "one"}, 9: {PID: 9, Name: "nine"}},
	}
	result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		pid  int32
		path string
		fd   string
	}{
		{1, "/z", "1"},
		{9, "/a", "9"},
		{9, "/a", "10"},
		{9, "/b", "2"},
	}
	for i := range want {
		got := result.Data[i]
		if got.PID != want[i].pid || got.Path != want[i].path || got.FD != want[i].fd {
			t.Fatalf("data[%d] = %#v, want %+v", i, got, want[i])
		}
	}
}

func TestHandleServiceAssociatesSortsAndPreservesPartialRows(t *testing.T) {
	system := &resourceFakeSystem{
		handles: []domain.Handle{
			{PID: 9, Type: "Event", HandleID: "20", Name: "b"},
			{PID: 9, Type: "File", HandleID: "10", Name: "z"},
			{PID: 1, Type: "File", HandleID: "1", Name: "a"},
		},
		handleErr: domain.ErrPartialResult,
		processes: map[int32]*domain.Process{1: {PID: 1, Name: "one"}, 9: {PID: 9, Name: "nine"}},
	}
	result, err := NewHandleService(system).ListProcessHandles(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete || len(result.Warnings) != 1 || len(result.Data) != 3 {
		t.Fatalf("result = %#v", result)
	}
	want := []domain.Handle{
		{PID: 1, Process: "one", Type: "File", HandleID: "1", Name: "a"},
		{PID: 9, Process: "nine", Type: "File", HandleID: "10", Name: "z"},
		{PID: 9, Process: "nine", Type: "Event", HandleID: "20", Name: "b"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("data = %#v, want %#v", result.Data, want)
	}
}

func TestHandleServiceSortsTypeAndNameWithinSamePIDAndHandleID(t *testing.T) {
	system := &resourceFakeSystem{
		handles: []domain.Handle{
			{PID: 9, Type: "File", HandleID: "30", Name: "b"},
			{PID: 9, Type: "File", HandleID: "30", Name: "a"},
			{PID: 9, Type: "Event", HandleID: "30", Name: "z"},
		},
		processes: map[int32]*domain.Process{9: {PID: 9, Name: "nine"}},
	}
	result, err := NewHandleService(system).ListProcessHandles(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.Handle{
		{PID: 9, Process: "nine", Type: "Event", HandleID: "30", Name: "z"},
		{PID: 9, Process: "nine", Type: "File", HandleID: "30", Name: "a"},
		{PID: 9, Process: "nine", Type: "File", HandleID: "30", Name: "b"},
	}
	if !reflect.DeepEqual(result.Data, want) {
		t.Fatalf("data = %#v, want %#v", result.Data, want)
	}
}

func TestResourceServicesReturnNonNilEmptySlices(t *testing.T) {
	system := &resourceFakeSystem{}
	files, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
	if err != nil {
		t.Fatal(err)
	}
	if files.Data == nil || len(files.Data) != 0 || !files.Complete {
		t.Fatalf("empty file result = %#v", files)
	}
	handles, err := NewHandleService(system).ListProcessHandles(context.Background(), 9)
	if err != nil {
		t.Fatal(err)
	}
	if handles.Data == nil || len(handles.Data) != 0 || !handles.Complete {
		t.Fatalf("empty handle result = %#v", handles)
	}
}

func TestResourceServicesPassProviderErrorsThrough(t *testing.T) {
	tests := []struct {
		name string
		err  error
		call func(*testing.T, *resourceFakeSystem) error
	}{
		{"owners_permission", domain.ErrPermissionDenied, func(t *testing.T, s *resourceFakeSystem) error {
			result, err := NewFileService(s).FindOwners(context.Background(), "/tmp/a")
			requireZeroResult(t, result)
			return err
		}},
		{"files_unsupported", domain.ErrUnsupported, func(t *testing.T, s *resourceFakeSystem) error {
			result, err := NewFileService(s).ListProcessFiles(context.Background(), 9)
			requireZeroResult(t, result)
			return err
		}},
		{"handles_not_found", domain.ErrProcessNotFound, func(t *testing.T, s *resourceFakeSystem) error {
			result, err := NewHandleService(s).ListProcessHandles(context.Background(), 9)
			requireZeroResult(t, result)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := &resourceFakeSystem{fileErr: tt.err, processErr: tt.err, handleErr: tt.err}
			if err := tt.call(t, system); !errors.Is(err, tt.err) {
				t.Fatalf("error = %v, want %v", err, tt.err)
			}
		})
	}
}

func TestResourceServicesContextErrorsWinOverPartialData(t *testing.T) {
	t.Run("pre_canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		system := &resourceFakeSystem{files: []domain.FileOwner{{PID: 9, Path: "/tmp/a"}}}
		result, err := NewFileService(system).FindOwners(ctx, "/tmp/a")
		if !errors.Is(err, context.Canceled) || result.Data != nil || system.fileCalls != 0 {
			t.Fatalf("result = %#v, error = %v, calls = %d", result, err, system.fileCalls)
		}
	})

	t.Run("provider_joined_partial_and_canceled", func(t *testing.T) {
		system := &resourceFakeSystem{
			files:   []domain.FileOwner{{PID: 9, Path: "/tmp/a"}},
			fileErr: errors.Join(domain.ErrPartialResult, context.Canceled),
		}
		result, err := NewFileService(system).FindOwners(context.Background(), "/tmp/a")
		if !errors.Is(err, context.Canceled) || result.Data != nil {
			t.Fatalf("result = %#v, error = %v", result, err)
		}
	})

	t.Run("cancel_during_name_lookup", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		system := &resourceFakeSystem{
			files: []domain.FileOwner{{PID: 9, Path: "/tmp/a"}},
			onGetProcess: func(context.Context, int32) {
				cancel()
			},
		}
		result, err := NewFileService(system).FindOwners(ctx, "/tmp/a")
		if !errors.Is(err, context.Canceled) || result.Data != nil || len(result.Warnings) != 0 {
			t.Fatalf("result = %#v, error = %v", result, err)
		}
	})
}

func TestResourceServicesValidateArgumentsWithoutCallingProviders(t *testing.T) {
	system := &resourceFakeSystem{}
	fileService := NewFileService(system)
	for _, path := range []string{"", " \t\n "} {
		if _, err := fileService.FindOwners(context.Background(), path); err == nil || system.fileCalls != 0 {
			t.Fatalf("path %q: error = %v, calls = %d; want argument error", path, err, system.fileCalls)
		}
	}
	for _, pid := range []int32{0, -1} {
		if _, err := fileService.ListProcessFiles(context.Background(), pid); err == nil || system.processCalls != 0 {
			t.Fatalf("file PID %d: error = %v, calls = %d", pid, err, system.processCalls)
		}
		if _, err := NewHandleService(system).ListProcessHandles(context.Background(), pid); err == nil || system.handleCalls != 0 {
			t.Fatalf("handle PID %d: error = %v, calls = %d", pid, err, system.handleCalls)
		}
	}
}

func TestFileServicePreservesPathWhitespaceForProvider(t *testing.T) {
	system := &resourceFakeSystem{}
	path := "  /tmp/a  "
	if _, err := NewFileService(system).FindOwners(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(system.gotPaths, []string{path}) {
		t.Fatalf("provider paths = %#v, want original %q", system.gotPaths, path)
	}
}

func TestResourceServicesUseOneUTCTimestampAndSource(t *testing.T) {
	zone := time.FixedZone("local", 3600)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, zone)
	system := &resourceFakeSystem{
		files:   []domain.FileOwner{{PID: 9, Path: "/a"}, {PID: 10, Path: "/b"}},
		handles: []domain.Handle{{PID: 9, Type: "File", HandleID: "1"}},
		processes: map[int32]*domain.Process{
			9:  {PID: 9, Name: "nine"},
			10: {PID: 10, Name: "ten"},
		},
	}
	nowCalls := 0
	fileService := NewFileService(system)
	fileService.source = "test-source"
	fileService.now = func() time.Time {
		nowCalls++
		return now
	}
	result, err := fileService.FindOwners(context.Background(), "/a")
	if err != nil {
		t.Fatal(err)
	}
	if nowCalls != 1 || result.Source != "test-source" || result.CollectedAt.Location() != time.UTC || !result.CollectedAt.Equal(now) {
		t.Fatalf("metadata = %#v, now calls = %d", result, nowCalls)
	}

	handleService := NewHandleService(system)
	handleService.source = "test-source"
	handleService.now = fileService.now
	if _, err := handleService.ListProcessHandles(context.Background(), 9); err != nil {
		t.Fatal(err)
	}
	if nowCalls != 2 {
		t.Fatalf("now calls = %d, want one per public call", nowCalls)
	}
}

func TestResourceServicesDefaultSourceMatchesPlatform(t *testing.T) {
	want, ok := map[string]string{
		"linux":   "linux-procfs",
		"darwin":  "darwin-libproc",
		"windows": "windows-nt",
	}[runtime.GOOS]
	if !ok {
		t.Skipf("no resource source mapping for %s", runtime.GOOS)
	}
	if got := resourceSource(); got != want {
		t.Fatalf("resourceSource() = %q, want %q", got, want)
	}
	system := &resourceFakeSystem{}
	if got := NewFileService(system).source; got != want {
		t.Fatalf("file service source = %q, want %q", got, want)
	}
	if got := NewHandleService(system).source; got != want {
		t.Fatalf("handle service source = %q, want %q", got, want)
	}
}

func requireZeroResult[T any](t *testing.T, result domain.Result[T]) {
	t.Helper()
	var zero T
	if !reflect.DeepEqual(result.Data, zero) || result.Complete || !result.CollectedAt.IsZero() || result.Source != "" || result.Warnings != nil {
		t.Fatalf("result = %#v, want zero envelope", result)
	}
}

func containsWarning(warnings []string, part string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, part) {
			return true
		}
	}
	return false
}

// Releasing a handle keeps the terminator's boundary: never this process, and
// never another user's. The handle is parsed after the ownership check, so a
// refused owner never reaches the platform.
func TestFileServiceReleaseHandleChecksWhoAndWhat(t *testing.T) {
	const path = "/tmp/locked"
	ownedBy := func(owner string) *resourceFakeSystem {
		return &resourceFakeSystem{processes: map[int32]*domain.Process{9: {PID: 9, Name: "nine", Username: owner}}}
	}

	t.Run("own process", func(t *testing.T) {
		err := NewFileService(&resourceFakeSystem{}).ReleaseHandle(context.Background(), int32(os.Getpid()), "55", path)
		if !errors.Is(err, ErrReleasingSelf) {
			t.Fatalf("error = %v, want ErrReleasingSelf", err)
		}
	})
	t.Run("another user", func(t *testing.T) {
		system := ownedBy("other")
		service := NewFileService(system)
		service.SetCurrentUserForTest("dev")
		err := service.ReleaseHandle(context.Background(), 9, "55", path)
		if !errors.Is(err, domain.ErrNotOwned) {
			t.Fatalf("error = %v, want ErrNotOwned", err)
		}
		if len(system.releasedPIDs) != 0 {
			t.Fatalf("released %v, want nothing closed", system.releasedPIDs)
		}
	})
	t.Run("owner unreadable", func(t *testing.T) {
		system := ownedBy("")
		service := NewFileService(system)
		service.SetCurrentUserForTest("dev")
		if err := service.ReleaseHandle(context.Background(), 9, "55", path); !errors.Is(err, domain.ErrNotOwned) {
			t.Fatalf("error = %v, want ErrNotOwned", err)
		}
	})
	t.Run("not a handle number", func(t *testing.T) {
		system := ownedBy("dev")
		service := NewFileService(system)
		service.SetCurrentUserForTest("dev")
		err := service.ReleaseHandle(context.Background(), 9, "abc", path)
		if err == nil || !strings.Contains(err.Error(), "not a handle number") {
			t.Fatalf("error = %v, want a handle-number refusal", err)
		}
		if len(system.releasedPIDs) != 0 {
			t.Fatalf("released %v, want nothing closed", system.releasedPIDs)
		}
	})
	t.Run("released", func(t *testing.T) {
		system := ownedBy("dev")
		service := NewFileService(system)
		service.SetCurrentUserForTest("dev")
		if err := service.ReleaseHandle(context.Background(), 9, "55", path); err != nil {
			t.Fatal(err)
		}
		if len(system.releasedPIDs) != 1 || system.releasedPIDs[0] != 9 ||
			system.releasedHandles[0] != 55 || system.releasedPaths[0] != path {
			t.Fatalf("released %v/%v/%v, want 9/55/%s",
				system.releasedPIDs, system.releasedHandles, system.releasedPaths, path)
		}
	})
}

// A descriptor number is a number: 9 comes before 10, not after it. A
// value that is not a number keeps text order at the end.
func TestDescriptorsSortByNumber(t *testing.T) {
	owners := []domain.FileOwner{
		{PID: 1, Path: "/a", FD: "10"},
		{PID: 1, Path: "/a", FD: "9"},
		{PID: 1, Path: "/a", FD: "100"},
		{PID: 1, Path: "/a", FD: "stdin"},
	}
	if err := sortFileOwners(context.Background(), owners); err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(owners))
	for i, owner := range owners {
		got[i] = owner.FD
	}
	want := []string{"9", "10", "100", "stdin"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("descriptor order = %v, want %v", got, want)
	}

	handles := []domain.Handle{
		{PID: 1, HandleID: "0x10", Name: "b"},
		{PID: 1, HandleID: "0x9", Name: "a"},
	}
	if err := sortHandles(context.Background(), handles); err != nil {
		t.Fatal(err)
	}
	if handles[0].HandleID != "0x10" || handles[1].HandleID != "0x9" {
		t.Fatalf("handle order = %v, want text order for non-numeric IDs", handles)
	}
}
