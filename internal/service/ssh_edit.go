package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/openovax/syskit/internal/domain"
)

// Editing a key this page lists: its comment, its passphrase, its file
// name, or the key itself. A rewrite in place leaves a copy of what it
// replaced, and a key a host is bound to is refused by name.

// EditKey rewrites one key with the changes asked for. A key that opens
// with a passphrase must be given it. A new passphrase replaces the old
// one; without one, an encrypted key keeps its passphrase unless the change
// removes it.
func (s *SSHService) EditKey(ctx context.Context, key domain.SSHKey, changes domain.SSHKeyChanges) (domain.SSHKey, error) {
	if err := ctx.Err(); err != nil {
		return domain.SSHKey{}, err
	}
	data, err := os.ReadFile(key.PrivatePath)
	if err != nil {
		return domain.SSHKey{}, err
	}
	raw, err := parseRawSSHPrivate(data, key.Encrypted, changes.OldPassphrase)
	if err != nil {
		return domain.SSHKey{}, err
	}

	comment := key.Comment
	if changes.Comment != nil {
		comment = sshCommentText(*changes.Comment)
	}
	newBase := key.PrivatePath
	if name := strings.TrimSpace(changes.Name); name != "" && name != filepath.Base(key.PrivatePath) {
		if !sshNamePattern.MatchString(name) {
			return domain.SSHKey{}, domain.ErrSSHNameInvalid
		}
		// The dialog shows the file's name, suffix included, so a name that
		// already says its algorithm keeps it rather than gaining a second.
		candidate := filepath.Join(filepath.Dir(key.PrivatePath), name)
		if algorithmSuffix(name) == "" {
			candidate += algorithmSuffix(filepath.Base(key.PrivatePath))
		}
		if candidate != key.PrivatePath {
			if _, err := os.Stat(candidate); err == nil {
				return domain.SSHKey{}, domain.ErrSSHKeyExists
			}
			if _, err := os.Stat(candidate + ".pub"); err == nil {
				return domain.SSHKey{}, domain.ErrSSHKeyExists
			}
			// The user's own config is never rewritten, so a rename it
			// names would leave that config pointing at nothing.
			referenced, err := s.referencesKey(key.PrivatePath)
			if err != nil {
				return domain.SSHKey{}, err
			}
			if referenced {
				return domain.SSHKey{}, domain.ErrSSHKeyReferenced
			}
		}
		newBase = candidate
	}

	// The new passphrase replaces the old one; without it an encrypted key
	// keeps the passphrase that opened it, unless the change drops it.
	passphrase := changes.NewPassphrase
	if passphrase == "" && !changes.RemovePassphrase && key.Encrypted {
		passphrase = changes.OldPassphrase
	}
	var block *pem.Block
	if passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(raw, comment, []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(raw, comment)
	}
	if err != nil {
		return domain.SSHKey{}, err
	}
	pub, err := ssh.NewPublicKey(publicSSHKey(raw))
	if err != nil {
		return domain.SSHKey{}, err
	}
	authorized := ssh.MarshalAuthorizedKey(pub)
	if comment != "" {
		authorized = append(bytes.TrimSuffix(authorized, []byte("\n")), []byte(" "+comment+"\n")...)
	}

	if newBase == key.PrivatePath {
		// The rewrite replaces the key in place: keep what it replaced, as
		// the delete and config paths do.
		stamp := time.Now().UTC().Format("20060102T150405")
		if err := backupSSHFile(key.PrivatePath, key.PrivatePath+".syskit-backup-"+stamp); err != nil {
			return domain.SSHKey{}, err
		}
		if key.PublicPath != "" {
			if err := backupSSHFile(key.PublicPath, key.PublicPath+".syskit-backup-"+stamp); err != nil {
				return domain.SSHKey{}, err
			}
		}
	}
	if err := os.WriteFile(newBase, pem.EncodeToMemory(block), 0o600); err != nil {
		return domain.SSHKey{}, err
	}
	if err := s.provider.SecurePrivateKey(newBase); err != nil {
		return domain.SSHKey{}, err
	}
	if err := os.WriteFile(newBase+".pub", authorized, 0o644); err != nil {
		return domain.SSHKey{}, err
	}

	if newBase != key.PrivatePath {
		// The bindings move first: without them the new files are orphans,
		// so the old ones stay and the new pair goes.
		if err := s.rebindSSHKey(key.PrivatePath, newBase); err != nil {
			os.Remove(newBase)
			os.Remove(newBase + ".pub")
			return domain.SSHKey{}, err
		}
		if key.PublicPath != "" {
			os.Remove(key.PublicPath)
		}
		os.Remove(key.PrivatePath)
	}

	fingerprints, agentKnown := s.provider.AgentFingerprints(ctx)
	inAgent := make(map[string]bool, len(fingerprints))
	for _, fingerprint := range fingerprints {
		inAgent[fingerprint] = true
	}
	edited, ok := s.describe(ctx, newBase, key.Managed, agentKnown, inAgent)
	if !ok {
		return domain.SSHKey{}, fmt.Errorf("the edited key could not be read back")
	}
	return edited, nil
}

