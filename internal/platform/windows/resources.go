//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/common"
	"github.com/openovax/syskit/internal/ports"
)

const (
	initialHandleBufferSize = 1 << 20
	maxHandleBufferSize     = 256 << 20

	maxFileScanWorkers = 8

	objectTypeInformationClass uint32 = 2
	maxObjectTypeInfoSize             = 64 << 10

	processQueryAccess = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_DUP_HANDLE
)

type systemExtendedHandleEntry struct {
	Object                uintptr
	UniqueProcessId       uintptr
	HandleValue           uintptr
	GrantedAccess         uint32
	CreatorBackTraceIndex uint16
	ObjectTypeIndex       uint16
	HandleAttributes      uint32
	Reserved              uint32
}

type systemExtendedHandleInfo struct {
	NumberOfHandles uintptr
	Reserved        uintptr
}

type querySystemInformationFunc func(int32, unsafe.Pointer, uint32, *uint32) error
type queryObjectFunc func(windows.Handle, uint32, unsafe.Pointer, uint32, *uint32) error

type nativeAPI interface {
	querySystemInformation(int32, unsafe.Pointer, uint32, *uint32) error
	queryObject(windows.Handle, uint32, unsafe.Pointer, uint32, *uint32) error
	openProcess(uint32, bool, uint32) (windows.Handle, error)
	closeHandle(windows.Handle) error
	getProcessTimes(windows.Handle, *windows.Filetime, *windows.Filetime, *windows.Filetime, *windows.Filetime) error
	duplicateHandle(windows.Handle, windows.Handle, windows.Handle, *windows.Handle, uint32, bool, uint32) error
	getFileType(windows.Handle) (uint32, error)
	getFinalPathNameByHandle(windows.Handle, *uint16, uint32, uint32) (uint32, error)
	getFileInformationByHandle(windows.Handle, *windows.ByHandleFileInformation) error
	createFile(*uint16, uint32, uint32, *windows.SecurityAttributes, uint32, uint32, windows.Handle) (windows.Handle, error)
}

type nativeWindowsAPI struct {
	querySystemInformationFn     querySystemInformationFunc
	queryObjectFn                queryObjectFunc
	openProcessFn                func(uint32, bool, uint32) (windows.Handle, error)
	closeHandleFn                func(windows.Handle) error
	getProcessTimesFn            func(windows.Handle, *windows.Filetime, *windows.Filetime, *windows.Filetime, *windows.Filetime) error
	duplicateHandleFn            func(windows.Handle, windows.Handle, windows.Handle, *windows.Handle, uint32, bool, uint32) error
	getFileTypeFn                func(windows.Handle) (uint32, error)
	getFinalPathNameByHandleFn   func(windows.Handle, *uint16, uint32, uint32) (uint32, error)
	getFileInformationByHandleFn func(windows.Handle, *windows.ByHandleFileInformation) error
	createFileFn                 func(*uint16, uint32, uint32, *windows.SecurityAttributes, uint32, uint32, windows.Handle) (windows.Handle, error)
}

type fileIdentity struct {
	volumeSerialNumber uint32
	fileIndex          uint64
}

type windowsFileQuery struct {
	path     string
	identity *fileIdentity
}

type handleGroup struct {
	pid     int32
	entries []systemExtendedHandleEntry
}

var _ ports.FileProvider = (*ResourceProvider)(nil)
var _ ports.HandleProvider = (*ResourceProvider)(nil)
var _ ports.FileHandleCloser = (*ResourceProvider)(nil)
var _ nativeAPI = (*nativeWindowsAPI)(nil)

// ErrHandleChanged reports a handle that no longer names the file the caller
// asked about: the value was reused, or the file was renamed, and closing it
// would touch something else.
var ErrHandleChanged = fmt.Errorf("%w: the handle no longer names that file", domain.ErrStaleFileHandle)

// fileTypeProbe is an open file handle whose object type index is read from
// the handle table, which is how a scan learns which index names file
// objects. The table numbers types per boot, so the answer cannot be
// hard-coded; the probe is a real file this process holds while the snapshot
// is taken.
type fileTypeProbe struct {
	pid     uint32
	handle  uintptr
	cleanup func()
}

type ResourceProvider struct {
	native    nativeAPI
	probeFile func() (fileTypeProbe, error)
}

func NewResourceProvider() *ResourceProvider {
	return newResourceProvider(newNativeAPI())
}

func newResourceProvider(native nativeAPI) *ResourceProvider {
	return &ResourceProvider{native: native, probeFile: openFileTypeProbe}
}

// openFileTypeProbe opens a temporary file and reports its handle, staying
// open until cleanup runs. It only names the File type; the file itself is
// removed with the probe, so a scan leaves nothing behind.
func openFileTypeProbe() (fileTypeProbe, error) {
	file, err := os.CreateTemp("", "syskit-object-type-*")
	if err != nil {
		return fileTypeProbe{}, err
	}
	return fileTypeProbe{
		pid:    windows.GetCurrentProcessId(),
		handle: uintptr(file.Fd()),
		cleanup: func() {
			_ = file.Close()
			_ = os.Remove(file.Name())
		},
	}, nil
}

