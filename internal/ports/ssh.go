package ports

import (
	"context"

	"github.com/openovax/syskit/internal/domain"
)

// SSHProvider reads the machine's SSH keys and the tools beside them. It
// writes nothing but a key it generated, whose permissions it tightens.
type SSHProvider interface {
	// SSHDir is the user's ssh directory, %USERPROFILE%\.ssh or ~/.ssh.
	SSHDir() (string, error)
	// KeyPermissions reports whether a private key file is readable by
	// others, with a short note naming what is open when it is.
	KeyPermissions(path string) (domain.PermState, string)
	// SecurePrivateKey tightens a key file this tool wrote to its owner:
	// mode 0600, or on Windows an ACL granting the current user alone.
	SecurePrivateKey(path string) error
	// AgentFingerprints lists the SHA256 fingerprints ssh-agent holds, and
	// whether the answer is known: no agent, or no ssh-add, is not known.
	AgentFingerprints(ctx context.Context) ([]string, bool)
}
