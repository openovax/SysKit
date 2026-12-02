package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/openovax/syskit/internal/domain"
)

// The config the tool writes is one file of its own, and one line added to
// the user's: these tests hold it to that, before and after every change.

func writeSSHConfig(t *testing.T, dir, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSSHHostsReadsTheBlocks(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeSSHConfig(t, provider.dir, "# mine\nHost github.com\n  User git\n  HostName github.com\n  IdentityFile ~/.ssh/id_github\n\nHost lab\n  Port 2222\n")

	hosts, err := service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	if len(hosts) != 2 {
		t.Fatalf("%d hosts, want 2: %+v", len(hosts), hosts)
	}
	github := hosts[0]
	if github.Pattern != "github.com" || github.User != "git" || github.HostName != "github.com" ||
		len(github.IdentityFiles) != 1 || github.IdentityFiles[0] != "~/.ssh/id_github" || github.Managed {
		t.Fatalf("github block = %+v", github)
	}
	if hosts[1].Pattern != "lab" || hosts[1].Port != "2222" {
		t.Fatalf("lab block = %+v", hosts[1])
	}
}

func TestSSHBindWritesItsOwnFileAndOneIncludeLine(t *testing.T) {
	service, provider := newSSHTestService(t)
	configPath := writeSSHConfig(t, provider.dir, "# mine\nHost github.com\n  User git\n")
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	added, err := service.BindKey(context.Background(), "github.com", key)
	if err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if !added {
		t.Fatal("the include line was not added")
	}
	config := string(readFile(t, configPath))
	if !strings.HasPrefix(config, "# mine\nHost github.com\n  User git\n") {
		t.Fatalf("the user's config was rewritten: %q", config)
	}
	if !strings.HasSuffix(config, SSHIncludeLine+"\n") {
		t.Fatalf("the include line is missing: %q", config)
	}
	backups, err := filepath.Glob(configPath + ".syskit-backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	managed, err := service.ManagedConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	managedText := string(readFile(t, managed))
	for _, want := range []string{"Host github.com", "IdentityFile " + key.PrivatePath, "IdentitiesOnly yes"} {
		if !strings.Contains(managedText, want) {
			t.Fatalf("the managed config lacks %q: %q", want, managedText)
		}
	}

	other, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "lab"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	added, err = service.BindKey(context.Background(), "lab", other)
	if err != nil || added {
		t.Fatalf("second BindKey: added=%v, err=%v; want no second include", added, err)
	}
	hosts, err := service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	if len(hosts) != 3 || !hosts[0].Managed || hosts[0].Pattern != "github.com" {
		t.Fatalf("hosts = %+v, want the managed block first", hosts)
	}
}

func TestSSHUnbindLeavesTheUserConfigAlone(t *testing.T) {
	service, provider := newSSHTestService(t)
	configPath := writeSSHConfig(t, provider.dir, "# mine\n")
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := service.BindKey(context.Background(), "github.com", key); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	before := string(readFile(t, configPath))
	if err := service.UnbindKey(context.Background(), "github.com"); err != nil {
		t.Fatalf("UnbindKey: %v", err)
	}
	if after := string(readFile(t, configPath)); after != before {
		t.Fatalf("the user's config changed on unbind: %q -> %q", before, after)
	}
	hosts, err := service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	for _, host := range hosts {
		if host.Managed {
			t.Fatalf("the binding is still listed: %+v", host)
		}
	}
}

func TestSSHIncludeAlreadyPresentIsLeftAlone(t *testing.T) {
	service, provider := newSSHTestService(t)
	content := "Include ~/.ssh/config.d/*\nHost github.com\n  User git\n"
	configPath := writeSSHConfig(t, provider.dir, content)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	added, err := service.BindKey(context.Background(), "github.com", key)
	if err != nil || added {
		t.Fatalf("BindKey: added=%v, err=%v", added, err)
	}
	if got := string(readFile(t, configPath)); got != content {
		t.Fatalf("the config changed though the include was there: %q", got)
	}
	if backups, _ := filepath.Glob(configPath + ".syskit-backup-*"); len(backups) != 0 {
		t.Fatalf("a backup was written though nothing changed: %v", backups)
	}
}

func TestSSHBindRefusesAnUnsafeHost(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, host := range []string{"", "-oProxyCommand=x", "a b", `a"b`} {
		if _, err := service.BindKey(context.Background(), host, key); !errors.Is(err, domain.ErrSSHHostInvalid) {
			t.Errorf("host %q: err = %v, want it refused", host, err)
		}
	}
}

func TestSSHBindRefusesAWildcardPattern(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, host := range []string{"*", "lab?", "!lab"} {
		if _, err := service.BindKey(context.Background(), host, key); !errors.Is(err, domain.ErrSSHHostWildcard) {
			t.Errorf("host %q: err = %v, want the wildcard refused", host, err)
		}
	}
}

func TestSSHDeleteRefusesABoundKey(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeSSHConfig(t, provider.dir, "")
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := service.BindKey(context.Background(), "github.com", key); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if err := service.DeleteKey(context.Background(), key); !errors.Is(err, domain.ErrSSHKeyInUse) {
		t.Fatalf("DeleteKey while bound: err = %v, want the binding refused", err)
	}
	if _, err := os.Stat(key.PrivatePath); err != nil {
		t.Fatalf("the key was deleted though it is bound: %v", err)
	}
	if err := service.UnbindKey(context.Background(), "github.com"); err != nil {
		t.Fatalf("UnbindKey: %v", err)
	}
	if err := service.DeleteKey(context.Background(), key); err != nil {
		t.Fatalf("DeleteKey after unbind: %v", err)
	}
	if _, err := os.Stat(key.PrivatePath); !os.IsNotExist(err) {
		t.Fatalf("the key is still there: %v", err)
	}
	if backups, _ := filepath.Glob(key.PrivatePath + ".syskit-backup-*"); len(backups) != 1 {
		t.Fatalf("backups = %v, want one beside the key", backups)
	}
}

func TestSSHSaveHostWritesAndRenamesTheBlock(t *testing.T) {
	service, provider := newSSHTestService(t)
	configPath := writeSSHConfig(t, provider.dir, "")
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "lab"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := service.SaveHost(context.Background(), domain.SSHHost{
		Pattern: "lab", HostName: "10.0.0.5", User: "root", Port: "2222",
		IdentityFiles: []string{key.PrivatePath},
	}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	hosts, err := service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	var saved *domain.SSHHost
	for i := range hosts {
		if hosts[i].Pattern == "lab" {
			saved = &hosts[i]
		}
	}
	if saved == nil || !saved.Managed || saved.HostName != "10.0.0.5" || saved.User != "root" ||
		saved.Port != "2222" || len(saved.IdentityFiles) != 1 || saved.IdentityFiles[0] != key.PrivatePath {
		t.Fatalf("the saved block = %+v", saved)
	}
	if config := string(readFile(t, configPath)); !strings.Contains(config, SSHIncludeLine) {
		t.Fatalf("the include line is missing: %q", config)
	}

	if err := service.SaveHost(context.Background(), domain.SSHHost{
		Pattern: "lab2", HostName: "10.0.0.6", Port: "22",
	}, "lab"); err != nil {
		t.Fatalf("SaveHost rename: %v", err)
	}
	hosts, err = service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	for _, host := range hosts {
		if host.Pattern == "lab" {
			t.Fatalf("the old pattern is still listed: %+v", hosts)
		}
		if host.Pattern == "lab2" && (host.HostName != "10.0.0.6" || len(host.IdentityFiles) != 0) {
			t.Fatalf("the renamed block = %+v", host)
		}
	}

	if err := service.SaveHost(context.Background(), domain.SSHHost{Pattern: "lab2"}, ""); !errors.Is(err, domain.ErrSSHHostExists) {
		t.Fatalf("duplicate pattern: err = %v, want it refused", err)
	}
	if err := service.SaveHost(context.Background(), domain.SSHHost{Pattern: "bad", Port: "70000"}, ""); !errors.Is(err, domain.ErrSSHHostInvalid) {
		t.Fatalf("bad port: err = %v, want it refused", err)
	}
	if err := service.DeleteHost(context.Background(), "lab2"); err != nil {
		t.Fatalf("DeleteHost: %v", err)
	}
	hosts, err = service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	for _, host := range hosts {
		if host.Pattern == "lab2" {
			t.Fatalf("the deleted block is still listed: %+v", hosts)
		}
	}
}

func TestSSHUnbindKeepsABlockThatSetsMore(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "lab"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := service.SaveHost(context.Background(), domain.SSHHost{Pattern: "lab", HostName: "10.0.0.5"}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	if _, err := service.BindKey(context.Background(), "lab", key); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if err := service.UnbindKey(context.Background(), "lab"); err != nil {
		t.Fatalf("UnbindKey: %v", err)
	}
	hosts, err := service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	found := false
	for _, host := range hosts {
		if host.Pattern == "lab" {
			found = true
			if host.HostName != "10.0.0.5" || len(host.IdentityFiles) != 0 {
				t.Fatalf("the block kept the wrong fields: %+v", host)
			}
		}
	}
	if !found {
		t.Fatalf("the block that sets HostName was removed: %+v", hosts)
	}

	if _, err := service.BindKey(context.Background(), "plain", key); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if err := service.UnbindKey(context.Background(), "plain"); err != nil {
		t.Fatalf("UnbindKey: %v", err)
	}
	hosts, err = service.Hosts(context.Background())
	if err != nil {
		t.Fatalf("Hosts: %v", err)
	}
	for _, host := range hosts {
		if host.Pattern == "plain" {
			t.Fatalf("a binding-only block survived its unbind: %+v", hosts)
		}
	}
}

func TestSSHEditKeepsTheKeyItReplaced(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github", Comment: "old@dev"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	before := readFile(t, key.PrivatePath)
	comment := "new@dev"
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Comment: &comment}); err != nil {
		t.Fatalf("EditKey: %v", err)
	}
	backups, err := filepath.Glob(key.PrivatePath + ".syskit-backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	if !bytes.Equal(readFile(t, backups[0]), before) {
		t.Fatal("the backup is not the key that was replaced")
	}
	keys, err := service.Keys(context.Background())
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	for _, listed := range keys {
		if sshBackupMark(listed.Name) {
			t.Fatalf("the backup is listed as a key: %+v", listed)
		}
	}
}

// A key the user's own config names is never renamed or deleted: that file
// is read-only here, so the reference would dangle.
func TestSSHKeyTheUserConfigNamesIsProtected(t *testing.T) {
	service, provider := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "own"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	writeSSHConfig(t, provider.dir, "Host lab\n  IdentityFile "+key.PrivatePath+"\n")

	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Name: "renamed"}); !errors.Is(err, domain.ErrSSHKeyReferenced) {
		t.Fatalf("rename: err = %v, want the reference refused", err)
	}
	if err := service.DeleteKey(context.Background(), key); !errors.Is(err, domain.ErrSSHKeyReferenced) {
		t.Fatalf("delete: err = %v, want the reference refused", err)
	}
	// Changing the comment in place is fine: the name stays.
	comment := "new@dev"
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Comment: &comment}); err != nil {
		t.Fatalf("in-place edit: %v", err)
	}
}

