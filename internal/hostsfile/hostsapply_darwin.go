//go:build darwin

package hostsfile

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/openovax/syskit/internal/domain"
)

// ApplyElevated writes the hosts file through a copy of this executable run
// with administrator privileges. The system's authorization prompt is the
// only dialog; dismissing it is reported as cancelled.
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
	command := shellQuote(exe) + " --hosts-apply " + shellQuote(request.request)
	script := "do shell script " + shellQuote(command) + " with administrator privileges"
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		text := strings.TrimSpace(string(output))
		if strings.Contains(text, "-128") {
			return fmt.Errorf("%w: the authorization prompt was dismissed", domain.ErrElevationCancelled)
		}
		return fmt.Errorf("%w: %v %s", domain.ErrElevationUnavailable, err, text)
	}
	return request.wait(ctx)
}

// shellQuote wraps one argument for /bin/sh.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
