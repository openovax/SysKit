package common

import (
	"fmt"

	"github.com/openovax/syskit/internal/domain"
)

// ErrProcessEndedDuringScan marks a process that was gone before any of its
// files were read. A whole-machine scan meets these constantly and skipping
// them is normal, so it must not count them as failures. A scan of one PID
// still answers "no such process", because it wraps ErrProcessNotFound.
//
// A process that ends mid-scan, after rows were read, is a different case:
// it is reported (as a partial result) because the rows it left may be
// incomplete.
var ErrProcessEndedDuringScan = fmt.Errorf("%w: process ended during scan", domain.ErrProcessNotFound)
