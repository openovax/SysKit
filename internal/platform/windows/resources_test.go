//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
)

func TestWindowsResourceHelpers(t *testing.T) {
	t.Run("x64_entry_layout", func(t *testing.T) {
		var entry systemExtendedHandleEntry
		if unsafe.Sizeof(entry) != 40 {
			t.Fatalf("entry size = %d, want 40", unsafe.Sizeof(entry))
		}
		offsets := []struct {
			name string
			got  uintptr
			want uintptr
		}{
			{"object", unsafe.Offsetof(entry.Object), 0},
			{"pid", unsafe.Offsetof(entry.UniqueProcessId), 8},
			{"handle", unsafe.Offsetof(entry.HandleValue), 16},
			{"access", unsafe.Offsetof(entry.GrantedAccess), 24},
			{"back_trace", unsafe.Offsetof(entry.CreatorBackTraceIndex), 28},
			{"type", unsafe.Offsetof(entry.ObjectTypeIndex), 30},
			{"attributes", unsafe.Offsetof(entry.HandleAttributes), 32},
			{"reserved", unsafe.Offsetof(entry.Reserved), 36},
		}
		for _, offset := range offsets {
			if offset.got != offset.want {
				t.Errorf("%s offset = %d, want %d", offset.name, offset.got, offset.want)
			}
		}
		var info systemExtendedHandleInfo
		if unsafe.Sizeof(info) != 16 || unsafe.Offsetof(info.Reserved) != 8 {
			t.Fatalf("information header layout: size=%d reserved=%d, want size=16 reserved=8", unsafe.Sizeof(info), unsafe.Offsetof(info.Reserved))
		}
	})

	t.Run("access_mapping", func(t *testing.T) {
		tests := []struct {
			name   string
			access uint32
			want   string
		}{
			{"none", 0, ""},
			{"read", windows.FILE_READ_DATA, "read"},
			{"read_attributes", windows.FILE_READ_ATTRIBUTES, "read"},
			{"read_ea", windows.FILE_READ_EA, "read"},
			{"write", windows.FILE_WRITE_DATA, "write"},
			{"write_attributes", windows.FILE_WRITE_ATTRIBUTES, "write"},
			{"write_ea", windows.FILE_WRITE_EA, "write"},
			{"append", windows.FILE_APPEND_DATA, "write"},
			{"read_write", windows.FILE_READ_DATA | windows.FILE_WRITE_DATA, "read-write"},
			{"generic_read", windows.GENERIC_READ, "read"},
			{"generic_write", windows.GENERIC_WRITE, "write"},
			{"generic_read_write", windows.GENERIC_READ | windows.GENERIC_WRITE, "read-write"},
			{"unrelated", windows.DELETE | windows.FILE_EXECUTE | windows.SYNCHRONIZE, ""},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if got := windowsAccess(tt.access); got != tt.want {
					t.Fatalf("windowsAccess(%#x) = %q, want %q", tt.access, got, tt.want)
				}
			})
		}
	})

	t.Run("type_mapping", func(t *testing.T) {
		tests := map[string]string{
			"File":      "file",
			"NamedPipe": "pipe",
			"Socket":    "socket",
			"Event":     "event",
			"Key":       "registry",
			"Process":   "process",
			"Thread":    "thread",
			"Mutant":    "mutex",
			"Semaphore": "semaphore",
			"Timer":     "timer",
			"Other":     "unknown",
			"":          "unknown",
		}
		for name, want := range tests {
			if got := windowsHandleType(name); got != want {
				t.Errorf("windowsHandleType(%q) = %q, want %q", name, got, want)
			}
		}
	})

	t.Run("pid_filter_and_numeric_handle_sort", func(t *testing.T) {
		entries := []systemExtendedHandleEntry{
			{UniqueProcessId: 8, HandleValue: 10},
			{UniqueProcessId: 7, HandleValue: 10},
			{UniqueProcessId: 7, HandleValue: 2},
			{UniqueProcessId: 0, HandleValue: 1},
		}
		got := filterHandleEntries(entries, 7)
		want := []systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}, {UniqueProcessId: 7, HandleValue: 10}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("filterHandleEntries = %#v, want %#v", got, want)
		}
	})
}

func TestWindowsPathNormalization(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"drive", `\\?\C:\Temp\dir\..\file.txt`, `C:\Temp\file.txt`},
		{"unc", `\\?\UNC\Server\Share\dir\..\file.txt`, `\\Server\Share\file.txt`},
		{"plain_unc", `\\Server\Share\dir\..\file.txt`, `\\Server\Share\file.txt`},
		{"device", `\\?\Device\HarddiskVolume1\dir\..\file.txt`, `\\?\Device\HarddiskVolume1\file.txt`},
		{"device_dos_prefix", `\\.\C:\dir\..\file.txt`, `\\.\C:\file.txt`},
		{"pipe", `\\.\pipe\name`, `\\.\pipe\name`},
		{"volume_guid", `\\?\Volume{1234}\dir\..\file.txt`, `\\?\Volume{1234}\file.txt`},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeWindowsPath(tt.path); got != tt.want {
				t.Fatalf("normalizeWindowsPath(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestWindowsFileIdentity(t *testing.T) {
	info := windows.ByHandleFileInformation{
		VolumeSerialNumber: 0x12345678,
		FileIndexHigh:      0x01020304,
		FileIndexLow:       0xabcdef01,
	}
	got := identityFromFileInformation(info)
	want := fileIdentity{volumeSerialNumber: 0x12345678, fileIndex: 0x01020304abcdef01}
	if got != want {
		t.Fatalf("identity = %#v, want %#v", got, want)
	}
}

func TestParseHandleEntries(t *testing.T) {
	entrySize := int(unsafe.Sizeof(systemExtendedHandleEntry{}))
	headerSize := int(unsafe.Sizeof(systemExtendedHandleInfo{}))

	t.Run("valid", func(t *testing.T) {
		buffer := make([]byte, headerSize+2*entrySize)
		info := (*systemExtendedHandleInfo)(unsafe.Pointer(&buffer[0]))
		info.NumberOfHandles = 2
		entries := unsafe.Slice((*systemExtendedHandleEntry)(unsafe.Pointer(&buffer[headerSize])), 2)
		entries[0] = systemExtendedHandleEntry{UniqueProcessId: 7, HandleValue: 9}
		entries[1] = systemExtendedHandleEntry{UniqueProcessId: 8, HandleValue: 10}
		got, err := parseHandleEntries(buffer, uint32(len(buffer)))
		if err != nil || !reflect.DeepEqual(got, []systemExtendedHandleEntry{entries[0], entries[1]}) {
			t.Fatalf("entries = %#v, %v; want two parsed entries", got, err)
		}
	})

	tests := []struct {
		name     string
		size     int
		returned uint32
		count    uintptr
	}{
		{"returned_larger_than_buffer", headerSize, uint32(headerSize + 1), 0},
		{"returned_smaller_than_header", headerSize, uint32(headerSize - 1), 0},
		{"count_exceeds_returned_capacity", headerSize + 2*entrySize, uint32(headerSize + entrySize), 2},
		{"count_exceeds_actual_capacity", headerSize + entrySize, uint32(headerSize + 2*entrySize), 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buffer := make([]byte, tt.size)
			(*systemExtendedHandleInfo)(unsafe.Pointer(&buffer[0])).NumberOfHandles = tt.count
			got, err := parseHandleEntries(buffer, tt.returned)
			if err == nil || got != nil {
				t.Fatalf("entries = %#v, %v; want nil and malformed-buffer error", got, err)
			}
		})
	}

	t.Run("zero_handles", func(t *testing.T) {
		buffer := make([]byte, headerSize)
		got, err := parseHandleEntries(buffer, uint32(headerSize))
		if err != nil || len(got) != 0 {
			t.Fatalf("entries = %#v, %v; want complete empty snapshot", got, err)
		}
	})
}

func TestQueryHandlesRetriesSpecifiedStatusesAndUsesReturnedLength(t *testing.T) {
	statuses := []windows.NTStatus{
		windows.STATUS_INFO_LENGTH_MISMATCH,
		windows.STATUS_BUFFER_TOO_SMALL,
		windows.STATUS_BUFFER_OVERFLOW,
	}
	for _, status := range statuses {
		t.Run(fmt.Sprintf("%08x", uint32(status)), func(t *testing.T) {
			initial := 1 << 20
			required := uint32(initial + int(unsafe.Sizeof(systemExtendedHandleEntry{})) + int(unsafe.Sizeof(systemExtendedHandleInfo{})))
			var sizes []uint32
			query := func(class int32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
				sizes = append(sizes, size)
				if class != windows.SystemExtendedHandleInformation || buffer == nil {
					t.Fatalf("query class=%d buffer=%p", class, buffer)
				}
				if len(sizes) == 1 {
					*returned = required
					return status
				}
				if size != required {
					t.Fatalf("grown size = %d, want returned length %d", size, required)
				}
				writeHandleSnapshot(buffer, size, []systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 9}})
				*returned = required
				return nil
			}
			got, err := queryHandles(context.Background(), query)
			if err != nil || len(got) != 1 || got[0].HandleValue != 9 {
				t.Fatalf("entries = %#v, %v; want one handle", got, err)
			}
			if !reflect.DeepEqual(sizes, []uint32{uint32(initial), required}) {
				t.Fatalf("buffer sizes = %v, want [%d %d]", sizes, initial, required)
			}
		})
	}
}