func newNativeAPI() nativeAPI {
	queryObject := windows.NewLazySystemDLL("ntdll.dll").NewProc("NtQueryObject")
	return &nativeWindowsAPI{
		querySystemInformationFn: windows.NtQuerySystemInformation,
		queryObjectFn: func(handle windows.Handle, class uint32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
			status, _, _ := queryObject.Call(uintptr(handle), uintptr(class), uintptr(buffer), uintptr(size), uintptr(unsafe.Pointer(returned)))
			ntStatus := windows.NTStatus(status)
			if ntStatus != 0 {
				return ntStatus
			}
			return nil
		},
		openProcessFn:                windows.OpenProcess,
		closeHandleFn:                windows.CloseHandle,
		getProcessTimesFn:            windows.GetProcessTimes,
		duplicateHandleFn:            windows.DuplicateHandle,
		getFileTypeFn:                windows.GetFileType,
		getFinalPathNameByHandleFn:   windows.GetFinalPathNameByHandle,
		getFileInformationByHandleFn: windows.GetFileInformationByHandle,
		createFileFn:                 windows.CreateFile,
	}
}

func (n *nativeWindowsAPI) querySystemInformation(class int32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
	return n.querySystemInformationFn(class, buffer, size, returned)
}

func (n *nativeWindowsAPI) queryObject(handle windows.Handle, class uint32, buffer unsafe.Pointer, size uint32, returned *uint32) error {
	return n.queryObjectFn(handle, class, buffer, size, returned)
}

func (n *nativeWindowsAPI) openProcess(access uint32, inherit bool, pid uint32) (windows.Handle, error) {
	return n.openProcessFn(access, inherit, pid)
}

func (n *nativeWindowsAPI) closeHandle(handle windows.Handle) error {
	return n.closeHandleFn(handle)
}

func (n *nativeWindowsAPI) getProcessTimes(handle windows.Handle, creation, exit, kernel, user *windows.Filetime) error {
	return n.getProcessTimesFn(handle, creation, exit, kernel, user)
}

func (n *nativeWindowsAPI) duplicateHandle(sourceProcess, sourceHandle, targetProcess windows.Handle, target *windows.Handle, access uint32, inherit bool, options uint32) error {
	return n.duplicateHandleFn(sourceProcess, sourceHandle, targetProcess, target, access, inherit, options)
}

func (n *nativeWindowsAPI) getFileType(handle windows.Handle) (uint32, error) {
	return n.getFileTypeFn(handle)
}

func (n *nativeWindowsAPI) getFinalPathNameByHandle(handle windows.Handle, buffer *uint16, size, flags uint32) (uint32, error) {
	return n.getFinalPathNameByHandleFn(handle, buffer, size, flags)
}

func (n *nativeWindowsAPI) getFileInformationByHandle(handle windows.Handle, info *windows.ByHandleFileInformation) error {
	return n.getFileInformationByHandleFn(handle, info)
}

func (n *nativeWindowsAPI) createFile(name *uint16, access, share uint32, security *windows.SecurityAttributes, creation, flags uint32, template windows.Handle) (windows.Handle, error) {
	return n.createFileFn(name, access, share, security, creation, flags, template)
}

func (p *ResourceProvider) FindFileOwners(ctx context.Context, path string) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query, err := p.prepareFileQuery(ctx, path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	// The probe is opened before the snapshot so that its entry is in it: the
	// object type index a file handle reports is the index every file handle
	// in this boot carries, and filtering by it skips the audit of handles
	// that cannot name the file at all. A probe that could not be opened or
	// found leaves the scan unfiltered, which is the slower, always-correct
	// answer.
	probe, probeErr := p.probeFile()
	entries, err := p.queryHandles(ctx)
	if probeErr == nil && probe.cleanup != nil {
		probe.cleanup()
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	if probeErr == nil {
		if index, ok := objectTypeIndexOf(entries, probe.pid, probe.handle); ok {
			entries = filterEntriesByObjectType(entries, index)
		}
	}

	groups := groupHandleEntries(entries)
	owners := make([]domain.FileOwner, 0)
	readablePIDs := 0
	var scanErrors []error
	// Each group is an independent process with its own handle table and its
	// own open handle, so the groups scan concurrently. Results are collected
	// by index to keep the sorted PID order deterministic.
	for index, result := range p.scanFileGroups(ctx, groups, &query) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if result.readable {
			readablePIDs++
		}
		owners = append(owners, result.files...)
		if result.err != nil {
			if errors.Is(result.err, common.ErrProcessEndedDuringScan) {
				continue
			}
			scanErrors = append(scanErrors, fmt.Errorf("scan process %d: %w", groups[index].pid, result.err))
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(scanErrors) > 0 {
		// A handle this account may not duplicate is expected and says nothing
		// about the queried file, so a scan that read at least one process
		// answered with what it can see: it is partial, not refused. A scan
		// that could open no process read nothing, and is the permission error
		// it looks like.
		return owners, common.SummarizeScanErrors("file scan", scanErrors, readablePIDs > 0)
	}
	return owners, nil
}

func (p *ResourceProvider) FindProcessFiles(ctx context.Context, pid int32) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := p.queryHandles(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	files, _, readable, err := p.scanProcess(ctx, pid, filterHandleEntries(entries, pid), nil, true, false)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		// Some handles of a process cannot be duplicated, which every account
		// meets. That is partial when the process itself was read and its rows
		// kept, and the permission error it is when nothing could be returned.
		return files, common.SummarizeScanErrors("file scan", []error{err}, readable && len(files) > 0)
	}
	return files, nil
}

func (p *ResourceProvider) ListProcessHandles(ctx context.Context, pid int32) ([]domain.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := p.queryHandles(ctx)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	_, handles, readable, err := p.scanProcess(ctx, pid, filterHandleEntries(entries, pid), nil, false, true)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		// The same rule as the file questions: a handle this account may not
		// duplicate is expected, and partial once rows were returned.
		return handles, common.SummarizeScanErrors("handle scan", []error{err}, readable && len(handles) > 0)
	}
	return handles, nil
}

