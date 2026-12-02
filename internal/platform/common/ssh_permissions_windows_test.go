//go:build windows

package common

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/openovax/syskit/internal/domain"
)

func TestSSHKeyPermissionsOnWindows(t *testing.T) {
	provider := NewSSHProvider()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := provider.SecurePrivateKey(path); err != nil {
		t.Fatalf("SecurePrivateKey: %v", err)
	}
	state, detail := provider.KeyPermissions(path)
	if state != domain.PermOK {
		t.Fatalf("state = %v (%s), want owner-only after SecurePrivateKey", state, detail)
	}
}

func TestSecurePrivateKeyRemovesAnExplicitGrant(t *testing.T) {
	provider := NewSSHProvider()
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("icacls", path, "/grant", "*S-1-1-0:(R)").CombinedOutput(); err != nil {
		t.Fatalf("icacls grant: %v: %s", err, out)
	}
	if state, _ := provider.KeyPermissions(path); state != domain.PermOpen {
		t.Fatalf("state = %v, want the explicit grant seen as open", state)
	}
	if err := provider.SecurePrivateKey(path); err != nil {
		t.Fatalf("SecurePrivateKey: %v", err)
	}
	if state, detail := provider.KeyPermissions(path); state != domain.PermOK {
		t.Fatalf("state = %v (%s), want owner-only after the fix", state, detail)
	}
}
