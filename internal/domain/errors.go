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
)