// CloseFileHandle closes one file handle in a process, which releases the
// file without ending the process that holds it. The handle is checked
// first: it must still name the path the caller saw, because a handle value
// is reused once the original closes, and closing another object's handle is
// worse than not closing this one. The check reads the path back from the
// handle itself, not the name the row was drawn from. A PID reused, or a file
// renamed away and replaced at that path between the row and the click, is
// the window that remains; the check narrows it to microseconds.
//
// The source handle is closed by DuplicateHandle's DUPLICATE_CLOSE_SOURCE:
// the copy in this process is made and the source is closed in one call,
// which is how a handle that belongs to another process is closed.
func (p *ResourceProvider) CloseFileHandle(ctx context.Context, pid int32, handle uint64, path string) error {
	if pid <= 0 {
		return fmt.Errorf("invalid process ID %d", pid)
	}
	if handle == 0 {
		return errors.New("handle must not be zero")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	process, err := p.openProcessHandle(ctx, pid)
	if err != nil {
		return err
	}
	defer func() { _ = p.native.closeHandle(process) }()

	var probe windows.Handle
	err = p.native.duplicateHandle(process, windows.Handle(handle), windows.CurrentProcess(), &probe, 0, false, windows.DUPLICATE_SAME_ACCESS)
	if ctxErr := ctx.Err(); ctxErr != nil {
		if probe != 0 {
			_ = p.native.closeHandle(probe)
		}
		return ctxErr
	}
	if err != nil {
		if probe != 0 {
			_ = p.native.closeHandle(probe)
		}
		return fmt.Errorf("read handle %d of process %d: %w", handle, pid, classifyNativeError(err))
	}
	if probe == 0 {
		return fmt.Errorf("read handle %d of process %d: no handle returned", handle, pid)
	}
	objectType, currentPath, _, _, inspectErr := p.inspectDuplicatedHandle(ctx, probe, false)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if inspectErr != nil {
		return fmt.Errorf("read handle %d of process %d: %w", handle, pid, classifyNativeError(inspectErr))
	}
	if objectType != "file" || currentPath == "" {
		return fmt.Errorf("%w: handle %d of process %d is a %s", ErrHandleChanged, handle, pid, objectType)
	}
	if !strings.EqualFold(currentPath, path) {
		return fmt.Errorf("%w: handle %d of process %d points at %s", ErrHandleChanged, handle, pid, currentPath)
	}

	// Checked before the close: once the source is closed the release is done,
	// and a cancel that lands after it must not be reported as a failure.
	if err := ctx.Err(); err != nil {
		return err
	}
	var closing windows.Handle
	err = p.native.duplicateHandle(process, windows.Handle(handle), windows.CurrentProcess(), &closing, 0, false,
		windows.DUPLICATE_CLOSE_SOURCE|windows.DUPLICATE_SAME_ACCESS)
	if err != nil {
		if closing != 0 {
			_ = p.native.closeHandle(closing)
		}
		// DUPLICATE_CLOSE_SOURCE closes the source even when the call reports
		// an error. Ask again: a duplicate that now reads as an invalid handle
		// says the source is gone, and the release did happen.
		var check windows.Handle
		checkErr := p.native.duplicateHandle(process, windows.Handle(handle), windows.CurrentProcess(), &check, 0, false, windows.DUPLICATE_SAME_ACCESS)
		if check == 0 && errors.Is(checkErr, windows.ERROR_INVALID_HANDLE) {
			return nil
		}
		if check != 0 {
			_ = p.native.closeHandle(check)
		}
		return fmt.Errorf("close handle %d of process %d: %w", handle, pid, classifyNativeError(err))
	}
	if closing != 0 {
		_ = p.native.closeHandle(closing)
	}
	return nil
}

func (p *ResourceProvider) prepareFileQuery(ctx context.Context, path string) (windowsFileQuery, error) {
	if err := ctx.Err(); err != nil {
		return windowsFileQuery{}, err
	}
	if path == "" {
		return windowsFileQuery{}, errors.New("file query path is empty")
	}
	absolutePath, err := filepath.Abs(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return windowsFileQuery{}, ctxErr
	}
	if err != nil {
		return windowsFileQuery{}, fmt.Errorf("make file query path absolute: %w", err)
	}
	absolutePath = filepath.Clean(absolutePath)
	query := windowsFileQuery{path: normalizeWindowsPath(absolutePath)}
	name, err := windows.UTF16PtrFromString(absolutePath)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return windowsFileQuery{}, ctxErr
	}
	if err != nil {
		return windowsFileQuery{}, fmt.Errorf("encode file query path: %w", err)
	}

	handle, err := p.native.createFile(
		name,
		windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if ctxErr := ctx.Err(); ctxErr != nil {
		if handle != 0 && handle != windows.InvalidHandle {
			_ = p.native.closeHandle(handle)
		}
		return windowsFileQuery{}, ctxErr
	}
	if err != nil {
		if handle != 0 && handle != windows.InvalidHandle {
			_ = p.native.closeHandle(handle)
		}
		if isQueryTargetNotFound(err) {
			return query, nil
		}
		return windowsFileQuery{}, fmt.Errorf("open file query target %q: %w", path, classifyNativeError(err))
	}
	if handle == 0 {
		return windowsFileQuery{}, fmt.Errorf("open file query target %q returned a zero handle", path)
	}

	var info windows.ByHandleFileInformation
	infoErr := p.native.getFileInformationByHandle(handle, &info)
	closeErr := p.native.closeHandle(handle)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return windowsFileQuery{}, ctxErr
	}
	if infoErr != nil {
		return windowsFileQuery{}, fmt.Errorf("query file target identity %q: %w", path, errors.Join(classifyNativeError(infoErr), closeErr))
	}
	if closeErr != nil {
		return windowsFileQuery{}, fmt.Errorf("close file query target %q: %w", path, closeErr)
	}
	identity := identityFromFileInformation(info)
	query.identity = &identity
	return query, nil
}

