package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/openovax/syskit/internal/domain"
)

// fakeSSHProvider points the service at a temporary ssh directory, so a
// test never reads or writes the machine's own keys.
type fakeSSHProvider struct {
	dir        string
	open       map[string]bool
	agent      []string
	agentKnown bool
}

func (p *fakeSSHProvider) SSHDir() (string, error) { return p.dir, nil }

func (p *fakeSSHProvider) KeyPermissions(path string) (domain.PermState, string) {
	if p.open[path] {
		return domain.PermOpen, "0644"
	}
	return domain.PermOK, ""
}

func (p *fakeSSHProvider) SecurePrivateKey(path string) error {
	return os.Chmod(path, 0o600)
}

func (p *fakeSSHProvider) AgentFingerprints(context.Context) ([]string, bool) {
	return p.agent, p.agentKnown
}

func newSSHTestService(t *testing.T) (*SSHService, *fakeSSHProvider) {
	t.Helper()
	provider := &fakeSSHProvider{dir: filepath.Join(t.TempDir(), ".ssh"), agentKnown: true}
	return NewSSHService(provider), provider
}

func TestSSHGenerateWritesAnIsolatedKey(t *testing.T) {
	service, provider := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{
		Name: "github_work", Comment: "wuchunfu@dev",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	wantPath := filepath.Join(provider.dir, SSHManagedDir, "github_work_ed25519")
	if key.PrivatePath != wantPath || key.Name != "github_work_ed25519" {
		t.Fatalf("key = %+v, want %s", key, wantPath)
	}
	if !key.Managed || key.Type != "ssh-ed25519" || key.Bits != 256 {
		t.Fatalf("key = %+v, want a managed ed25519 key", key)
	}
	if !strings.HasPrefix(key.Fingerprint, "SHA256:") || key.Comment != "wuchunfu@dev" {
		t.Fatalf("key = %+v, want a fingerprint and the comment", key)
	}
	if key.PermState != domain.PermOK || key.Encrypted {
		t.Fatalf("key = %+v, want an unencrypted key with owner-only permissions", key)
	}
	if _, err := os.Stat(key.PublicPath); err != nil {
		t.Fatalf("the .pub file is missing: %v", err)
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(readFile(t, key.PublicPath))
	if err != nil || comment != "wuchunfu@dev" {
		t.Fatalf("the .pub does not parse: %v, comment %q", err, comment)
	}
	if got := ssh.FingerprintSHA256(pub); got != key.Fingerprint {
		t.Fatalf("fingerprint = %q, the .pub says %q", key.Fingerprint, got)
	}
}

func TestSSHGenerateKeepsTheCommentOnOneLine(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{
		Name: "oneline", Comment: "a\nb",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	data := readFile(t, key.PublicPath)
	if strings.Count(string(data), "\n") != 1 {
		t.Fatalf("the .pub holds more than one line: %q", data)
	}
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(data)
	if err != nil {
		t.Fatalf("ParseAuthorizedKey: %v", err)
	}
	if pub == nil || comment != "a b" {
		t.Fatalf("comment = %q, want one line", comment)
	}
}

func TestSSHGenerateRefusesANameAlreadyTaken(t *testing.T) {
	service, _ := newSSHTestService(t)
	spec := domain.SSHKeySpec{Name: "github"}
	if _, err := service.Generate(context.Background(), spec); err != nil {
		t.Fatalf("first Generate: %v", err)
	}
	if _, err := service.Generate(context.Background(), spec); !errors.Is(err, domain.ErrSSHKeyExists) {
		t.Fatalf("second Generate: err = %v, want a refusal", err)
	}
}

// A .pub without its private key still takes the name: writing the private
// half first and then failing on the public one must not leave a key pair
// half written, and must not replace the .pub that was there.
func TestSSHGenerateRefusesWhenOnlyThePublicHalfExists(t *testing.T) {
	service, provider := newSSHTestService(t)
	dir := filepath.Join(provider.dir, SSHManagedDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "half_ed25519")
	pubPath := base + ".pub"
	if err := os.WriteFile(pubPath, []byte("ssh-ed25519 AAAA copied\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "half"}); !errors.Is(err, domain.ErrSSHKeyExists) {
		t.Fatalf("err = %v, want the half-taken name refused", err)
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatalf("a private key was left behind: %v", err)
	}
	data, err := os.ReadFile(pubPath)
	if err != nil || string(data) != "ssh-ed25519 AAAA copied\n" {
		t.Fatalf("the existing .pub was replaced: %q, %v", data, err)
	}
}

func TestSSHGenerateRefusesAnUnsafeName(t *testing.T) {
	service, _ := newSSHTestService(t)
	for _, name := range []string{"", "../escape", "Upper", "a/b", "a b"} {
		if _, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: name}); !errors.Is(err, domain.ErrSSHNameInvalid) {
			t.Errorf("name %q: err = %v, want the name refused", name, err)
		}
	}
}

func TestSSHGenerateRefusesAnUnknownAlgorithm(t *testing.T) {
	service, _ := newSSHTestService(t)
	if _, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "x", Algorithm: "dsa"}); !errors.Is(err, domain.ErrSSHAlgorithm) {
		t.Fatalf("err = %v, want the algorithm refused", err)
	}
}