func TestSSHIdentityMatchesRelativeSpellings(t *testing.T) {
	sshDir := filepath.Join("home", ".ssh")
	home := "home"
	if !sshIdentityMatches("id_rsa", sshDir, home, filepath.Join(sshDir, "id_rsa")) {
		t.Error("a name beside the config was not matched")
	}
	if !sshIdentityMatches("id_rsa", sshDir, home, filepath.Join(home, "id_rsa")) {
		t.Error("a name under home was not matched")
	}
	if sshIdentityMatches("id_rsa", sshDir, home, filepath.Join("elsewhere", "id_rsa")) {
		t.Error("a name in an unrelated directory was matched")
	}
}

func TestSSHReferencesSeeTheTildeSpelling(t *testing.T) {
	service, provider := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "own"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if !strings.HasPrefix(key.PrivatePath, home) {
		t.Skip("the test ssh directory is not under home")
	}
	tilde := "~/." + strings.TrimPrefix(strings.TrimPrefix(key.PrivatePath, home), "/")
	writeSSHConfig(t, provider.dir, "Host lab\n  IdentityFile "+tilde+"\n")
	if err := service.DeleteKey(context.Background(), key); !errors.Is(err, domain.ErrSSHKeyReferenced) {
		t.Fatalf("delete: err = %v, want the tilde reference refused", err)
	}
}

