package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

type HandleProvider interface {
	ListProcessHandles(context.Context, int32) ([]domain.Handle, error)
}