func TestQueryHandlesGrowthGuards(t *testing.T) {
	t.Run("all_three_statuses_can_grow", func(t *testing.T) {
		required := []uint32{96, 160, 240}
		statuses := []windows.NTStatus{windows.STATUS_INFO_LENGTH_MISMATCH, windows.STATUS_BUFFER_TOO_SMALL, windows.STATUS_BUFFER_OVERFLOW}
		var sizes []uint32
		call := 0
		query := func(_ int32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
			sizes = append(sizes, size)
			call++
			if call <= len(statuses) {
				*returned = required[call-1]
				return statuses[call-1]
			}
			writeHandleSnapshot(buffer, size, nil)
			*returned = uint32(unsafe.Sizeof(systemExtendedHandleInfo{}))
			return nil
		}
		got, err := queryHandlesWithLimits(context.Background(), query, 64, 256)
		if err != nil || len(got) != 0 {
			t.Fatalf("entries = %#v, %v; want empty success", got, err)
		}
		if !reflect.DeepEqual(sizes, []uint32{64, 96, 160, 240}) {
			t.Fatalf("buffer sizes = %v, want [64 96 160 240]", sizes)
		}
	})

	tests := []struct {
		name     string
		initial  int
		max      int
		required uint32
		status   windows.NTStatus
		wantCall int
	}{
		{"zero_required_length", 64, 256, 0, windows.STATUS_INFO_LENGTH_MISMATCH, 1},
		{"required_above_cap", 64, 128, 129, windows.STATUS_BUFFER_TOO_SMALL, 1},
		{"no_growth_at_cap", 128, 128, 128, windows.STATUS_BUFFER_OVERFLOW, 1},
		{"terminal_status", 64, 256, 128, windows.STATUS_ACCESS_DENIED, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			query := func(_ int32, _ unsafe.Pointer, _ uint32, returned *uint32) error {
				calls++
				*returned = tt.required
				return tt.status
			}
			got, err := queryHandlesWithLimits(context.Background(), query, tt.initial, tt.max)
			if err == nil || got != nil || calls != tt.wantCall {
				t.Fatalf("entries = %#v, error = %v, calls = %d; want nil/error/%d", got, err, calls, tt.wantCall)
			}
			if !errors.Is(err, tt.status) {
				t.Fatalf("error = %v, want preserved NTSTATUS %v", err, tt.status)
			}
			if tt.status == windows.STATUS_ACCESS_DENIED && !errors.Is(err, domain.ErrPermissionDenied) {
				t.Fatalf("error = %v, want classified permission denial", err)
			}
		})
	}

	t.Run("non_growing_required_length_doubles", func(t *testing.T) {
		var sizes []uint32
		query := func(_ int32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
			sizes = append(sizes, size)
			if len(sizes) == 1 {
				*returned = 64
				return windows.STATUS_INFO_LENGTH_MISMATCH
			}
			writeHandleSnapshot(buffer, size, nil)
			*returned = uint32(unsafe.Sizeof(systemExtendedHandleInfo{}))
			return nil
		}
		if _, err := queryHandlesWithLimits(context.Background(), query, 64, 128); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(sizes, []uint32{64, 128}) {
			t.Fatalf("buffer sizes = %v, want [64 128]", sizes)
		}
	})

	t.Run("arithmetic_overflow_is_rejected", func(t *testing.T) {
		maxSize := int(^uint32(0))
		if _, err := nextHandleBufferSize(maxSize/2+1, 16, maxSize); err == nil {
			t.Fatal("nextHandleBufferSize accepted overflowing growth")
		}
	})
}

func TestQueryHandlesCancellationReturnsNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	query := func(_ int32, _ unsafe.Pointer, _ uint32, _ *uint32) error {
		calls++
		cancel()
		return windows.STATUS_INFO_LENGTH_MISMATCH
	}
	got, err := queryHandles(ctx, query)
	if got != nil || !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("entries = %#v, error = %v, calls = %d; want nil/context.Canceled/1", got, err, calls)
	}
}

func TestQueryObjectTypeUsesBoundedTwoCallProbe(t *testing.T) {
	buffer, returned := makeObjectTypeBuffer("File")
	query := func(handle windows.Handle, class uint32, destination unsafe.Pointer, size uint32, returnLength *uint32) error {
		if handle != 42 || class != 2 {
			t.Fatalf("query handle=%d class=%d, want 42/2", handle, class)
		}
		if destination == nil {
			if size != 0 {
				t.Fatalf("probe size = %d, want 0", size)
			}
			*returnLength = returned
			return windows.STATUS_INFO_LENGTH_MISMATCH
		}
		if size != returned || int(size) > len(buffer) {
			t.Fatalf("fetch size = %d, want %d", size, returned)
		}
		copyObjectTypeSnapshot(destination, size, buffer)
		*returnLength = returned
		return nil
	}
	got, err := queryObjectTypeWithLimit(context.Background(), query, 42, len(buffer))
	if err != nil || got != "File" {
		t.Fatalf("type = %q, %v; want File", got, err)
	}
}

func TestQueryObjectTypeRejectsInvalidProbe(t *testing.T) {
	tests := []struct {
		name     string
		status   windows.NTStatus
		required uint32
		max      int
	}{
		{"zero_length", windows.STATUS_INFO_LENGTH_MISMATCH, 0, 256},
		{"above_bound", windows.STATUS_INFO_LENGTH_MISMATCH, 257, 256},
		{"unexpected_success", 0, 32, 256},
		{"access_denied", windows.STATUS_ACCESS_DENIED, 32, 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			query := func(_ windows.Handle, _ uint32, _ unsafe.Pointer, _ uint32, returned *uint32) error {
				calls++
				*returned = tt.required
				return tt.status
			}
			got, err := queryObjectTypeWithLimit(context.Background(), query, 42, tt.max)
			if got != "" || err == nil || calls != 1 {
				t.Fatalf("type = %q, error = %v, calls = %d; want empty/error/1", got, err, calls)
			}
		})
	}
}

func TestDecodeObjectTypeNameValidatesByteLengths(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		buffer, returned := makeObjectTypeBuffer("NamedPipe")
		got, err := decodeObjectTypeName(buffer, returned)
		if err != nil || got != "NamedPipe" {
			t.Fatalf("name = %q, %v; want NamedPipe", got, err)
		}
	})

	t.Run("empty", func(t *testing.T) {
		buffer, returned := makeObjectTypeBuffer("")
		got, err := decodeObjectTypeName(buffer, returned)
		if err != nil || got != "" {
			t.Fatalf("name = %q, %v; want empty", got, err)
		}
	})

	headerSize := int(unsafe.Sizeof(windows.NTUnicodeString{}))
	tests := []struct {
		name   string
		mutate func(*windows.NTUnicodeString)
	}{
		{"odd_length", func(value *windows.NTUnicodeString) { value.Length = 3 }},
		{"odd_maximum", func(value *windows.NTUnicodeString) { value.MaximumLength = 3 }},
		{"length_above_maximum", func(value *windows.NTUnicodeString) { value.Length = value.MaximumLength + 2 }},
		{"nil_buffer", func(value *windows.NTUnicodeString) { value.Buffer = nil }},
		{"buffer_before_returned_region", func(value *windows.NTUnicodeString) {
			value.Buffer = (*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(value.Buffer)) - 2))
		}},
		{"buffer_after_returned_region", func(value *windows.NTUnicodeString) {
			value.Buffer = (*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(value.Buffer)) + 2))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buffer, returned := makeObjectTypeBuffer("File")
			tt.mutate((*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0])))
			got, err := decodeObjectTypeName(buffer, returned)
			if got != "" || err == nil {
				t.Fatalf("name = %q, error = %v; want empty and bounds error", got, err)
			}
		})
	}

	t.Run("returned_smaller_than_header", func(t *testing.T) {
		buffer, _ := makeObjectTypeBuffer("File")
		got, err := decodeObjectTypeName(buffer, uint32(headerSize-1))
		if got != "" || err == nil {
			t.Fatalf("name = %q, error = %v; want empty and bounds error", got, err)
		}
	})

	t.Run("returned_larger_than_buffer", func(t *testing.T) {
		buffer, returned := makeObjectTypeBuffer("File")
		got, err := decodeObjectTypeName(buffer, returned+2)
		if got != "" || err == nil {
			t.Fatalf("name = %q, error = %v; want empty and bounds error", got, err)
		}
	})
}

