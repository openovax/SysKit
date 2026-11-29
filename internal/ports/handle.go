package ports

import (
	"context"

	"syskit/internal/domain"
)

type HandleProvider interface {
	ListProcessHandles(context.Context, int32) ([]domain.Handle, error)
}
