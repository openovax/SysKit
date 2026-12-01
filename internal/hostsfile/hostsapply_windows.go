//go:build windows

package hostsfile

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
)

// ApplyElevated writes the hosts file through a copy of this executable that
// the system starts as administrator. The consent prompt is the system's own;
// dismissing it is reported as cancelled, so the page can say what happened.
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
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return fmt.Errorf("encode the elevation verb: %w", err)
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return fmt.Errorf("encode this executable: %w", err)
	}
	args, err := windows.UTF16PtrFromString(`--hosts-apply "` + request.request + `"`)
	if err != nil {
		return fmt.Errorf("encode the request path: %w", err)
	}
	if err := windows.ShellExecute(0, verb, file, args, nil, windows.SW_HIDE); err != nil {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return fmt.Errorf("%w: the system prompt was dismissed", domain.ErrElevationCancelled)
		}
		return fmt.Errorf("%w: %v", domain.ErrElevationUnavailable, err)
	}
	return request.wait(ctx)
}