func TestWindowsProviderListsFilesAndHandles(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 10, GrantedAccess: windows.GENERIC_READ},
		{UniqueProcessId: 7, HandleValue: 2, GrantedAccess: windows.FILE_READ_DATA | windows.FILE_WRITE_DATA},
	})
	native.objectTypes[10] = "Mutant"
	native.objectTypes[2] = "File"
	native.paths[2] = `\\?\C:\Temp\dir\..\demo.txt`
	native.fileInfoErrors[2] = windows.ERROR_ACCESS_DENIED
	provider := newResourceProvider(native)

	files, err := provider.FindProcessFiles(context.Background(), 7)
	wantFiles := []domain.FileOwner{{
		PID:    7,
		Path:   `C:\Temp\demo.txt`,
		FD:     "2",
		Access: "read-write",
	}}
	if err != nil || !reflect.DeepEqual(files, wantFiles) {
		t.Fatalf("files = %#v, %v; want %#v", files, err, wantFiles)
	}
	if len(native.fileInfoCalls) != 0 {
		t.Fatalf("direct process file scan queried unnecessary identities: %v", native.fileInfoCalls)
	}

	handles, err := provider.ListProcessHandles(context.Background(), 7)
	wantHandles := []domain.Handle{
		{PID: 7, Type: "file", Name: `C:\Temp\demo.txt`, HandleID: "2"},
		{PID: 7, Type: "mutex", HandleID: "10"},
	}
	if err != nil || !reflect.DeepEqual(handles, wantHandles) {
		t.Fatalf("handles = %#v, %v; want %#v", handles, err, wantHandles)
	}
	if len(native.finalPathFlags) != 2 || native.finalPathFlags[0] != 0 || native.finalPathFlags[1] != 0 {
		t.Fatalf("final-path flags = %v, want normalized DOS flags 0", native.finalPathFlags)
	}
	if len(native.systemCalls) != 2 {
		t.Fatalf("system table calls = %d, want one per public scan", len(native.systemCalls))
	}
}

func TestWindowsProviderRequiresDiskFileBeforeOwnerEmission(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	native.fileTypes[2] = windows.FILE_TYPE_CHAR
	provider := newResourceProvider(native)

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if err != nil || len(files) != 0 {
		t.Fatalf("files = %#v, %v; want complete empty result", files, err)
	}
	handles, err := provider.ListProcessHandles(context.Background(), 7)
	want := []domain.Handle{{PID: 7, Type: "file", HandleID: "2"}}
	if err != nil || !reflect.DeepEqual(handles, want) {
		t.Fatalf("handles = %#v, %v; want unnamed file handle", handles, err)
	}
	if len(native.finalPathFlags) != 0 || len(native.fileInfoCalls) != 0 {
		t.Fatalf("non-disk file performed path/info queries: paths=%d info=%d", len(native.finalPathFlags), len(native.fileInfoCalls))
	}
}

func TestWindowsProviderPerHandleFailuresRetainRequestedRows(t *testing.T) {
	pathErr := windows.ERROR_ACCESS_DENIED
	typeErr := windows.STATUS_ACCESS_DENIED
	duplicateErr := windows.ERROR_ACCESS_DENIED
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 8},
		{UniqueProcessId: 7, HandleValue: 6},
		{UniqueProcessId: 7, HandleValue: 4},
		{UniqueProcessId: 7, HandleValue: 2},
	})
	native.paths[2] = `C:\Temp\good.txt`
	native.pathErrors[4] = pathErr
	native.objectTypeErrors[6] = typeErr
	native.objectTypes[8] = "Mutant"
	native.duplicateErrors[8] = duplicateErr
	provider := newResourceProvider(native)

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, pathErr) || !errors.Is(err, typeErr) || !errors.Is(err, duplicateErr) {
		t.Fatalf("files error = %v, want partial with all per-handle causes", err)
	}
	if len(files) != 1 || files[0].FD != "2" || files[0].Path != `C:\Temp\good.txt` {
		t.Fatalf("files = %#v, want only confirmed FD 2", files)
	}

	handles, err := provider.ListProcessHandles(context.Background(), 7)
	if !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, pathErr) || !errors.Is(err, typeErr) || !errors.Is(err, duplicateErr) {
		t.Fatalf("handles error = %v, want partial with all per-handle causes", err)
	}
	want := []domain.Handle{
		{PID: 7, Type: "file", Name: `C:\Temp\good.txt`, HandleID: "2"},
		{PID: 7, Type: "file", HandleID: "4"},
		{PID: 7, Type: "unknown", HandleID: "6"},
		{PID: 7, Type: "unknown", HandleID: "8"},
	}
	if !reflect.DeepEqual(handles, want) {
		t.Fatalf("handles = %#v, want %#v", handles, want)
	}
}

func TestWindowsProviderEmptyFailuresAreNotPartial(t *testing.T) {
	duplicateErr := windows.ERROR_ACCESS_DENIED
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	native.duplicateErrors[2] = duplicateErr
	provider := newResourceProvider(native)

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if len(files) != 0 || !errors.Is(err, duplicateErr) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, %v; want empty underlying failure without partial", files, err)
	}
	handles, err := provider.ListProcessHandles(context.Background(), 7)
	want := []domain.Handle{{PID: 7, Type: "unknown", HandleID: "2"}}
	if !reflect.DeepEqual(handles, want) || !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, duplicateErr) {
		t.Fatalf("handles = %#v, %v; want retained unknown handle and partial cause", handles, err)
	}
}

func TestWindowsProviderMapsProcessOpenErrorsAtPIDBoundary(t *testing.T) {
	tests := []struct {
		name     string
		cause    error
		sentinel error
	}{
		{"not_found", windows.ERROR_INVALID_PARAMETER, domain.ErrProcessNotFound},
		{"permission", windows.ERROR_ACCESS_DENIED, domain.ErrPermissionDenied},
		{"nt_permission", windows.STATUS_ACCESS_DENIED, domain.ErrPermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.openErrorsByPID[7] = []error{tt.cause}
			provider := newResourceProvider(native)
			files, err := provider.FindProcessFiles(context.Background(), 7)
			if len(files) != 0 || !errors.Is(err, tt.sentinel) || !errors.Is(err, tt.cause) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("files = %#v, error = %v; want no data, %v, and cause %v", files, err, tt.sentinel, tt.cause)
			}
			if len(native.duplicateCalls) != 0 {
				t.Fatalf("duplicated handles after process open failure: %#v", native.duplicateCalls)
			}
		})
	}
}

func TestWindowsProviderUsesMinimalRightsAndClosesOnlyOwnedHandles(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	native.paths[2] = `C:\Temp\demo.txt`
	provider := newResourceProvider(native)

	files, err := provider.FindProcessFiles(context.Background(), 7)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %#v, %v; want one file", files, err)
	}
	wantAccess := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_DUP_HANDLE)
	if len(native.openCalls) != 2 || native.openCalls[0].access != wantAccess || native.openCalls[1].access != wantAccess {
		t.Fatalf("open calls = %#v, want minimal rights for initial and identity reopen", native.openCalls)
	}
	if len(native.duplicateCalls) != 1 {
		t.Fatalf("duplicate calls = %#v, want one", native.duplicateCalls)
	}
	duplicate := native.duplicateCalls[0]
	if duplicate.sourceProcess != native.openHandles[0] || duplicate.sourceHandle != 2 || duplicate.targetProcess != windows.CurrentProcess() || duplicate.desiredAccess != 0 || duplicate.inherit || duplicate.options != windows.DUPLICATE_SAME_ACCESS {
		t.Fatalf("duplicate call = %#v, want same-access duplication into current process", duplicate)
	}
	if len(native.closeCalls) != 3 {
		t.Fatalf("close calls = %v, want duplicate plus two process handles", native.closeCalls)
	}
	if native.closeCalls[0] != duplicate.targetHandle || native.closeCalls[1] != native.openHandles[0] || native.closeCalls[2] != native.openHandles[1] {
		t.Fatalf("close order = %v, want duplicate, initial process, reopened process", native.closeCalls)
	}
	for _, closed := range native.closeCalls {
		if closed == 2 {
			t.Fatal("closed target process original handle")
		}
	}
	wantEvents := []string{"open:7", "duplicate:2", "close:1000", "close:100", "open:7", "close:101"}
	if !reflect.DeepEqual(native.events, wantEvents) {
		t.Fatalf("events = %v, want %v", native.events, wantEvents)
	}
}

