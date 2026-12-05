package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// SSHService reads the machine's ssh keys and generates isolated ones. It
// never opens a private key it did not write: a key without its passphrase
// is described from its .pub beside it.
type SSHService struct {
	provider ports.SSHProvider
}

// NewSSHService returns the service over the platform's ssh provider.
func NewSSHService(provider ports.SSHProvider) *SSHService {
	return &SSHService{provider: provider}
}

// SSHManagedDir is the subdirectory of the ssh directory that holds the
// keys this tool generated.
const SSHManagedDir = "syskit"

// sshNamePattern is what a generated key's purpose may be: the file name
// is built from it, so it is one plain word.
var sshNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Dir is the user's ssh directory.
func (s *SSHService) Dir() (string, error) { return s.provider.SSHDir() }

// Keys lists the private keys in the ssh directory and in the managed
// subdirectory, each as read-only unless this tool generated it.
func (s *SSHService) Keys(ctx context.Context) ([]domain.SSHKey, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.provider.SSHDir()
	if err != nil {
		return nil, err
	}
	fingerprints, agentKnown := s.provider.AgentFingerprints(ctx)
	inAgent := make(map[string]bool, len(fingerprints))
	for _, fingerprint := range fingerprints {
		inAgent[fingerprint] = true
	}
	keys := make([]domain.SSHKey, 0, 8)
	for _, dir := range []struct {
		path    string
		managed bool
	}{
		{root, false},
		{filepath.Join(root, SSHManagedDir), true},
	} {
		entries, err := os.ReadDir(dir.path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			// A timestamped backup holds a private key too; it is a safety
			// copy, not a key to list, edit or bind.
			if entry.IsDir() || strings.HasSuffix(name, ".pub") ||
				strings.HasPrefix(name, ".") || sshBackupMark(name) {
				continue
			}
			key, ok := s.describe(ctx, filepath.Join(dir.path, name), dir.managed, agentKnown, inAgent)
			if !ok {
				continue
			}
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Managed != keys[j].Managed {
			return keys[i].Managed
		}
		return keys[i].Name < keys[j].Name
	})
	return keys, nil
}

// describe reads one file as a private key. A file that is not one is
// reported as absent, so a stray file in the directory is left alone.
func (s *SSHService) describe(ctx context.Context, path string, managed, agentKnown bool, inAgent map[string]bool) (domain.SSHKey, bool) {
	data, err := os.ReadFile(path)
	if err != nil || !looksLikePrivateKey(data) {
		return domain.SSHKey{}, false
	}
	key := domain.SSHKey{
		Name:        filepath.Base(path),
		PrivatePath: path,
		Managed:     managed,
	}
	if _, err := os.Stat(path + ".pub"); err == nil {
		key.PublicPath = path + ".pub"
	}
	signer, err := ssh.ParsePrivateKey(data)
	switch {
	case err == nil:
		key.Type, key.Bits, key.Fingerprint = describeSSHPublic(signer.PublicKey())
	case encryptedKey(data, err):
		key.Encrypted = true
	}
	if key.PublicPath != "" {
		if pub, comment, ok := readSSHPublicFile(key.PublicPath); ok {
			if key.Fingerprint == "" {
				key.Type, key.Bits, key.Fingerprint = describeSSHPublic(pub)
			}
			key.Comment = comment
		}
	}
	if err := ctx.Err(); err != nil {
		return domain.SSHKey{}, false
	}
	key.PermState, key.PermDetail = s.provider.KeyPermissions(path)
	key.AgentKnown = agentKnown
	key.InAgent = agentKnown && key.Fingerprint != "" && inAgent[key.Fingerprint]
	return key, true
}

