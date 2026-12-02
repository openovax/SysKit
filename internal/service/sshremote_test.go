package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/openovax/syskit/internal/domain"
)

func TestRecordKnownHostWritesTheLineOnce(t *testing.T) {
	service, provider := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "known"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(readFile(t, key.PublicPath))
	if err != nil {
		t.Fatalf("ParseAuthorizedKey: %v", err)
	}
	target := domain.SSHTarget{Host: "Example.COM", Port: "2222"}
	if err := service.recordKnownHost(target, pub); err != nil {
		t.Fatalf("recordKnownHost: %v", err)
	}
	if err := service.recordKnownHost(target, pub); err != nil {
		t.Fatalf("recordKnownHost again: %v", err)
	}
	path := filepath.Join(provider.dir, "known_hosts")
	lines := strings.Split(strings.TrimSpace(string(readFile(t, path))), "\n")
	if len(lines) != 1 {
		t.Fatalf("known_hosts lines = %q, want one", lines)
	}
	if !strings.HasPrefix(lines[0], "[example.com]:2222 ssh-ed25519 ") {
		t.Fatalf("line = %q, want the bracketed name", lines[0])
	}
	if _, err := knownhosts.New(path); err != nil {
		t.Fatalf("the written file does not parse: %v", err)
	}
	if got := knownHostsName("10.0.0.5", ""); got != "10.0.0.5" {
		t.Fatalf("default-port name = %q", got)
	}
}

func TestABrokenKnownHostsIsAnError(t *testing.T) {
	service, provider := newSSHTestService(t)
	if err := os.MkdirAll(provider.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(provider.dir, "known_hosts"), []byte("not a known_hosts line"), 0o600); err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	if _, err := service.probeCallback(&fingerprint); err == nil {
		t.Fatal("a known_hosts that does not parse was read as an empty one")
	}
}

func TestProbeFailureReportsTheUsefulError(t *testing.T) {
	keyErr := errors.New("incorrect passphrase")
	handshakeErr := errors.New("unable to authenticate")
	if got := probeFailure(nil, keyErr, nil); got != keyErr.Error() {
		t.Fatalf("nothing tried: %q, want the key error", got)
	}
	// The password got through even though the key did not: no failure.
	withPassword := []ssh.AuthMethod{ssh.Password("p")}
	if got := probeFailure(withPassword, keyErr, nil); got != "" {
		t.Fatalf("the login worked: %q, want no error", got)
	}
	if got := probeFailure(withPassword, nil, handshakeErr); got != handshakeErr.Error() {
		t.Fatalf("the handshake failed: %q, want its message", got)
	}
}

func TestSSHAddressDefaultsThePort(t *testing.T) {
	if got := sshAddress(domain.SSHTarget{Host: "example.com"}); got != "example.com:22" {
		t.Fatalf("address = %q, want port 22", got)
	}
	if got := sshAddress(domain.SSHTarget{Host: "example.com", Port: "2222"}); got != "example.com:2222" {
		t.Fatalf("address = %q, want the port given", got)
	}
}

func TestShellSingleQuoteQuotesTheLine(t *testing.T) {
	if got := shellSingleQuote("ssh-ed25519 AAAA me@dev"); got != "'ssh-ed25519 AAAA me@dev'" {
		t.Fatalf("quoted = %q", got)
	}
	if got := shellSingleQuote("it's"); got != `'it'\''s'` {
		t.Fatalf("quoted = %q, want the quote escaped", got)
	}
}

func TestAuthorizedKeyLineComesFromThePub(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github", Comment: "me@dev"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	line, err := service.AuthorizedKeyLine(context.Background(), key, "")
	if err != nil {
		t.Fatalf("AuthorizedKeyLine: %v", err)
	}
	if !strings.HasPrefix(line, "ssh-ed25519 ") || !strings.HasSuffix(line, " me@dev") {
		t.Fatalf("line = %q", line)
	}
}

func TestAuthorizedKeyLineIsMadeFromAnEncryptedKey(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeEncryptedKey(t, provider.dir, "locked", true)
	keys, err := service.Keys(context.Background())
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	key := keys[0]
	if key.PublicPath != "" {
		t.Fatalf("the fixture should have no .pub: %+v", key)
	}
	if _, err := service.AuthorizedKeyLine(context.Background(), key, "wrong"); err == nil {
		t.Fatal("a wrong passphrase made a key line")
	}
	line, err := service.AuthorizedKeyLine(context.Background(), key, "secret")
	if err != nil {
		t.Fatalf("AuthorizedKeyLine: %v", err)
	}
	if !strings.HasPrefix(line, "ssh-ed25519 ") {
		t.Fatalf("line = %q", line)
	}
}