func TestWindowsProviderIdentityChangeDiscardsDirectResults(t *testing.T) {
	for _, method := range []string{"files", "handles"} {
		t.Run(method, func(t *testing.T) {
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.paths[2] = `C:\Temp\demo.txt`
			native.creationsByPID[7] = []windows.Filetime{{LowDateTime: 1}, {LowDateTime: 2}}
			provider := newResourceProvider(native)
			var count int
			var err error
			if method == "files" {
				data, callErr := provider.FindProcessFiles(context.Background(), 7)
				count, err = len(data), callErr
			} else {
				data, callErr := provider.ListProcessHandles(context.Background(), 7)
				count, err = len(data), callErr
			}
			if count != 0 || !errors.Is(err, domain.ErrProcessNotFound) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("count = %d, error = %v; want no data and ErrProcessNotFound", count, err)
			}
			if len(native.closeCalls) != 3 {
				t.Fatalf("close calls = %v, want all owned handles closed", native.closeCalls)
			}
		})
	}
}

func TestWindowsProviderFinalDisappearanceRetainsConfirmedPartialRows(t *testing.T) {
	for _, method := range []string{"files", "handles"} {
		t.Run(method, func(t *testing.T) {
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.paths[2] = `C:\Temp\demo.txt`
			native.openErrorsByPID[7] = []error{nil, windows.ERROR_INVALID_PARAMETER}
			provider := newResourceProvider(native)
			var count int
			var err error
			if method == "files" {
				data, callErr := provider.FindProcessFiles(context.Background(), 7)
				count, err = len(data), callErr
			} else {
				data, callErr := provider.ListProcessHandles(context.Background(), 7)
				count, err = len(data), callErr
			}
			if count != 1 || !errors.Is(err, domain.ErrPartialResult) || !errors.Is(err, domain.ErrProcessNotFound) || !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				t.Fatalf("count = %d, error = %v; want confirmed row and partial not-found cause", count, err)
			}
		})
	}
}

func TestWindowsProviderOtherFinalIdentityFailuresDiscardRows(t *testing.T) {
	tests := []struct {
		name      string
		openError error
		timeError error
		sentinel  error
	}{
		{"reopen_permission", windows.ERROR_ACCESS_DENIED, nil, domain.ErrPermissionDenied},
		{"reopen_nt_permission", windows.STATUS_ACCESS_DENIED, nil, domain.ErrPermissionDenied},
		{"times_permission", nil, windows.ERROR_ACCESS_DENIED, domain.ErrPermissionDenied},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.paths[2] = `C:\Temp\demo.txt`
			if tt.openError != nil {
				native.openErrorsByPID[7] = []error{nil, tt.openError}
			}
			if tt.timeError != nil {
				native.timeErrorsByPID[7] = map[int]error{2: tt.timeError}
			}
			provider := newResourceProvider(native)
			files, err := provider.FindProcessFiles(context.Background(), 7)
			if len(files) != 0 || !errors.Is(err, tt.sentinel) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("files = %#v, error = %v; want no data and %v", files, err, tt.sentinel)
			}
		})
	}
}

func TestWindowsProviderFindOwnersUsesOneSnapshotAndNumericPIDOrder(t *testing.T) {
	query := `C:\Temp\missing.txt`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 10, HandleValue: 20},
		{UniqueProcessId: 2, HandleValue: 10},
		{UniqueProcessId: 0, HandleValue: 1},
	})
	native.paths[10] = query
	native.paths[20] = query
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	provider := newResourceProvider(native)

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(owners) != 2 || owners[0].PID != 2 || owners[1].PID != 10 {
		t.Fatalf("owners = %#v, want numeric PID order [2 10]", owners)
	}
	if len(native.systemCalls) != 1 {
		t.Fatalf("system table calls = %d, want exactly one snapshot", len(native.systemCalls))
	}
	if len(native.openCalls) != 4 || native.openCalls[0].pid != 2 || native.openCalls[2].pid != 10 {
		t.Fatalf("open calls = %#v, want PID groups scanned in numeric order", native.openCalls)
	}
}

// The probe handle names a file, so the index it reports is the File type's
// index. A handle of another type carries a different index and is skipped
// before the expensive duplicate and type query.
func TestWindowsProviderFiltersHandlesByTypeIndexBeforeDuplicating(t *testing.T) {
	query := `C:\Temp\missing.txt`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 10, ObjectTypeIndex: 3},
		{UniqueProcessId: 7, HandleValue: 2, ObjectTypeIndex: 7},
		{UniqueProcessId: 9, HandleValue: 4, ObjectTypeIndex: 7},
	})
	native.paths[2] = query
	native.paths[4] = query
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	provider := newResourceProvider(native)
	provider.probeFile = func() (fileTypeProbe, error) {
		return fileTypeProbe{pid: 7, handle: 2, cleanup: func() {}}, nil
	}

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.FileOwner{
		{PID: 7, Path: query, FD: "2"},
		{PID: 9, Path: query, FD: "4"},
	}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want only the file-typed handles %#v", owners, want)
	}
	for _, call := range native.duplicateCalls {
		if call.sourceHandle == 10 {
			t.Fatalf("a non-file handle was duplicated: %#v", native.duplicateCalls)
		}
	}
}

// A probe the snapshot does not contain - a platform quirk, or a probe taken
// wrong - leaves the scan unfiltered rather than answering with a subset.
func TestWindowsProviderScansEveryHandleWhenTheProbeIsUnknown(t *testing.T) {
	query := `C:\Temp\missing.txt`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 10, ObjectTypeIndex: 3},
		{UniqueProcessId: 7, HandleValue: 2, ObjectTypeIndex: 7},
	})
	native.objectTypes[10] = "Event"
	native.paths[2] = query
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	provider := newResourceProvider(native)
	provider.probeFile = func() (fileTypeProbe, error) {
		return fileTypeProbe{pid: 42, handle: 999, cleanup: func() {}}, nil
	}

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil || len(owners) != 1 || owners[0].FD != "2" {
		t.Fatalf("owners = %#v, %v; want the file handle found by an unfiltered scan", owners, err)
	}
	if len(native.duplicateCalls) != 2 {
		t.Fatalf("duplicate calls = %#v, want every handle scanned", native.duplicateCalls)
	}
}

func TestWindowsProviderProbeFailureLeavesTheScanUnfiltered(t *testing.T) {
	query := `C:\Temp\missing.txt`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 2, ObjectTypeIndex: 7},
	})
	native.paths[2] = query
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	provider := newResourceProvider(native)
	provider.probeFile = func() (fileTypeProbe, error) {
		return fileTypeProbe{}, windows.ERROR_ACCESS_DENIED
	}

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil || len(owners) != 1 || owners[0].FD != "2" {
		t.Fatalf("owners = %#v, %v; want the owners found without a probe", owners, err)
	}
}

func TestWindowsProviderTypeIndexFilterKeepsUnclassifiedEntries(t *testing.T) {
	entries := []systemExtendedHandleEntry{
		{UniqueProcessId: 1, HandleValue: 1, ObjectTypeIndex: 7},
		{UniqueProcessId: 1, HandleValue: 2, ObjectTypeIndex: 3},
		{UniqueProcessId: 1, HandleValue: 3, ObjectTypeIndex: 0},
	}
	filtered := filterEntriesByObjectType(entries, 7)
	if len(filtered) != 2 || filtered[0].HandleValue != 1 || filtered[1].HandleValue != 3 {
		t.Fatalf("filtered = %#v, want the file and unclassified handles", filtered)
	}
	if index, ok := objectTypeIndexOf(entries, 1, 3); ok || index != 0 {
		t.Fatalf("an unclassified entry named type index %d, %v; want no answer", index, ok)
	}
	if index, ok := objectTypeIndexOf(entries, 1, 1); !ok || index != 7 {
		t.Fatalf("known entry named type index %d, %v; want 7", index, ok)
	}
}

func TestWindowsProviderMissingTargetUsesCaseInsensitiveNormalizedFallback(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 2, HandleValue: 10},
		{UniqueProcessId: 3, HandleValue: 20},
	})
	native.paths[10] = `\\?\c:\temp\.\missing.txt`
	native.paths[20] = `C:\Temp\other.txt`
	native.fileInfoErrors[10] = windows.ERROR_ACCESS_DENIED
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	provider := newResourceProvider(native)

	owners, err := provider.FindFileOwners(context.Background(), `C:\Temp\.\MISSING.txt`)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.FileOwner{{PID: 2, Path: `c:\temp\missing.txt`, FD: "10"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want %#v", owners, want)
	}
	if len(native.fileInfoCalls) != 0 {
		t.Fatalf("missing-target path fallback queried unnecessary identities: %v", native.fileInfoCalls)
	}
}

