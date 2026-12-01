//go:build !windows && !darwin

package hostsfile

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

// ApplyElevated writes the hosts file through a copy of this executable run
// under pkexec, which asks the desktop's own authorization agent. A machine
// without pkexec has no way to ask, which is reported rather than bypassed.
func ApplyElevated(ctx context.Context, content []byte, expectHash string) error {
	request, err := newElevationRequest(content, expectHash)
	if err != nil {
		return err
	}
	defer request.cleanup()

	exe, err := selfExecutable()
	if err != nil {
		return err
	}
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return fmt.Errorf("%w: pkexec is not installed", domain.ErrElevationUnavailable)
	}
	output, err := exec.CommandContext(ctx, pkexec, exe, "--hosts-apply", request.request).CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 126 {
			return fmt.Errorf("%w: the authorization prompt was dismissed", domain.ErrElevationCancelled)
		}
		return fmt.Errorf("%w: %v %s", domain.ErrElevationUnavailable, err, strings.TrimSpace(string(output)))
	}
	return request.wait(ctx)
}
