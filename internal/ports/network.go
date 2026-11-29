package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

type NetworkProvider interface {
	ListPorts(context.Context) ([]domain.Port, error)
	ListConnections(context.Context) ([]domain.Connection, error)
}