// PublicKey reads one key's .pub file, as the page copies it.
func (s *SSHService) PublicKey(key domain.SSHKey) (string, error) {
	if key.PublicPath == "" {
		return "", fmt.Errorf("the key has no .pub file")
	}
	data, err := os.ReadFile(key.PublicPath)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// Generate writes one isolated key pair in the managed directory:
// <name>_<algorithm> and its .pub beside it, readable by its owner alone.
// A name already taken by a key is refused rather than overwritten.
func (s *SSHService) Generate(ctx context.Context, spec domain.SSHKeySpec) (domain.SSHKey, error) {
	if err := ctx.Err(); err != nil {
		return domain.SSHKey{}, err
	}
	name := strings.TrimSpace(spec.Name)
	if !sshNamePattern.MatchString(name) {
		return domain.SSHKey{}, domain.ErrSSHNameInvalid
	}
	var private crypto.PrivateKey
	var algorithm string
	switch spec.Algorithm {
	case "", "ed25519":
		_, generated, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return domain.SSHKey{}, err
		}
		private, algorithm = generated, "ed25519"
	case "rsa":
		generated, err := rsa.GenerateKey(rand.Reader, 4096)
		if err != nil {
			return domain.SSHKey{}, err
		}
		private, algorithm = generated, "rsa"
	default:
		return domain.SSHKey{}, domain.ErrSSHAlgorithm
	}
	if err := ctx.Err(); err != nil {
		return domain.SSHKey{}, err
	}

	root, err := s.provider.SSHDir()
	if err != nil {
		return domain.SSHKey{}, err
	}
	dir := filepath.Join(root, SSHManagedDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return domain.SSHKey{}, err
	}
	base := filepath.Join(dir, name+"_"+algorithm)
	// A quick refusal before the expensive marshal; the writes below decide
	// it again with O_EXCL, which is what closes the race.
	if _, err := os.Stat(base); err == nil {
		return domain.SSHKey{}, domain.ErrSSHKeyExists
	}
	if _, err := os.Stat(base + ".pub"); err == nil {
		return domain.SSHKey{}, domain.ErrSSHKeyExists
	}

	comment := sshCommentText(spec.Comment)
	var block *pem.Block
	if spec.Passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, comment, []byte(spec.Passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(private, comment)
	}
	if err != nil {
		return domain.SSHKey{}, err
	}
	pub, err := ssh.NewPublicKey(private.(interface{ Public() crypto.PublicKey }).Public())
	if err != nil {
		return domain.SSHKey{}, err
	}
	authorized := ssh.MarshalAuthorizedKey(pub)
	if comment != "" {
		authorized = append(bytes.TrimSuffix(authorized, []byte("\n")), []byte(" "+comment+"\n")...)
	}

	// The pair is created with O_EXCL rather than written by path: between
	// the check above and this write another generation - or a key the
	// person just copied in - could take the name, and a plain write would
	// then replace a key this call never read.
	if err := writeNewFile(base, pem.EncodeToMemory(block), 0o600); err != nil {
		if errors.Is(err, os.ErrExist) {
			return domain.SSHKey{}, domain.ErrSSHKeyExists
		}
		return domain.SSHKey{}, err
	}
	if err := s.provider.SecurePrivateKey(base); err != nil {
		os.Remove(base)
		return domain.SSHKey{}, err
	}
	if err := writeNewFile(base+".pub", authorized, 0o644); err != nil {
		os.Remove(base)
		if errors.Is(err, os.ErrExist) {
			return domain.SSHKey{}, domain.ErrSSHKeyExists
		}
		return domain.SSHKey{}, err
	}

	fingerprints, agentKnown := s.provider.AgentFingerprints(ctx)
	inAgent := make(map[string]bool, len(fingerprints))
	for _, fingerprint := range fingerprints {
		inAgent[fingerprint] = true
	}
	key, ok := s.describe(ctx, base, true, agentKnown, inAgent)
	if !ok {
		return domain.SSHKey{}, fmt.Errorf("the generated key could not be read back")
	}
	return key, nil
}

// sshCommentText keeps a key comment on one line: a newline would break
// the .pub file it is written into.
func sshCommentText(value string) string {
	value = strings.ReplaceAll(value, "\r\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

// sshBackupMark reports a file this tool kept as a timestamped backup of
// something it replaced.
func sshBackupMark(name string) bool {
	return strings.Contains(name, ".syskit-backup-")
}

// looksLikePrivateKey reports a PEM private key, which is what the page
// lists: public keys, known_hosts and config stay out of it.
func looksLikePrivateKey(data []byte) bool {
	return bytes.HasPrefix(data, []byte("-----BEGIN OPENSSH PRIVATE KEY-----")) ||
		bytes.HasPrefix(data, []byte("-----BEGIN RSA PRIVATE KEY-----")) ||
		bytes.HasPrefix(data, []byte("-----BEGIN EC PRIVATE KEY-----")) ||
		bytes.HasPrefix(data, []byte("-----BEGIN PRIVATE KEY-----"))
}

// encryptedKey reports a private key that opens with a passphrase: the
// OpenSSH format says so in its error, the legacy PEM format in its header.
func encryptedKey(data []byte, err error) bool {
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		return true
	}
	return bytes.Contains(data, []byte("ENCRYPTED"))
}

// describeSSHPublic names a public key's type, size and fingerprint.
func describeSSHPublic(pub ssh.PublicKey) (string, int, string) {
	keyType, bits := pub.Type(), 0
	if cryptoKey, ok := pub.(ssh.CryptoPublicKey); ok {
		switch public := cryptoKey.CryptoPublicKey().(type) {
		case ed25519.PublicKey:
			bits = ed25519.PublicKeySize * 8
		case *rsa.PublicKey:
			bits = public.N.BitLen()
		case *ecdsa.PublicKey:
			bits = public.Curve.Params().BitSize
		}
	}
	return keyType, bits, ssh.FingerprintSHA256(pub)
}

// readSSHPublicFile reads one .pub file, as ssh writes it.
func readSSHPublicFile(path string) (ssh.PublicKey, string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", false
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		return nil, "", false
	}
	return pub, comment, true
}

// writeNewFile writes a file only if the path does not exist, so that a
// concurrent generation or a key the person placed there is never replaced.
// The caller maps os.ErrExist to ErrSSHKeyExists; a partial file is removed.
func writeNewFile(path string, data []byte, perm os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return err
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}