func TestWindowsProviderExistingTargetUsesIdentityOnly(t *testing.T) {
	query := `C:\Temp\target.txt`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 2, HandleValue: 2},
		{UniqueProcessId: 10, HandleValue: 10},
	})
	native.paths[2] = query
	native.paths[10] = `C:\Temp\hardlink.txt`
	native.targetInfo = testFileInformation(7, 0x0102030405060708)
	native.fileInfoByHandle[2] = testFileInformation(7, 0x1112131415161718)
	native.fileInfoByHandle[10] = testFileInformation(7, 0x0102030405060708)
	provider := newResourceProvider(native)

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.FileOwner{{PID: 10, Path: `C:\Temp\hardlink.txt`, FD: "10"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want identity-matched hard link only", owners)
	}
	if len(native.createFileCalls) != 1 {
		t.Fatalf("CreateFile calls = %d, want one query target open", len(native.createFileCalls))
	}
	call := native.createFileCalls[0]
	wantAccess := uint32(windows.FILE_READ_ATTRIBUTES)
	wantShare := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	if call.path != filepath.Clean(query) || call.access != wantAccess || call.share != wantShare || call.security != nil || call.creation != windows.OPEN_EXISTING || call.flags != windows.FILE_FLAG_BACKUP_SEMANTICS || call.template != 0 {
		t.Fatalf("CreateFile call = %#v, want read-attributes/share-all/open-existing/backup-semantics", call)
	}
	if !reflect.DeepEqual(native.closeCalls, []windows.Handle{5000, 1000, 100, 101, 1001, 102, 103}) {
		t.Fatalf("close calls = %v, want query target and all owned process/duplicate handles", native.closeCalls)
	}
}

func TestWindowsProviderQueryTargetMissingVersusOpenFailures(t *testing.T) {
	tests := []struct {
		name      string
		cause     error
		wantOwner bool
		sentinel  error
	}{
		{"file_missing", windows.ERROR_FILE_NOT_FOUND, true, nil},
		{"path_missing", windows.ERROR_PATH_NOT_FOUND, true, nil},
		{"permission", windows.ERROR_ACCESS_DENIED, false, domain.ErrPermissionDenied},
		{"nt_permission", windows.STATUS_ACCESS_DENIED, false, domain.ErrPermissionDenied},
		{"sharing", windows.ERROR_SHARING_VIOLATION, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			query := `C:\Temp\missing.txt`
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.paths[2] = query
			native.createFileErr = tt.cause
			provider := newResourceProvider(native)
			owners, err := provider.FindFileOwners(context.Background(), query)
			for _, closed := range native.closeCalls {
				if closed == windows.InvalidHandle {
					t.Fatalf("close calls = %v, want no INVALID_HANDLE_VALUE cleanup", native.closeCalls)
				}
			}
			if tt.wantOwner {
				if err != nil {
					t.Fatalf("owners error = %v, want successful missing-target fallback", err)
				}
				want := []domain.FileOwner{{PID: 7, Path: query, FD: "2"}}
				if !reflect.DeepEqual(owners, want) {
					t.Fatalf("owners = %#v, want %#v", owners, want)
				}
				if len(native.systemCalls) != 1 {
					t.Fatalf("table calls = %d, want one fallback scan", len(native.systemCalls))
				}
				if errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("error = %v, want no partial result", err)
				}
			} else {
				if !errors.Is(err, tt.cause) {
					t.Fatalf("owners error = %v, want preserved cause %v", err, tt.cause)
				}
				if tt.sentinel != nil && !errors.Is(err, tt.sentinel) {
					t.Fatalf("owners error = %v, want %v", err, tt.sentinel)
				}
				if len(owners) != 0 || len(native.systemCalls) != 0 || len(native.closeCalls) != 0 {
					t.Fatalf("owners = %#v, table calls = %d, close calls = %v; want no fallback, scan, or cleanup after open failure", owners, len(native.systemCalls), native.closeCalls)
				}
				if errors.Is(err, domain.ErrPartialResult) {
					t.Fatalf("error = %v, want no empty partial result", err)
				}
			}
		})
	}
}

func TestWindowsProviderQueryTargetCancellationClosesOnlyOwnedHandle(t *testing.T) {
	tests := []struct {
		name          string
		createFileErr error
		wantClose     []windows.Handle
	}{
		{"opened_target", nil, []windows.Handle{5000}},
		{"failed_target", windows.ERROR_ACCESS_DENIED, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			native := newFakeNativeAPI(nil)
			native.createFileErr = tt.createFileErr
			native.createFileHook = func(*uint16) { cancel() }
			provider := newResourceProvider(native)

			owners, err := provider.FindFileOwners(ctx, `C:\Temp\target.txt`)
			if owners != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("owners = %#v, error = %v; want nil/context.Canceled", owners, err)
			}
			if !reflect.DeepEqual(native.closeCalls, tt.wantClose) {
				t.Fatalf("close calls = %v, want only owned handles %v", native.closeCalls, tt.wantClose)
			}
			if len(native.systemCalls) != 0 {
				t.Fatalf("table calls = %d, want no scan after target cancellation", len(native.systemCalls))
			}
		})
	}
}

func TestWindowsProviderHandleTablePermissionErrors(t *testing.T) {
	tests := []struct {
		name string
		call func(context.Context, *ResourceProvider) (bool, error)
	}{
		{"FindFileOwners", func(ctx context.Context, provider *ResourceProvider) (bool, error) {
			data, err := provider.FindFileOwners(ctx, `C:\Temp\target.txt`)
			return data == nil, err
		}},
		{"FindProcessFiles", func(ctx context.Context, provider *ResourceProvider) (bool, error) {
			data, err := provider.FindProcessFiles(ctx, 7)
			return data == nil, err
		}},
		{"ListProcessHandles", func(ctx context.Context, provider *ResourceProvider) (bool, error) {
			data, err := provider.ListProcessHandles(ctx, 7)
			return data == nil, err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
			native.systemErr = windows.STATUS_ACCESS_DENIED
			provider := newResourceProvider(native)

			nilData, err := tt.call(context.Background(), provider)
			if !nilData {
				t.Fatal("data is non-nil, want nil")
			}
			if !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, windows.STATUS_ACCESS_DENIED) {
				t.Fatalf("error = %v, want ErrPermissionDenied and preserved STATUS_ACCESS_DENIED", err)
			}
			if errors.Is(err, domain.ErrPartialResult) {
				t.Fatalf("error = %v, want no partial result", err)
			}
			if len(native.systemCalls) != 1 {
				t.Fatalf("table calls = %d, want one terminal query", len(native.systemCalls))
			}
			if len(native.openCalls) != 0 || len(native.duplicateCalls) != 0 {
				t.Fatalf("process opens = %d, duplicate calls = %d; want no scan after table failure", len(native.openCalls), len(native.duplicateCalls))
			}
		})
	}
}

func TestWindowsProviderQueryTargetInfoFailureClosesHandle(t *testing.T) {
	native := newFakeNativeAPI(nil)
	native.targetInfoErr = windows.ERROR_ACCESS_DENIED
	provider := newResourceProvider(native)
	owners, err := provider.FindFileOwners(context.Background(), `C:\Temp\target.txt`)
	if owners != nil || !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("owners = %#v, error = %v; want classified target identity failure", owners, err)
	}
	if !reflect.DeepEqual(native.closeCalls, []windows.Handle{5000}) {
		t.Fatalf("close calls = %v, want query target handle closed", native.closeCalls)
	}
}

