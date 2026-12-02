package common

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/openovax/syskit/internal/platform/childproc"
	"github.com/openovax/syskit/internal/ports"
)

// SSHFileProvider reads the user's ssh directory: the keys in it, what
// ssh-agent holds, and a generated key's permissions. The permission check
// is the platform's, in ssh_permissions_*.go.
type SSHFileProvider struct{}

func NewSSHProvider() *SSHFileProvider { return &SSHFileProvider{} }

// SSHDir is the user's ssh directory.
func (p *SSHFileProvider) SSHDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ssh"), nil
}

// AgentFingerprints lists what ssh-agent holds. A machine without ssh-add,
// or without an agent, is not an error: the page then says the state is
// unknown, rather than claiming the keys are absent.
func (p *SSHFileProvider) AgentFingerprints(ctx context.Context) ([]string, bool) {
	path, err := exec.LookPath("ssh-add")
	if err != nil {
		return nil, false
	}
	cmd := exec.CommandContext(ctx, path, "-l")
	childproc.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			// The agent runs and holds no keys.
			return nil, true
		}
		return nil, false
	}
	var fingerprints []string
	for _, line := range strings.Split(string(out), "\n") {
		for _, field := range strings.Fields(line) {
			if strings.HasPrefix(field, "SHA256:") {
				fingerprints = append(fingerprints, field)
				break
			}
		}
	}
	return fingerprints, true
}

var _ ports.SSHProvider = (*SSHFileProvider)(nil)
