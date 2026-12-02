//go:build !windows

package common

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestSSHKeyPermissionsOnUnix(t *testing.T) {
	provider := NewSSHProvider()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if state, detail := provider.KeyPermissions(path); state != domain.PermOK {
		t.Fatalf("state = %v (%s), want owner-only for 0600", state, detail)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if state, detail := provider.KeyPermissions(path); state != domain.PermOpen || detail != "0644" {
		t.Fatalf("state = %v (%s), want it reported as 0644 open", state, detail)
	}
	if err := provider.SecurePrivateKey(path); err != nil {
		t.Fatalf("SecurePrivateKey: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %04o after SecurePrivateKey, want 0600", mode)
	}
}
