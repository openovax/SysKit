package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

type FileProvider interface {
	FindFileOwners(context.Context, string) ([]domain.FileOwner, error)
	FindProcessFiles(context.Context, int32) ([]domain.FileOwner, error)
}