func TestSSHKeysLeaveDeletedBackupsOut(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "gone"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := service.DeleteKey(context.Background(), key); err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	backups, err := filepath.Glob(key.PrivatePath + ".syskit-backup-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v, %v; want one", backups, err)
	}
	keys, err := service.Keys(context.Background())
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	for _, listed := range keys {
		if sshBackupMark(listed.Name) {
			t.Fatalf("the backup is listed as a key: %+v", listed)
		}
	}
}

func TestSSHEditChangesTheComment(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github", Comment: "old@dev"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	comment := "new@dev"
	edited, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Comment: &comment})
	if err != nil {
		t.Fatalf("EditKey: %v", err)
	}
	if edited.Comment != comment {
		t.Fatalf("comment = %q, want %q", edited.Comment, comment)
	}
	_, pubComment, _, _, err := ssh.ParseAuthorizedKey(readFile(t, key.PublicPath))
	if err != nil || pubComment != comment {
		t.Fatalf("the .pub comment = %q, %v", pubComment, err)
	}
}

func TestSSHEditChangesThePassphrase(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "locked", Passphrase: "old pass"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{OldPassphrase: "wrong"}); !errors.Is(err, domain.ErrSSHPassphrase) {
		t.Fatalf("wrong passphrase: err = %v, want it refused", err)
	}
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{OldPassphrase: "old pass", NewPassphrase: "new pass"}); err != nil {
		t.Fatalf("EditKey: %v", err)
	}
	data := readFile(t, key.PrivatePath)
	if _, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte("new pass")); err != nil {
		t.Fatalf("the new passphrase does not open the key: %v", err)
	}
	if _, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte("old pass")); err == nil {
		t.Fatal("the old passphrase still opens the key")
	}

	// Changing the comment alone keeps the passphrase that opened the key.
	comment := "kept@dev"
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{
		Comment: &comment, OldPassphrase: "new pass",
	}); err != nil {
		t.Fatalf("EditKey for the comment: %v", err)
	}
	data = readFile(t, key.PrivatePath)
	if _, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte("new pass")); err != nil {
		t.Fatalf("the passphrase was dropped by a comment change: %v", err)
	}
}