func TestSSHKeysListsExistingAndManagedKeys(t *testing.T) {
	service, provider := newSSHTestService(t)
	if _, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "gitlab"}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	writeExistingKey(t, filepath.Join(provider.dir, "id_existing"))

	keys, err := service.Keys(context.Background())
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("%d keys, want the managed one and the existing one: %+v", len(keys), keys)
	}
	if !keys[0].Managed || keys[0].Name != "gitlab_ed25519" {
		t.Errorf("first key = %+v, want the managed key first", keys[0])
	}
	if keys[1].Managed || keys[1].Name != "id_existing" || keys[1].Type != "ssh-ed25519" {
		t.Errorf("second key = %+v, want the existing ed25519 key", keys[1])
	}
	if keys[0].Fingerprint == "" || keys[1].Fingerprint == "" {
		t.Errorf("a key is listed without a fingerprint: %+v", keys)
	}
}

func TestSSHKeysToleratesAMissingDirectory(t *testing.T) {
	service, provider := newSSHTestService(t)
	if _, err := os.Stat(provider.dir); !os.IsNotExist(err) {
		t.Fatalf("the test directory exists already")
	}
	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 0 {
		t.Fatalf("Keys over no directory = %v, %v; want none and no error", keys, err)
	}
}

func TestSSHKeysDescribesAnEncryptedKeyFromItsPub(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeEncryptedKey(t, provider.dir, "locked", false)

	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	key := keys[0]
	if !key.Encrypted || key.Fingerprint == "" || key.Type != "ssh-ed25519" {
		t.Fatalf("key = %+v, want an encrypted key described from its .pub", key)
	}
}

func TestSSHKeysAnEncryptedKeyWithoutItsPubHasNoFingerprint(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeEncryptedKey(t, provider.dir, "solitary", true)

	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	if !keys[0].Encrypted || keys[0].Fingerprint != "" {
		t.Fatalf("key = %+v, want an encrypted key with no fingerprint", keys[0])
	}
}

func TestSSHGenerateWithAPassphraseLocksTheKey(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{
		Name: "locked", Passphrase: "correct horse",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !key.Encrypted || key.Fingerprint == "" || key.PermState != domain.PermOK {
		t.Fatalf("key = %+v, want an encrypted key with a fingerprint", key)
	}
	data := readFile(t, key.PrivatePath)
	if _, err := ssh.ParsePrivateKey(data); err == nil {
		t.Fatal("the private key opens without its passphrase")
	}
	if _, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte("correct horse")); err != nil {
		t.Fatalf("the private key does not open with its passphrase: %v", err)
	}
}

func TestSSHKeysMarkWhatTheAgentHolds(t *testing.T) {
	service, provider := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	provider.agent = []string{key.Fingerprint}

	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	if !keys[0].InAgent {
		t.Fatalf("key = %+v, want it marked as held by the agent", keys[0])
	}
}

func TestSSHKeysReportOpenPermissions(t *testing.T) {
	service, provider := newSSHTestService(t)
	if _, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "loose"}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	provider.open = map[string]bool{filepath.Join(provider.dir, SSHManagedDir, "loose_ed25519"): true}

	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	if keys[0].PermState != domain.PermOpen || keys[0].PermDetail == "" {
		t.Fatalf("key = %+v, want it reported as too open", keys[0])
	}
}

// writeExistingKey writes an unencrypted key pair outside the managed
// directory, as a person's own key would be.
func writeExistingKey(t *testing.T, base string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(base), 0o700); err != nil {
		t.Fatal(err)
	}
	writeTestKeyPair(t, base, "")
}

// writeEncryptedKey writes a passphrase-protected key pair into dir, with
// its .pub left out when withoutPub is set.
func writeEncryptedKey(t *testing.T, dir, name string, withoutPub bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, name)
	writeTestKeyPair(t, base, "secret")
	if withoutPub {
		if err := os.Remove(base + ".pub"); err != nil {
			t.Fatal(err)
		}
	}
}

// writeTestKeyPair writes an ed25519 key pair as ssh-keygen would, with the
// passphrase when one is given.
func writeTestKeyPair(t *testing.T, base, passphrase string) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(private, "")
	}
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".pub", ssh.MarshalAuthorizedKey(pub), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
