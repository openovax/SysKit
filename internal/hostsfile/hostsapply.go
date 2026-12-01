package hostsfile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

// elevationRequest is one write handed to a privileged copy of this
// executable: where its request and result live, and the directory that holds
// both until the answer arrives.
type elevationRequest struct {
	dir     string
	request string
	result  string
}

func newElevationRequest(content []byte, expectHash string) (*elevationRequest, error) {
	dir, err := os.MkdirTemp("", "syskit-hosts-")
	if err != nil {
		return nil, fmt.Errorf("create request directory: %w", err)
	}
	request := elevationRequest{
		dir:     dir,
		request: filepath.Join(dir, "request.json"),
		result:  filepath.Join(dir, "result.json"),
	}
	data, err := json.Marshal(ApplyRequest{Content: content, ExpectHash: expectHash})
	if err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("encode the write request: %w", err)
	}
	if err := os.WriteFile(request.request, data, 0o600); err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("write the request: %w", err)
	}
	return &request, nil
}

func (r *elevationRequest) cleanup() {
	_ = os.RemoveAll(r.dir)
}

// wait polls for the helper's answer. The helper is a separate process: its
// exit is not observable through every launcher, so it reports by file.
func (r *elevationRequest) wait(ctx context.Context) error {
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if _, err := os.Stat(r.result); err == nil {
			return ReadApplyResult(r.result)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: no answer from the elevated write", domain.ErrElevationUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// selfExecutable is the copy the elevated helper is launched from: the same
// binary, so an installed app needs no second program beside it.
func selfExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find this executable: %w", err)
	}
	return exe, nil
}