func TestWindowsProviderWholeSystemPartialAggregation(t *testing.T) {
	query := `C:\Temp\missing.txt`
	tests := []struct {
		name      string
		entries   []systemExtendedHandleEntry
		openError map[uint32][]error
		paths     map[windows.Handle]string
		wantPID   int32
		wantPart  bool
	}{
		{
			name: "all_denied_without_clean_group",
			entries: []systemExtendedHandleEntry{
				{UniqueProcessId: 2, HandleValue: 2},
				{UniqueProcessId: 10, HandleValue: 10},
			},
			openError: map[uint32][]error{2: {windows.ERROR_ACCESS_DENIED}, 10: {windows.ERROR_ACCESS_DENIED}},
		},
		{
			name: "clean_empty_group_makes_failures_partial",
			entries: []systemExtendedHandleEntry{
				{UniqueProcessId: 2, HandleValue: 2},
				{UniqueProcessId: 7, HandleValue: 70},
				{UniqueProcessId: 10, HandleValue: 10},
			},
			openError: map[uint32][]error{2: {windows.ERROR_ACCESS_DENIED}, 10: {windows.ERROR_ACCESS_DENIED}},
			wantPart:  true,
		},
		{
			name: "confirmed_owner_makes_failures_partial",
			entries: []systemExtendedHandleEntry{
				{UniqueProcessId: 2, HandleValue: 2},
				{UniqueProcessId: 7, HandleValue: 7},
			},
			openError: map[uint32][]error{2: {windows.ERROR_ACCESS_DENIED}},
			paths:     map[windows.Handle]string{7: query},
			wantPID:   7,
			wantPart:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			native := newFakeNativeAPI(tt.entries)
			native.createFileErr = windows.ERROR_FILE_NOT_FOUND
			native.openErrorsByPID = tt.openError
			native.objectTypes[70] = "Mutant"
			for handle, path := range tt.paths {
				native.paths[handle] = path
			}
			provider := newResourceProvider(native)
			owners, err := provider.FindFileOwners(context.Background(), query)
			if !errors.Is(err, domain.ErrPermissionDenied) || !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				t.Fatalf("owners error = %v, want classified permission causes", err)
			}
			if errors.Is(err, domain.ErrPartialResult) != tt.wantPart {
				t.Fatalf("owners error = %v, want partial=%v", err, tt.wantPart)
			}
			if tt.wantPID == 0 {
				if len(owners) != 0 {
					t.Fatalf("owners = %#v, want empty", owners)
				}
			} else if len(owners) != 1 || owners[0].PID != tt.wantPID {
				t.Fatalf("owners = %#v, want PID %d", owners, tt.wantPID)
			}
		})
	}
}

func TestWindowsProviderPreCanceledEntriesDoNoWork(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	provider := newResourceProvider(native)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	files, err := provider.FindProcessFiles(ctx, 7)
	if files != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, %v; want nil/context.Canceled", files, err)
	}
	handles, err := provider.ListProcessHandles(ctx, 7)
	if handles != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("handles = %#v, %v; want nil/context.Canceled", handles, err)
	}
	owners, err := provider.FindFileOwners(ctx, `C:\Temp\missing.txt`)
	if owners != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, %v; want nil/context.Canceled", owners, err)
	}
	if len(native.systemCalls) != 0 || len(native.openCalls) != 0 || len(native.createFileCalls) != 0 {
		t.Fatalf("pre-canceled calls performed work: table=%d open=%d target=%d", len(native.systemCalls), len(native.openCalls), len(native.createFileCalls))
	}
}

func TestWindowsProviderCancellationDuringHandleScanReturnsNilAndClosesOwnedHandles(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 7, HandleValue: 2},
		{UniqueProcessId: 7, HandleValue: 4},
	})
	native.paths[2] = `C:\Temp\good.txt`
	native.duplicateHook = func(_ windows.Handle, call int) {
		if call == 2 {
			cancel()
		}
	}
	provider := newResourceProvider(native)
	files, err := provider.FindProcessFiles(ctx, 7)
	if files != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("files = %#v, %v; want nil/context.Canceled", files, err)
	}
	if len(native.closeCalls) != 3 {
		t.Fatalf("close calls = %v, want two duplicates and initial process closed", native.closeCalls)
	}
	for _, handle := range native.closeCalls {
		if handle == 2 || handle == 4 {
			t.Fatalf("closed target original handle %d", handle)
		}
	}
}

func TestWindowsProviderCancellationAfterFinalIdentityReturnsNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	native.paths[2] = `C:\Temp\demo.txt`
	native.timeHook = func(_ uint32, call int) {
		if call == 2 {
			cancel()
		}
	}
	provider := newResourceProvider(native)
	handles, err := provider.ListProcessHandles(ctx, 7)
	if handles != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("handles = %#v, %v; want nil/context.Canceled", handles, err)
	}
	if len(native.closeCalls) != 3 {
		t.Fatalf("close calls = %v, want all owned handles closed", native.closeCalls)
	}
}

func TestWindowsProviderCancellationDuringOwnerPIDLoopReturnsNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	native := newFakeNativeAPI([]systemExtendedHandleEntry{
		{UniqueProcessId: 2, HandleValue: 2},
		{UniqueProcessId: 10, HandleValue: 10},
	})
	native.paths[2] = `C:\Temp\missing.txt`
	native.paths[10] = `C:\Temp\missing.txt`
	native.createFileErr = windows.ERROR_FILE_NOT_FOUND
	native.openHook = func(pid uint32, _ int) {
		if pid == 10 {
			cancel()
		}
	}
	provider := newResourceProvider(native)
	owners, err := provider.FindFileOwners(ctx, `C:\Temp\missing.txt`)
	if owners != nil || !errors.Is(err, context.Canceled) || errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners = %#v, %v; want nil/context.Canceled", owners, err)
	}
}

