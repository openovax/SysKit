package domain

import "errors"

var (
	ErrPermissionDenied = errors.New("permission denied")
	ErrUnsupported      = errors.New("unsupported operation")
	ErrProcessNotFound  = errors.New("process not found")
	ErrPartialResult    = errors.New("partial result")
)