// handleNamesQuery reports whether a handle names the file the query asks
// about. When both identities were read, the file object decides: a path can
// be reused by a replacement file, and the identity is what tells them apart.
// A handle whose identity could not be read - a directory opened with no data
// access, as a process's current directory is - still names its file by the
// canonical path the scan could read, which is the best answer available and
// better than leaving the holder invisible.
func handleNamesQuery(query *windowsFileQuery, path string, identity fileIdentity, hasIdentity bool) bool {
	if query == nil {
		return true
	}
	if hasIdentity && query.identity != nil {
		return *query.identity == identity
	}
	return query.path != "" && strings.EqualFold(query.path, path)
}

func (p *ResourceProvider) queryHandles(ctx context.Context) ([]systemExtendedHandleEntry, error) {
	return queryHandles(ctx, p.native.querySystemInformation)
}

func queryHandles(ctx context.Context, query querySystemInformationFunc) ([]systemExtendedHandleEntry, error) {
	return queryHandlesWithLimits(ctx, query, initialHandleBufferSize, maxHandleBufferSize)
}

func queryHandlesWithLimits(ctx context.Context, query querySystemInformationFunc, initialSize, maxSize int) ([]systemExtendedHandleEntry, error) {
	headerSize := int(unsafe.Sizeof(systemExtendedHandleInfo{}))
	if initialSize < headerSize || initialSize > maxSize {
		return nil, fmt.Errorf("invalid handle buffer limits: initial=%d max=%d", initialSize, maxSize)
	}
	if uint64(maxSize) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("handle buffer cap %d exceeds native length limit", maxSize)
	}
	size := initialSize
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		buffer := make([]byte, size)
		var returned uint32
		err := query(windows.SystemExtendedHandleInformation, unsafe.Pointer(&buffer[0]), uint32(size), &returned)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if err != nil {
			if !isHandleRetryStatus(err) {
				return nil, fmt.Errorf("query system handle table: %w", classifyNativeError(err))
			}
			nextSize, growErr := nextHandleBufferSize(size, returned, maxSize)
			if growErr != nil {
				return nil, fmt.Errorf("grow system handle table buffer: %w", errors.Join(growErr, err))
			}
			size = nextSize
			continue
		}
		entries, parseErr := parseHandleEntries(buffer, returned)
		if parseErr != nil {
			return nil, fmt.Errorf("parse system handle table: %w", parseErr)
		}
		return entries, nil
	}
}

func nextHandleBufferSize(current int, required uint32, maxSize int) (int, error) {
	headerSize := int(unsafe.Sizeof(systemExtendedHandleInfo{}))
	if current < headerSize || current > maxSize || maxSize > int(^uint32(0)) {
		return 0, fmt.Errorf("invalid handle buffer bounds: current=%d max=%d", current, maxSize)
	}
	if required == 0 {
		return 0, errors.New("retry returned zero required length")
	}
	if uint64(required) > uint64(maxSize) {
		return 0, fmt.Errorf("required handle buffer length %d exceeds cap %d", required, maxSize)
	}
	if uint64(required) < uint64(headerSize) {
		return 0, fmt.Errorf("required handle buffer length %d is smaller than the header", required)
	}
	if uint64(required) > uint64(current) {
		return int(required), nil
	}
	if current > maxSize/2 {
		return 0, fmt.Errorf("growing handle buffer from %d would exceed cap %d", current, maxSize)
	}
	next := current * 2
	if next > maxSize {
		next = maxSize
	}
	if next <= current {
		return 0, errors.New("handle buffer growth made no progress")
	}
	return next, nil
}