func TestWindowsProviderCanBeSharedByConcurrentScans(t *testing.T) {
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 7, HandleValue: 2}})
	native.paths[2] = `C:\Temp\demo.txt`
	provider := newResourceProvider(native)
	const scans = 24
	const ownerScans = scans / 3
	errs := make(chan error, scans)
	var wg sync.WaitGroup
	wg.Add(scans)
	for i := 0; i < scans; i++ {
		go func(index int) {
			defer wg.Done()
			switch index % 3 {
			case 0:
				files, err := provider.FindProcessFiles(context.Background(), 7)
				if err != nil || len(files) != 1 || files[0].FD != "2" {
					errs <- fmt.Errorf("concurrent file scan: %#v, %v", files, err)
				}
			case 1:
				handles, err := provider.ListProcessHandles(context.Background(), 7)
				if err != nil || len(handles) != 1 || handles[0].HandleID != "2" {
					errs <- fmt.Errorf("concurrent handle scan: %#v, %v", handles, err)
				}
			case 2:
				owners, err := provider.FindFileOwners(context.Background(), `C:\Temp\demo.txt`)
				if err != nil || len(owners) != 1 || owners[0].PID != 7 {
					errs <- fmt.Errorf("concurrent owner scan: %#v, %v", owners, err)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(native.createFileCalls) != ownerScans {
		t.Errorf("CreateFile calls = %d, want %d successful query-target opens", len(native.createFileCalls), ownerScans)
	}
	if len(native.queryTargetHandles) != ownerScans {
		t.Errorf("unique query target handles = %d, want %d", len(native.queryTargetHandles), ownerScans)
	}
	closeCounts := make(map[windows.Handle]int, len(native.queryTargetHandles))
	for _, handle := range native.closeCalls {
		closeCounts[handle]++
	}
	for handle := range native.queryTargetHandles {
		if count := closeCounts[handle]; count != 1 {
			t.Errorf("query target handle %d closed %d times, want exactly once", handle, count)
		}
	}
}

func writeHandleSnapshot(buffer unsafe.Pointer, size uint32, entries []systemExtendedHandleEntry) {
	headerSize := int(unsafe.Sizeof(systemExtendedHandleInfo{}))
	entrySize := int(unsafe.Sizeof(systemExtendedHandleEntry{}))
	required := headerSize + len(entries)*entrySize
	if int(size) < required {
		panic("test snapshot does not fit buffer")
	}
	info := (*systemExtendedHandleInfo)(buffer)
	info.NumberOfHandles = uintptr(len(entries))
	if len(entries) > 0 {
		destination := unsafe.Slice((*systemExtendedHandleEntry)(unsafe.Add(buffer, headerSize)), len(entries))
		copy(destination, entries)
	}
}

// copyObjectTypeSnapshot copies a fixture into the caller's buffer and
// rebases TypeName.Buffer like NtQueryObject does. A plain byte copy would
// leave the string pointer aimed at the fixture's own allocation.
func copyObjectTypeSnapshot(destination unsafe.Pointer, size uint32, fixture []byte) {
	source := (*windows.NTUnicodeString)(unsafe.Pointer(&fixture[0]))
	copy(unsafe.Slice((*byte)(destination), int(size)), fixture)
	if source.Buffer == nil {
		return
	}
	offset := uintptr(unsafe.Pointer(source.Buffer)) - uintptr(unsafe.Pointer(&fixture[0]))
	(*windows.NTUnicodeString)(destination).Buffer = (*uint16)(unsafe.Pointer(uintptr(destination) + offset))
}

func makeObjectTypeBuffer(name string) ([]byte, uint32) {
	headerSize := int(unsafe.Sizeof(windows.NTUnicodeString{}))
	buffer := make([]byte, headerSize+len(name)*2+2)
	value := (*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0]))
	if name != "" {
		decoded := utf16.Encode([]rune(name))
		copy(unsafe.Slice((*uint16)(unsafe.Pointer(&buffer[headerSize])), len(decoded)+1), decoded)
		value.Length = uint16(len(decoded) * 2)
		value.MaximumLength = uint16((len(decoded) + 1) * 2)
		value.Buffer = (*uint16)(unsafe.Pointer(&buffer[headerSize]))
	}
	return buffer, uint32(len(buffer))
}

func testFileInformation(serial uint32, index uint64) windows.ByHandleFileInformation {
	return windows.ByHandleFileInformation{
		VolumeSerialNumber: serial,
		FileIndexHigh:      uint32(index >> 32),
		FileIndexLow:       uint32(index),
	}
}

type fakeOpenCall struct {
	pid     uint32
	access  uint32
	inherit bool
}

type fakeDuplicateCall struct {
	sourceProcess windows.Handle
	sourceHandle  windows.Handle
	targetProcess windows.Handle
	targetHandle  windows.Handle
	desiredAccess uint32
	inherit       bool
	options       uint32
}

type fakeCreateFileCall struct {
	path     string
	access   uint32
	share    uint32
	security *windows.SecurityAttributes
	creation uint32
	flags    uint32
	template windows.Handle
}

type fakeNativeAPI struct {
	mu sync.Mutex

	entries     []systemExtendedHandleEntry
	systemErr   error
	systemCalls []uint32
	systemHook  func(int, unsafe.Pointer, uint32, *uint32)

	objectTypes      map[windows.Handle]string
	objectTypeErrors map[windows.Handle]error
	objectCalls      []windows.Handle
	objectClasses    []uint32

	nextHandle          windows.Handle
	nextDuplicateHandle windows.Handle
	openHandles         []windows.Handle
	openCalls           []fakeOpenCall
	openErrorsByPID     map[uint32][]error
	openCallsByPID      map[uint32]int
	openHook            func(uint32, int)
	processOwners       map[windows.Handle]uint32
	creationsByPID      map[uint32][]windows.Filetime
	timeErrorsByPID     map[uint32]map[int]error
	timeCallsByPID      map[uint32]int
	timeHook            func(uint32, int)

	duplicates      map[windows.Handle]windows.Handle
	duplicateCalls  []fakeDuplicateCall
	duplicateErrors map[windows.Handle]error
	duplicateHook   func(windows.Handle, int)
	// closedSources are the source handles a duplicate closed in place, as
	// DUPLICATE_CLOSE_SOURCE does.
	closedSources []windows.Handle

	fileTypes      map[windows.Handle]uint32
	fileTypeErrors map[windows.Handle]error
	fileTypeCalls  []windows.Handle

	paths          map[windows.Handle]string
	pathErrors     map[windows.Handle]error
	finalPathFlags []uint32
	finalPathFn    func(windows.Handle, *uint16, uint32, uint32) (uint32, error)

	fileInfoByHandle map[windows.Handle]windows.ByHandleFileInformation
	fileInfoErrors   map[windows.Handle]error
	fileInfoCalls    []windows.Handle

	createFileErr         error
	createFileHook        func(*uint16)
	nextQueryTargetHandle windows.Handle
	queryTargetHandles    map[windows.Handle]struct{}
	targetInfo            windows.ByHandleFileInformation
	targetInfoErr         error
	createFileCalls       []fakeCreateFileCall

	closed     map[windows.Handle]bool
	closeErr   map[windows.Handle]error
	closeCalls []windows.Handle
	events     []string
}

func newFakeNativeAPI(entries []systemExtendedHandleEntry) *fakeNativeAPI {
	return &fakeNativeAPI{
		entries:               append([]systemExtendedHandleEntry(nil), entries...),
		objectTypes:           make(map[windows.Handle]string),
		objectTypeErrors:      make(map[windows.Handle]error),
		nextHandle:            100,
		nextDuplicateHandle:   1000,
		openErrorsByPID:       make(map[uint32][]error),
		openCallsByPID:        make(map[uint32]int),
		processOwners:         make(map[windows.Handle]uint32),
		creationsByPID:        make(map[uint32][]windows.Filetime),
		timeErrorsByPID:       make(map[uint32]map[int]error),
		timeCallsByPID:        make(map[uint32]int),
		duplicates:            make(map[windows.Handle]windows.Handle),
		duplicateErrors:       make(map[windows.Handle]error),
		fileTypes:             make(map[windows.Handle]uint32),
		fileTypeErrors:        make(map[windows.Handle]error),
		paths:                 make(map[windows.Handle]string),
		pathErrors:            make(map[windows.Handle]error),
		fileInfoByHandle:      make(map[windows.Handle]windows.ByHandleFileInformation),
		fileInfoErrors:        make(map[windows.Handle]error),
		nextQueryTargetHandle: 5000,
		queryTargetHandles:    make(map[windows.Handle]struct{}),
		closed:                make(map[windows.Handle]bool),
		closeErr:              make(map[windows.Handle]error),
	}
}

func (f *fakeNativeAPI) querySystemInformation(class int32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.systemCalls = append(f.systemCalls, size)
	if f.systemHook != nil {
		f.systemHook(len(f.systemCalls), buffer, size, returned)
	}
	if f.systemErr != nil {
		return f.systemErr
	}
	if class != windows.SystemExtendedHandleInformation {
		return fmt.Errorf("unexpected information class %d", class)
	}
	required := uint32(int(unsafe.Sizeof(systemExtendedHandleInfo{})) + len(f.entries)*int(unsafe.Sizeof(systemExtendedHandleEntry{})))
	if size < required {
		*returned = required
		return windows.STATUS_INFO_LENGTH_MISMATCH
	}
	writeHandleSnapshot(buffer, size, f.entries)
	*returned = required
	return nil
}

func (f *fakeNativeAPI) queryObject(handle windows.Handle, class uint32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objectCalls = append(f.objectCalls, handle)
	f.objectClasses = append(f.objectClasses, class)
	source := f.sourceOfLocked(handle)
	if err := f.objectTypeErrors[source]; err != nil {
		return err
	}
	name := f.objectTypes[source]
	if name == "" {
		name = "File"
	}
	data, actual := makeObjectTypeBuffer(name)
	if buffer == nil {
		*returned = actual
		return windows.STATUS_INFO_LENGTH_MISMATCH
	}
	if size < actual {
		*returned = actual
		return windows.STATUS_BUFFER_TOO_SMALL
	}
	copyObjectTypeSnapshot(buffer, size, data)
	*returned = actual
	return nil
}

func (f *fakeNativeAPI) openProcess(access uint32, inherit bool, pid uint32) (windows.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.openCallsByPID[pid]++
	call := f.openCallsByPID[pid]
	f.openCalls = append(f.openCalls, fakeOpenCall{pid: pid, access: access, inherit: inherit})
	f.events = append(f.events, fmt.Sprintf("open:%d", pid))
	if f.openHook != nil {
		f.openHook(pid, call)
	}
	errorsForPID := f.openErrorsByPID[pid]
	if call <= len(errorsForPID) && errorsForPID[call-1] != nil {
		return 0, errorsForPID[call-1]
	}
	handle := f.nextHandle
	f.nextHandle++
	f.openHandles = append(f.openHandles, handle)
	f.processOwners[handle] = pid
	return handle, nil
}

func (f *fakeNativeAPI) closeHandle(handle windows.Handle) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closeCalls = append(f.closeCalls, handle)
	f.events = append(f.events, fmt.Sprintf("close:%d", handle))
	if f.closed[handle] {
		return windows.ERROR_INVALID_HANDLE
	}
	f.closed[handle] = true
	return f.closeErr[handle]
}

func (f *fakeNativeAPI) getProcessTimes(handle windows.Handle, creation, exit, kernel, user *windows.Filetime) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	pid := f.processOwners[handle]
	f.timeCallsByPID[pid]++
	call := f.timeCallsByPID[pid]
	if f.timeHook != nil {
		f.timeHook(pid, call)
	}
	if err := f.timeErrorsByPID[pid][call]; err != nil {
		return err
	}
	creationTime := windows.Filetime{LowDateTime: 1}
	sequence := f.creationsByPID[pid]
	if len(sequence) > 0 {
		index := call - 1
		if index >= len(sequence) {
			index = len(sequence) - 1
		}
		creationTime = sequence[index]
	}
	*creation = creationTime
	*exit = windows.Filetime{}
	*kernel = windows.Filetime{}
	*user = windows.Filetime{}
	return nil
}

