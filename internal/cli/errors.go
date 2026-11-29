package cli

import (
	"context"
	"errors"

	"syskit/internal/domain"
)

type collectionError struct {
	err error
}

func (e *collectionError) Error() string {
	return e.err.Error()
}

func (e *collectionError) Unwrap() error {
	return e.err
}

func newCollectionError(err error) error {
	if err == nil {
		return nil
	}
	return &collectionError{err: err}
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return 4
	}
	if errors.Is(err, domain.ErrPermissionDenied) {
		return 2
	}
	if errors.Is(err, domain.ErrUnsupported) {
		return 3
	}
	if errors.Is(err, domain.ErrProcessNotFound) {
		return 5
	}
	var collection *collectionError
	if errors.As(err, &collection) {
		return 6
	}
	return 1
}
