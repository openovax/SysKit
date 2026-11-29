//go:build !unix && !windows

package service

import (
	"os"

	"github.com/openovax/syskit/internal/domain"
)

// elevated reports false on platforms without a privilege model this
// build knows about: the tool reports what it can prove, not what it
// assumes.
func elevated() bool { return false }

// signalZero reports that signalling is not available here.
func signalZero(*os.Process) error { return domain.ErrUnsupported }
