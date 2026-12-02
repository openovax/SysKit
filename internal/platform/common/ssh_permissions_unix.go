//go:build !windows

package common

import (
	"fmt"
	"os"

	"github.com/openovax/syskit/internal/domain"
)

// KeyPermissions reports a key readable by nobody but its owner, which ssh
// requires: mode 0600, or stricter.
func (p *SSHFileProvider) KeyPermissions(path string) (domain.PermState, string) {
	info, err := os.Stat(path)
	if err != nil {
		return domain.PermUnknown, ""
	}
	mode := info.Mode().Perm()
	if mode&0o077 != 0 {
		return domain.PermOpen, fmt.Sprintf("%04o", mode)
	}
	return domain.PermOK, ""
}

// SecurePrivateKey makes a key readable by its owner alone.
func (p *SSHFileProvider) SecurePrivateKey(path string) error {
	return os.Chmod(path, 0o600)
}