func (f *fakeNativeAPI) duplicateHandle(sourceProcess, sourceHandle, targetProcess windows.Handle, target *windows.Handle, access uint32, inherit bool, options uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	duplicate := fakeDuplicateCall{
		sourceProcess: sourceProcess,
		sourceHandle:  sourceHandle,
		targetProcess: targetProcess,
		desiredAccess: access,
		inherit:       inherit,
		options:       options,
	}
	f.duplicateCalls = append(f.duplicateCalls, duplicate)
	f.events = append(f.events, fmt.Sprintf("duplicate:%d", sourceHandle))
	if f.duplicateHook != nil {
		f.duplicateHook(sourceHandle, len(f.duplicateCalls))
	}
	if f.closed[sourceProcess] {
		return windows.ERROR_INVALID_HANDLE
	}
	if err := f.duplicateErrors[sourceHandle]; err != nil {
		return err
	}
	if options != windows.DUPLICATE_SAME_ACCESS && options != windows.DUPLICATE_SAME_ACCESS|windows.DUPLICATE_CLOSE_SOURCE {
		return fmt.Errorf("unexpected duplicate options %#x", options)
	}
	if options&windows.DUPLICATE_CLOSE_SOURCE != 0 {
		f.closedSources = append(f.closedSources, sourceHandle)
	}
	handle := f.nextDuplicateHandle
	f.nextDuplicateHandle++
	f.duplicates[handle] = sourceHandle
	*target = handle
	f.duplicateCalls[len(f.duplicateCalls)-1].targetHandle = handle
	return nil
}

func (f *fakeNativeAPI) getFileType(handle windows.Handle) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fileTypeCalls = append(f.fileTypeCalls, handle)
	source := f.sourceOfLocked(handle)
	if err := f.fileTypeErrors[source]; err != nil {
		return 0, err
	}
	if value, ok := f.fileTypes[source]; ok {
		return value, nil
	}
	return windows.FILE_TYPE_DISK, nil
}

func (f *fakeNativeAPI) getFinalPathNameByHandle(handle windows.Handle, buffer *uint16, size, flags uint32) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finalPathFlags = append(f.finalPathFlags, flags)
	source := f.sourceOfLocked(handle)
	if f.finalPathFn != nil {
		return f.finalPathFn(source, buffer, size, flags)
	}
	if err := f.pathErrors[source]; err != nil {
		return 0, err
	}
	path := f.paths[source]
	if path == "" {
		path = `C:\Temp\default.txt`
	}
	decoded, err := windows.UTF16FromString(path)
	if err != nil {
		return 0, err
	}
	if uint32(len(decoded)) >= size {
		return uint32(len(decoded) + 1), windows.ERROR_INSUFFICIENT_BUFFER
	}
	copy(unsafe.Slice(buffer, int(size)), decoded)
	return uint32(len(decoded)), nil
}

func (f *fakeNativeAPI) getFileInformationByHandle(handle windows.Handle, info *windows.ByHandleFileInformation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fileInfoCalls = append(f.fileInfoCalls, handle)
	if _, ok := f.queryTargetHandles[handle]; ok {
		if f.targetInfoErr != nil {
			return f.targetInfoErr
		}
		*info = f.targetInfo
		return nil
	}
	source := f.sourceOfLocked(handle)
	if err := f.fileInfoErrors[source]; err != nil {
		return err
	}
	*info = f.fileInfoByHandle[source]
	return nil
}

func (f *fakeNativeAPI) createFile(name *uint16, access, share uint32, security *windows.SecurityAttributes, creation, flags uint32, template windows.Handle) (windows.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := utf16PointerString(name)
	f.createFileCalls = append(f.createFileCalls, fakeCreateFileCall{
		path:     path,
		access:   access,
		share:    share,
		security: security,
		creation: creation,
		flags:    flags,
		template: template,
	})
	if f.createFileHook != nil {
		f.createFileHook(name)
	}
	if f.createFileErr != nil {
		return windows.InvalidHandle, f.createFileErr
	}
	handle := f.nextQueryTargetHandle
	f.nextQueryTargetHandle++
	f.queryTargetHandles[handle] = struct{}{}
	return handle, nil
}

func (f *fakeNativeAPI) sourceOfLocked(handle windows.Handle) windows.Handle {
	if source, ok := f.duplicates[handle]; ok {
		return source
	}
	return handle
}

func utf16PointerString(value *uint16) string {
	return windows.UTF16PtrToString(value)
}

// Closing a handle is checking it, then closing it in place. The check
// matters: a handle value is reused once the original closes, so a stale row
// must not close whatever took its place.
func TestCloseFileHandleChecksThePathThenCloses(t *testing.T) {
	const path = `C:\Temp\locked.txt`
	native := newFakeNativeAPI(nil)
	native.paths[55] = path
	provider := newResourceProvider(native)

	if err := provider.CloseFileHandle(context.Background(), 7, 55, path); err != nil {
		t.Fatalf("CloseFileHandle error = %v", err)
	}
	if len(native.duplicateCalls) != 2 {
		t.Fatalf("%d duplicate calls, want a check and a close", len(native.duplicateCalls))
	}
	check, closeCall := native.duplicateCalls[0], native.duplicateCalls[1]
	if check.options != windows.DUPLICATE_SAME_ACCESS {
		t.Errorf("check options = %#x, want a plain duplicate", check.options)
	}
	if closeCall.options&windows.DUPLICATE_CLOSE_SOURCE == 0 {
		t.Errorf("close options = %#x, want DUPLICATE_CLOSE_SOURCE", closeCall.options)
	}
	if len(native.closedSources) != 1 || native.closedSources[0] != 55 {
		t.Errorf("closed sources = %v, want the handle 55", native.closedSources)
	}
}

func TestCloseFileHandleRefusesAHandleThatMoved(t *testing.T) {
	native := newFakeNativeAPI(nil)
	native.paths[55] = `C:\Temp\other.txt`
	provider := newResourceProvider(native)

	err := provider.CloseFileHandle(context.Background(), 7, 55, `C:\Temp\locked.txt`)
	if !errors.Is(err, ErrHandleChanged) {
		t.Fatalf("error = %v, want ErrHandleChanged", err)
	}
	if len(native.duplicateCalls) != 1 {
		t.Errorf("%d duplicate calls, want only the check", len(native.duplicateCalls))
	}
	if len(native.closedSources) != 0 {
		t.Errorf("closed sources = %v, want nothing closed", native.closedSources)
	}
}

// A call withdrawn between duplicating a handle and using it must not leak
// the copy: the source is untouched, the probe is closed.
func TestCloseFileHandleClosesTheProbeWhenWithdrawn(t *testing.T) {
	const path = `C:\Temp\locked.txt`
	native := newFakeNativeAPI(nil)
	native.paths[55] = path
	ctx, cancel := context.WithCancel(context.Background())
	native.duplicateHook = func(_ windows.Handle, call int) {
		if call == 1 {
			cancel()
		}
	}
	provider := newResourceProvider(native)

	err := provider.CloseFileHandle(ctx, 7, 55, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(native.closedSources) != 0 {
		t.Errorf("closed sources = %v, want the source untouched", native.closedSources)
	}
	if !native.closed[1000] {
		t.Error("the duplicated probe handle was not closed")
	}
}

// And the same when the withdrawal lands between closing the source and
// closing our copy of it.
// A withdrawal that lands after the close has already happened is not a
// failure: the source is gone and the copy is still ours to close.
func TestCloseFileHandleKeepsAClosureThatLanded(t *testing.T) {
	const path = `C:\Temp\locked.txt`
	native := newFakeNativeAPI(nil)
	native.paths[55] = path
	ctx, cancel := context.WithCancel(context.Background())
	native.duplicateHook = func(_ windows.Handle, call int) {
		if call == 2 {
			cancel()
		}
	}
	provider := newResourceProvider(native)

	if err := provider.CloseFileHandle(ctx, 7, 55, path); err != nil {
		t.Fatalf("CloseFileHandle error = %v, want the release kept", err)
	}
	if len(native.closedSources) != 1 || native.closedSources[0] != 55 {
		t.Errorf("closed sources = %v, want the handle 55", native.closedSources)
	}
	if !native.closed[1001] {
		t.Error("the copy of the closed handle was not closed")
	}
}

// A handle whose identity cannot be read - a process's current directory is
// opened with no data access - still names its file by its canonical path,
// and leaving it out made the holder of a folder invisible and undeletable.
func TestWindowsProviderUnreadableIdentityMatchesTheCanonicalPath(t *testing.T) {
	query := `D:\work\logs`
	native := newFakeNativeAPI([]systemExtendedHandleEntry{{UniqueProcessId: 2, HandleValue: 2}})
	native.paths[2] = query
	native.fileInfoErrors[2] = windows.ERROR_ACCESS_DENIED
	native.targetInfo = testFileInformation(7, 0x0102030405060708)
	provider := newResourceProvider(native)

	owners, err := provider.FindFileOwners(context.Background(), query)
	if err != nil && !errors.Is(err, domain.ErrPartialResult) {
		t.Fatalf("owners error = %v, want a partial answer", err)
	}
	want := []domain.FileOwner{{PID: 2, Path: query, FD: "2"}}
	if !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %#v, want %#v", owners, want)
	}
}