func parseHandleEntries(buffer []byte, returned uint32) ([]systemExtendedHandleEntry, error) {
	headerSize := int(unsafe.Sizeof(systemExtendedHandleInfo{}))
	entrySize := int(unsafe.Sizeof(systemExtendedHandleEntry{}))
	if uint64(returned) > uint64(len(buffer)) {
		return nil, fmt.Errorf("returned byte count %d exceeds buffer capacity %d", returned, len(buffer))
	}
	if uint64(returned) < uint64(headerSize) {
		return nil, fmt.Errorf("returned byte count %d is smaller than the header", returned)
	}
	available := int(returned) - headerSize
	capacity := available / entrySize
	info := (*systemExtendedHandleInfo)(unsafe.Pointer(&buffer[0]))
	if uint64(info.NumberOfHandles) > uint64(capacity) {
		return nil, fmt.Errorf("handle count %d exceeds returned capacity %d", info.NumberOfHandles, capacity)
	}
	count := int(info.NumberOfHandles)
	if count == 0 {
		return []systemExtendedHandleEntry{}, nil
	}
	entries := unsafe.Slice((*systemExtendedHandleEntry)(unsafe.Pointer(&buffer[headerSize])), count)
	result := make([]systemExtendedHandleEntry, count)
	copy(result, entries)
	return result, nil
}

func isHandleRetryStatus(err error) bool {
	return isNTStatus(err, windows.STATUS_INFO_LENGTH_MISMATCH) ||
		isNTStatus(err, windows.STATUS_BUFFER_TOO_SMALL) ||
		isNTStatus(err, windows.STATUS_BUFFER_OVERFLOW)
}

func isNTStatus(err error, status windows.NTStatus) bool {
	var actual windows.NTStatus
	return errors.As(err, &actual) && actual == status
}

func queryObjectType(ctx context.Context, query queryObjectFunc, handle windows.Handle) (string, error) {
	return queryObjectTypeWithLimit(ctx, query, handle, maxObjectTypeInfoSize)
}

func queryObjectTypeWithLimit(ctx context.Context, query queryObjectFunc, handle windows.Handle, maxSize int) (string, error) {
	headerSize := int(unsafe.Sizeof(windows.NTUnicodeString{}))
	if maxSize < headerSize || uint64(maxSize) > uint64(^uint32(0)) {
		return "", fmt.Errorf("invalid object type buffer cap %d", maxSize)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var required uint32
	err := query(handle, objectTypeInformationClass, nil, 0, &required)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err == nil {
		return "", errors.New("object type length probe unexpectedly succeeded")
	}
	if !isHandleRetryStatus(err) {
		return "", fmt.Errorf("query object type length: %w", err)
	}
	if required == 0 {
		return "", errors.New("object type length probe returned zero required length")
	}
	if uint64(required) > uint64(maxSize) {
		return "", fmt.Errorf("object type information length %d exceeds cap %d", required, maxSize)
	}
	if uint64(required) < uint64(headerSize) {
		return "", fmt.Errorf("object type information length %d is smaller than its header", required)
	}

	buffer := make([]byte, int(required))
	var returned uint32
	err = query(handle, objectTypeInformationClass, unsafe.Pointer(&buffer[0]), uint32(len(buffer)), &returned)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", fmt.Errorf("query object type information: %w", err)
	}
	name, err := decodeObjectTypeName(buffer, returned)
	if err != nil {
		return "", fmt.Errorf("decode object type information: %w", err)
	}
	return name, nil
}

func decodeObjectTypeName(buffer []byte, returned uint32) (string, error) {
	headerSize := int(unsafe.Sizeof(windows.NTUnicodeString{}))
	if uint64(returned) > uint64(len(buffer)) {
		return "", fmt.Errorf("returned byte count %d exceeds buffer capacity %d", returned, len(buffer))
	}
	if uint64(returned) < uint64(headerSize) {
		return "", fmt.Errorf("returned byte count %d is smaller than UNICODE_STRING", returned)
	}
	value := (*windows.NTUnicodeString)(unsafe.Pointer(&buffer[0]))
	if value.Length%2 != 0 || value.MaximumLength%2 != 0 {
		return "", errors.New("UNICODE_STRING byte lengths must be even")
	}
	if value.Length > value.MaximumLength {
		return "", fmt.Errorf("UNICODE_STRING length %d exceeds maximum %d", value.Length, value.MaximumLength)
	}
	available := int(returned) - headerSize
	if int(value.MaximumLength) > available {
		return "", fmt.Errorf("UNICODE_STRING maximum %d exceeds returned bytes %d", value.MaximumLength, available)
	}
	if value.Buffer == nil {
		if value.MaximumLength != 0 {
			return "", errors.New("UNICODE_STRING has a nil buffer with nonzero capacity")
		}
		return "", nil
	}
	start := uintptr(unsafe.Pointer(&buffer[0]))
	pointer := uintptr(unsafe.Pointer(value.Buffer))
	if pointer < start {
		return "", errors.New("UNICODE_STRING buffer lies outside returned bytes")
	}
	// The name must sit past the structure and end inside the bytes the
	// call reported; both edges are measured from the buffer start.
	offset := pointer - start
	if offset < uintptr(headerSize) || offset > uintptr(returned)-uintptr(value.MaximumLength) {
		return "", errors.New("UNICODE_STRING buffer lies outside returned bytes")
	}
	characters := unsafe.Slice(value.Buffer, int(value.Length/2))
	return windows.UTF16ToString(characters), nil
}