func TestSSHEditRemovesThePassphraseWhenAsked(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "locked", Passphrase: "old pass"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{
		OldPassphrase: "old pass", RemovePassphrase: true,
	}); err != nil {
		t.Fatalf("EditKey: %v", err)
	}
	if _, err := ssh.ParsePrivateKey(readFile(t, key.PrivatePath)); err != nil {
		t.Fatalf("the passphrase was not removed: %v", err)
	}
}

func TestSSHEditRenamesAndRepointsTheBinding(t *testing.T) {
	service, provider := newSSHTestService(t)
	writeSSHConfig(t, provider.dir, "")
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if _, err := service.BindKey(context.Background(), "github.com", key); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	edited, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Name: "github_work"})
	if err != nil {
		t.Fatalf("EditKey: %v", err)
	}
	if edited.Name != "github_work_ed25519" {
		t.Fatalf("name = %q, want the renamed key", edited.Name)
	}
	if _, err := os.Stat(key.PrivatePath); !os.IsNotExist(err) {
		t.Fatalf("the old key file is still there: %v", err)
	}
	managed, err := service.ManagedConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if text := string(readFile(t, managed)); !strings.Contains(text, edited.PrivatePath) {
		t.Fatalf("the binding still names the old path: %q", text)
	}
}

func TestSSHEditKeepsTheAlgorithmSuffixOnce(t *testing.T) {
	service, _ := newSSHTestService(t)
	key, err := service.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	// The dialog shows the file's name: saving it unchanged is no rename.
	same, err := service.EditKey(context.Background(), key, domain.SSHKeyChanges{Name: key.Name})
	if err != nil {
		t.Fatalf("EditKey with the same name: %v", err)
	}
	if same.PrivatePath != key.PrivatePath || same.Name != key.Name {
		t.Fatalf("the key moved though its name did not change: %+v", same)
	}
	// A name that already says the algorithm does not gain a second suffix.
	edited, err := service.EditKey(context.Background(), same, domain.SSHKeyChanges{Name: "other_ed25519"})
	if err != nil {
		t.Fatalf("EditKey with a suffixed name: %v", err)
	}
	if edited.Name != "other_ed25519" {
		t.Fatalf("name = %q, want other_ed25519", edited.Name)
	}
}
