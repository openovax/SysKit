package domain

import "errors"

var (
	ErrPermissionDenied = errors.New("permission denied")
	ErrUnsupported      = errors.New("unsupported operation")
	ErrProcessNotFound  = errors.New("process not found")
	ErrPartialResult    = errors.New("partial result")
	// ErrStaleFileHandle reports a handle that no longer names the file it
	// was shown for: the value was reused or the file was renamed away.
	ErrStaleFileHandle = errors.New("file handle is stale")
	// ErrElevationCancelled reports a privileged write the person dismissed
	// at the system's own prompt.
	ErrElevationCancelled = errors.New("elevation cancelled")
	// ErrElevationUnavailable reports a platform with no way to ask for the
	// privileges a write needs.
	ErrElevationUnavailable = errors.New("elevation unavailable")
)