func windowsAccess(granted uint32) string {
	read := granted&(windows.GENERIC_READ|windows.FILE_READ_DATA|windows.FILE_READ_ATTRIBUTES|windows.FILE_READ_EA) != 0
	write := granted&(windows.GENERIC_WRITE|windows.FILE_WRITE_DATA|windows.FILE_WRITE_ATTRIBUTES|windows.FILE_WRITE_EA|windows.FILE_APPEND_DATA) != 0
	switch {
	case read && write:
		return "read-write"
	case read:
		return "read"
	case write:
		return "write"
	default:
		return ""
	}
}

func windowsHandleType(name string) string {
	switch name {
	case "File":
		return "file"
	case "NamedPipe":
		return "pipe"
	case "Socket":
		return "socket"
	case "Event":
		return "event"
	case "Key":
		return "registry"
	case "Process":
		return "process"
	case "Thread":
		return "thread"
	case "Mutant":
		return "mutex"
	case "Semaphore":
		return "semaphore"
	case "Timer":
		return "timer"
	default:
		return "unknown"
	}
}

func normalizeWindowsPath(path string) string {
	if path == "" {
		return ""
	}
	if len(path) >= 8 && strings.EqualFold(path[:8], `\\?\UNC\`) {
		path = `\\` + path[8:]
	} else if len(path) >= 7 && strings.HasPrefix(path, `\\?\`) && isASCIILetter(path[4]) && path[5] == ':' {
		path = path[4:]
	}
	return filepath.Clean(path)
}

func isASCIILetter(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}

func identityFromFileInformation(info windows.ByHandleFileInformation) fileIdentity {
	return fileIdentity{
		volumeSerialNumber: info.VolumeSerialNumber,
		fileIndex:          uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}
}

// objectTypeIndexOf reads the object type index the handle table assigned to
// one process's handle, which is how a probe names the File type.
func objectTypeIndexOf(entries []systemExtendedHandleEntry, pid uint32, handle uintptr) (uint16, bool) {
	for _, entry := range entries {
		if uint32(entry.UniqueProcessId) == pid && entry.HandleValue == handle && entry.ObjectTypeIndex != 0 {
			return entry.ObjectTypeIndex, true
		}
	}
	return 0, false
}

// filterEntriesByObjectType keeps the handles that can name a file. An entry
// the table left unclassified (index zero) is kept: it costs a duplicate and
// a type query, which is the right price for never missing a holder.
func filterEntriesByObjectType(entries []systemExtendedHandleEntry, fileTypeIndex uint16) []systemExtendedHandleEntry {
	result := make([]systemExtendedHandleEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.ObjectTypeIndex == 0 || entry.ObjectTypeIndex == fileTypeIndex {
			result = append(result, entry)
		}
	}
	return result
}

func filterHandleEntries(entries []systemExtendedHandleEntry, pid int32) []systemExtendedHandleEntry {
	result := make([]systemExtendedHandleEntry, 0, len(entries))
	for _, entry := range entries {
		if int32(entry.UniqueProcessId) == pid {
			result = append(result, entry)
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].HandleValue < result[j].HandleValue })
	return result
}

func groupHandleEntries(entries []systemExtendedHandleEntry) []handleGroup {
	grouped := make(map[int32][]systemExtendedHandleEntry)
	for _, entry := range entries {
		pid := int32(entry.UniqueProcessId)
		if pid > 0 {
			grouped[pid] = append(grouped[pid], entry)
		}
	}
	pids := make([]int32, 0, len(grouped))
	for pid := range grouped {
		pids = append(pids, pid)
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	groups := make([]handleGroup, 0, len(pids))
	for _, pid := range pids {
		groups = append(groups, handleGroup{pid: pid, entries: filterHandleEntries(grouped[pid], pid)})
	}
	return groups
}

// scanProcess reads one process's entries. It reports whether the process
// itself could be read, separately from whether every handle could: a handle
// this account may not duplicate is expected and says nothing about the
// process, while a process that cannot be opened was not read at all.
// fileGroupResult is one process's contribution to a whole-machine scan.
type fileGroupResult struct {
	files    []domain.FileOwner
	readable bool
	err      error
}

// scanFileGroups scans the per-process groups over a bounded number of
// workers, writing each result back at its own index.
func (p *ResourceProvider) scanFileGroups(ctx context.Context, groups []handleGroup, query *windowsFileQuery) []fileGroupResult {
	results := make([]fileGroupResult, len(groups))
	if len(groups) == 0 {
		return results
	}
	workers := maxFileScanWorkers
	if workers > len(groups) {
		workers = len(groups)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer wg.Done()
			for index := range jobs {
				files, _, readable, err := p.scanProcess(ctx, groups[index].pid, groups[index].entries, query, true, false)
				results[index] = fileGroupResult{files: files, readable: readable, err: err}
			}
		}()
	}
	for index := range groups {
		if ctx.Err() != nil {
			break
		}
		jobs <- index
	}
	close(jobs)
	wg.Wait()
	return results
}

func (p *ResourceProvider) scanProcess(ctx context.Context, pid int32, entries []systemExtendedHandleEntry, query *windowsFileQuery, wantFiles, wantHandles bool) ([]domain.FileOwner, []domain.Handle, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, false, err
	}
	process, err := p.openProcessHandle(ctx, pid)
	if err != nil {
		// The PID ended between the handle snapshot and this open. A
		// whole-machine scan skips it; scanning that PID alone still answers
		// "no such process", because the sentinel wraps it.
		if errors.Is(err, domain.ErrProcessNotFound) {
			return nil, nil, false, fmt.Errorf("%w: PID %d: %w", common.ErrProcessEndedDuringScan, pid, err)
		}
		return nil, nil, false, err
	}
	start, err := p.processCreationTime(ctx, process)
	if err != nil {
		closeErr := p.native.closeHandle(process)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, false, ctxErr
		}
		return nil, nil, false, errors.Join(mapProcessError(pid, "read start identity", err), closeErr)
	}

	files, handles, scanErrors, scanErr := p.scanEntries(ctx, pid, process, entries, query, wantFiles, wantHandles)
	closeErr := p.native.closeHandle(process)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, true, ctxErr
	}
	if scanErr != nil {
		return nil, nil, true, scanErr
	}
	if closeErr != nil {
		return nil, nil, true, fmt.Errorf("close process %d before identity recheck: %w", pid, closeErr)
	}

	endProcess, err := p.openProcessHandle(ctx, pid)
	if err != nil {
		if isProcessNotFoundError(err) && retainedRequestedRows(files, handles, wantFiles, wantHandles) {
			return files, handles, true, errors.Join(domain.ErrPartialResult, err, errors.Join(scanErrors...))
		}
		return nil, nil, true, errors.Join(err, errors.Join(scanErrors...))
	}
	end, err := p.processCreationTime(ctx, endProcess)
	if err != nil {
		closeErr := p.native.closeHandle(endProcess)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, true, ctxErr
		}
		mappedErr := mapProcessError(pid, "read end identity", err)
		if isProcessNotFoundError(err) && retainedRequestedRows(files, handles, wantFiles, wantHandles) {
			return files, handles, true, errors.Join(domain.ErrPartialResult, mappedErr, closeErr, errors.Join(scanErrors...))
		}
		return nil, nil, true, errors.Join(mappedErr, closeErr, errors.Join(scanErrors...))
	}
	closeErr = p.native.closeHandle(endProcess)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, true, ctxErr
	}
	if closeErr != nil {
		return nil, nil, true, fmt.Errorf("close process %d after identity recheck: %w", pid, closeErr)
	}
	if start != end {
		return nil, nil, true, fmt.Errorf("%w: PID %d creation time changed from %#x to %#x", domain.ErrProcessNotFound, pid, start, end)
	}
	if len(scanErrors) > 0 {
		joined := errors.Join(scanErrors...)
		if retainedRequestedRows(files, handles, wantFiles, wantHandles) {
			return files, handles, true, errors.Join(domain.ErrPartialResult, joined)
		}
		return files, handles, true, joined
	}
	return files, handles, true, nil
}

func (p *ResourceProvider) openProcessHandle(ctx context.Context, pid int32) (windows.Handle, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	handle, err := p.native.openProcess(processQueryAccess, false, uint32(pid))
	if ctxErr := ctx.Err(); ctxErr != nil {
		if handle != 0 {
			_ = p.native.closeHandle(handle)
		}
		return 0, ctxErr
	}
	if err != nil {
		if handle != 0 {
			_ = p.native.closeHandle(handle)
		}
		return 0, mapProcessError(pid, "open process", err)
	}
	if handle == 0 {
		return 0, fmt.Errorf("open process %d returned a zero handle", pid)
	}
	return handle, nil
}

func (p *ResourceProvider) processCreationTime(ctx context.Context, handle windows.Handle) (windows.Filetime, error) {
	if err := ctx.Err(); err != nil {
		return windows.Filetime{}, err
	}
	var creation, exit, kernel, user windows.Filetime
	err := p.native.getProcessTimes(handle, &creation, &exit, &kernel, &user)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return windows.Filetime{}, ctxErr
	}
	if err != nil {
		return windows.Filetime{}, err
	}
	return creation, nil
}

func (p *ResourceProvider) scanEntries(ctx context.Context, pid int32, process windows.Handle, entries []systemExtendedHandleEntry, query *windowsFileQuery, wantFiles, wantHandles bool) ([]domain.FileOwner, []domain.Handle, []error, error) {
	files := make([]domain.FileOwner, 0)
	handles := make([]domain.Handle, 0)
	var scanErrors []error
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		handleID := strconv.FormatUint(uint64(entry.HandleValue), 10)
		if wantHandles {
			handles = append(handles, domain.Handle{PID: pid, Type: "unknown", HandleID: handleID})
		}

		var duplicate windows.Handle
		err := p.native.duplicateHandle(process, windows.Handle(entry.HandleValue), windows.CurrentProcess(), &duplicate, 0, false, windows.DUPLICATE_SAME_ACCESS)
		if ctxErr := ctx.Err(); ctxErr != nil {
			if duplicate != 0 {
				_ = p.native.closeHandle(duplicate)
			}
			return nil, nil, nil, ctxErr
		}
		if err != nil {
			if duplicate != 0 {
				_ = p.native.closeHandle(duplicate)
			}
			scanErrors = append(scanErrors, fmt.Errorf("duplicate handle %s: %w", handleID, classifyNativeError(err)))
			continue
		}
		if duplicate == 0 {
			scanErrors = append(scanErrors, fmt.Errorf("duplicate handle %s returned a zero handle", handleID))
			continue
		}

		needIdentity := query != nil && query.identity != nil
		objectType, path, identity, hasIdentity, inspectErr := p.inspectDuplicatedHandle(ctx, duplicate, needIdentity)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, nil, nil, ctxErr
		}
		if wantHandles && objectType != "" {
			handles[len(handles)-1].Type = objectType
			handles[len(handles)-1].Name = path
		}
		if inspectErr != nil {
			scanErrors = append(scanErrors, fmt.Errorf("inspect handle %s: %w", handleID, classifyNativeError(inspectErr)))
		}
		if wantFiles && objectType == "file" && path != "" && handleNamesQuery(query, path, identity, hasIdentity) {
			files = append(files, domain.FileOwner{
				PID:    pid,
				Path:   path,
				FD:     handleID,
				Access: windowsAccess(entry.GrantedAccess),
			})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	return files, handles, scanErrors, nil
}

func (p *ResourceProvider) inspectDuplicatedHandle(ctx context.Context, handle windows.Handle, wantIdentity bool) (objectType, path string, identity fileIdentity, hasIdentity bool, err error) {
	defer func() { _ = p.native.closeHandle(handle) }()
	if err := ctx.Err(); err != nil {
		return "", "", fileIdentity{}, false, err
	}
	typeName, err := queryObjectType(ctx, p.native.queryObject, handle)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", "", fileIdentity{}, false, ctxErr
	}
	if err != nil {
		return "", "", fileIdentity{}, false, err
	}
	objectType = windowsHandleType(typeName)
	if objectType != "file" {
		return objectType, "", fileIdentity{}, false, nil
	}

	fileType, err := p.native.getFileType(handle)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return objectType, "", fileIdentity{}, false, ctxErr
	}
	if err != nil {
		return objectType, "", fileIdentity{}, false, err
	}
	if fileType != windows.FILE_TYPE_DISK {
		return objectType, "", fileIdentity{}, false, nil
	}
	path, err = p.finalPath(ctx, handle)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return objectType, "", fileIdentity{}, false, ctxErr
	}
	if err != nil {
		return objectType, "", fileIdentity{}, false, err
	}
	if !wantIdentity {
		return objectType, path, fileIdentity{}, false, nil
	}
	var info windows.ByHandleFileInformation
	err = p.native.getFileInformationByHandle(handle, &info)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return objectType, path, fileIdentity{}, false, ctxErr
	}
	if err != nil {
		return objectType, path, fileIdentity{}, false, err
	}
	return objectType, path, identityFromFileInformation(info), true, nil
}

func (p *ResourceProvider) finalPath(ctx context.Context, handle windows.Handle) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	buffer := make([]uint16, windows.MAX_LONG_PATH)
	length, err := p.native.getFinalPathNameByHandle(handle, &buffer[0], uint32(len(buffer)), 0)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", err
	}
	if length == 0 || uint64(length) >= uint64(len(buffer)) {
		return "", fmt.Errorf("final path length %d is outside buffer capacity %d", length, len(buffer))
	}
	path := normalizeWindowsPath(windows.UTF16ToString(buffer[:int(length)]))
	if path == "" {
		return "", errors.New("final path query returned an empty path")
	}
	return path, nil
}

func retainedRequestedRows(files []domain.FileOwner, handles []domain.Handle, wantFiles, wantHandles bool) bool {
	return wantFiles && len(files) > 0 || wantHandles && len(handles) > 0
}

func mapProcessError(pid int32, operation string, err error) error {
	if isProcessNotFoundError(err) {
		return fmt.Errorf("%w: PID %d: %w", domain.ErrProcessNotFound, pid, err)
	}
	return fmt.Errorf("%s for PID %d: %w", operation, pid, classifyNativeError(err))
}

func isProcessNotFoundError(err error) bool {
	return errors.Is(err, domain.ErrProcessNotFound) || errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}

func isQueryTargetNotFound(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}

func classifyNativeError(err error) error {
	if err == nil {
		return nil
	}
	if isPermissionError(err) {
		if errors.Is(err, domain.ErrPermissionDenied) {
			return err
		}
		return fmt.Errorf("%w: %w", domain.ErrPermissionDenied, err)
	}
	return err
}

func isPermissionError(err error) bool {
	return errors.Is(err, domain.ErrPermissionDenied) || errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.STATUS_ACCESS_DENIED)
}
