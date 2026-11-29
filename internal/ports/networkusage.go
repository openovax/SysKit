package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

// ProcessNetworkUsageProvider reports how many bytes each process has moved.
// It is optional: a platform without per-process counters does not
// implement it, and the overview then ranks nothing by application and
// shows the machine-wide figure alone.
type ProcessNetworkUsageProvider interface {
	ProcessNetworkUsage(context.Context) ([]domain.ProcessNetworkUsage, error)
}
