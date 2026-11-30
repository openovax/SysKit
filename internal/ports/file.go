package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

type FileProvider interface {
	FindFileOwners(context.Context, string) ([]domain.FileOwner, error)
	FindProcessFiles(context.Context, int32) ([]domain.FileOwner, error)
}

// FileHandleCloser closes one file handle a process holds, which releases the
// file without ending the process that opened it. It is optional: a platform
// that cannot close another process's handle does not implement it, and the
// page offers no release then.
type FileHandleCloser interface {
	CloseFileHandle(ctx context.Context, pid int32, handle uint64, path string) error
}