// FixKeyPermissions leaves a key readable by its owner alone.
func (s *SSHService) FixKeyPermissions(key domain.SSHKey) error {
	return s.provider.SecurePrivateKey(key.PrivatePath)
}

// DeleteKey copies a key and its .pub to timestamped backups and removes
// them. A key a host is bound to is refused: unbind it first.
func (s *SSHService) DeleteKey(ctx context.Context, key domain.SSHKey) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return err
	}
	bindings, err := s.managedBindings(managedPath)
	if err != nil {
		return err
	}
	for _, identity := range bindings {
		if sameSSHPath(identity, key.PrivatePath) {
			return domain.ErrSSHKeyInUse
		}
	}
	referenced, err := s.referencesKey(key.PrivatePath)
	if err != nil {
		return err
	}
	if referenced {
		return domain.ErrSSHKeyReferenced
	}
	stamp := time.Now().UTC().Format("20060102T150405")
	for _, path := range []string{key.PrivatePath, key.PublicPath} {
		if path == "" {
			continue
		}
		if err := backupSSHFile(path, path+".syskit-backup-"+stamp); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// rebindSSHKey points the managed blocks that named oldPath at newPath.
func (s *SSHService) rebindSSHKey(oldPath, newPath string) error {
	managedPath, err := s.ManagedConfigPath()
	if err != nil {
		return err
	}
	hosts, err := s.managedHosts(managedPath)
	if err != nil {
		return err
	}
	moved := false
	for i := range hosts {
		for j, identity := range hosts[i].IdentityFiles {
			if sameSSHPath(identity, oldPath) {
				hosts[i].IdentityFiles[j] = newPath
				moved = true
			}
		}
	}
	if !moved {
		return nil
	}
	return writeManagedHosts(managedPath, hosts)
}

// parseRawSSHPrivate opens a private key for rewriting. A key that needs a
// passphrase is opened only with the right one.
func parseRawSSHPrivate(data []byte, encrypted bool, passphrase string) (crypto.PrivateKey, error) {
	if encrypted {
		if passphrase == "" {
			return nil, domain.ErrSSHPassphrase
		}
		raw, err := ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(passphrase))
		if err != nil {
			return nil, domain.ErrSSHPassphrase
		}
		return raw, nil
	}
	raw, err := ssh.ParseRawPrivateKey(data)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// publicSSHKey is the public half of a private key, as ssh.NewPublicKey
// takes it.
func publicSSHKey(private crypto.PrivateKey) crypto.PublicKey {
	switch key := private.(type) {
	case ed25519.PrivateKey:
		return key.Public()
	case *ed25519.PrivateKey:
		return key.Public()
	case *rsa.PrivateKey:
		return key.Public()
	case *ecdsa.PrivateKey:
		return key.Public()
	default:
		return nil
	}
}

// algorithmSuffix is the file-name tail a managed key carries, so a rename
// keeps saying which algorithm the key is.
func algorithmSuffix(name string) string {
	for _, suffix := range []string{"_ed25519", "_rsa", "_ecdsa"} {
		if strings.HasSuffix(name, suffix) {
			return suffix
		}
	}
	return ""
}

// sameSSHPath compares two paths the way the platform's file system does:
// the Windows and macOS file systems ignore case, Linux does not.
func sameSSHPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// backupSSHFile copies a file to beside it, keeping its permissions.
func backupSSHFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if info, statErr := os.Stat(from); statErr == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(to, data, mode)
}
