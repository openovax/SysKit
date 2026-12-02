package desktopui

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// sshTestProvider points the page at a temporary ssh directory.
type sshTestProvider struct{ dir string }

func (p *sshTestProvider) SSHDir() (string, error) { return p.dir, nil }

func (p *sshTestProvider) KeyPermissions(string) (domain.PermState, string) {
	return domain.PermOK, ""
}

func (p *sshTestProvider) SecurePrivateKey(path string) error { return os.Chmod(path, 0o600) }

func (p *sshTestProvider) AgentFingerprints(context.Context) ([]string, bool) {
	return nil, true
}

// sshPageHarness shows the SSH page over a temporary ssh directory.
func sshPageHarness(t *testing.T) (*harness, *sshTestProvider, *service.SSHService) {
	t.Helper()
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	provider := &sshTestProvider{dir: filepath.Join(t.TempDir(), ".ssh")}
	sshService := service.NewSSHService(provider)
	h.app.Controller.Services().SSH = sshService
	h.app.Model.SetTab(desktop.TabSSH)
	h.tester.Frame()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		loaded := h.app.sshLoaded
		err := h.app.sshErr
		h.app.viewMu.Unlock()
		if loaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the keys never loaded: %s", err)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
	h.tester.Frame()
	return h, provider, sshService
}

// A key this tool generated is listed with its source, fingerprint and the
// generated-here mark; an empty directory says so instead of showing a
// blank table.
func TestSSHPageListsAGeneratedKey(t *testing.T) {
	provider := &sshTestProvider{dir: filepath.Join(t.TempDir(), ".ssh")}
	sshService := service.NewSSHService(provider)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{
		Name: "github_work", Comment: "wuchunfu@dev",
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.Controller.Services().SSH = sshService
	h.app.Model.SetTab(desktop.TabSSH)
	h.tester.Frame()
	waitSSHLoaded(t, h)
	h.tester.Frame()

	if !h.hasText("github_work_ed25519") {
		t.Fatalf("the key is not listed: %v", h.texts())
	}
	if !h.hasText(h.app.strings.SSH.Managed) {
		t.Errorf("the managed key is not marked as generated here: %v", h.texts())
	}
	if !h.hasText(key.Fingerprint) {
		t.Errorf("the fingerprint is missing: %v", h.texts())
	}
}

func TestSSHPageSaysWhenThereAreNoKeys(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	if !h.hasText(h.app.strings.SSH.Empty) {
		t.Fatalf("an empty directory does not say so: %v", h.texts())
	}
}

// The generate dialog writes a key and shows its public half to copy.
func TestSSHPageGeneratesThroughTheDialog(t *testing.T) {
	h, provider, _ := sshPageHarness(t)
	h.click(t, h.app.strings.SSH.Generate)
	h.tester.Frame()
	h.app.sshGenName = "gitlab_work"
	h.app.sshGenComment = "dev@laptop"
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Create)

	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		generated, notice := h.app.sshGenerated, lastNotice(h.app)
		h.app.viewMu.Unlock()
		if generated != nil {
			break
		}
		if notice != "" {
			t.Fatalf("the generation failed: %s", notice)
		}
		if time.Now().After(deadline) {
			t.Fatal("the key was never generated")
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
	h.tester.Frame()

	path := filepath.Join(provider.dir, service.SSHManagedDir, "gitlab_work_ed25519")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the key file is missing: %v", err)
	}
	if !h.hasText(h.app.strings.SSH.GeneratedTitle) {
		t.Fatalf("the generated key dialog does not show: %v", h.texts())
	}
	found := false
	for _, text := range h.texts() {
		if strings.HasPrefix(text, "ssh-ed25519 ") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("the public key is not shown: %v", h.texts())
	}
}

// waitSSHLoaded waits for the page's first load to land.
func waitSSHLoaded(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		loaded := h.app.sshLoaded
		err := h.app.sshErr
		h.app.viewMu.Unlock()
		if loaded {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the keys never loaded: %s", err)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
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

// waitSSHHostsLoaded waits for the hosts view's first load to land.
func waitSSHHostsLoaded(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		loaded := h.app.sshHostsLoaded
		err := h.app.sshHostsErr
		view, tried := h.app.sshView, h.app.sshHostsTried
		h.app.viewMu.Unlock()
		if loaded {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the hosts never loaded: err=%q view=%d tried=%v", err, view, tried)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// waitSSHKeys waits for a reload of the keys to land.
func waitSSHKeys(t *testing.T, h *harness, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		got := len(h.app.sshKeys)
		h.app.viewMu.Unlock()
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d keys, want %d", got, want)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// The hosts view lists the hosts the config names.
func TestSSHPageListsHostBlocks(t *testing.T) {
	h, provider, _ := sshPageHarness(t)
	if err := os.MkdirAll(provider.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := "Host github.com\n  HostName github.com\n  User git\n"
	if err := os.WriteFile(filepath.Join(provider.dir, "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	if !h.hasText("github.com") || !h.hasText("git") {
		t.Fatalf("the host block is not listed: %v", h.texts())
	}
}

// Binding a host writes the managed file and adds the include line once.
func TestSSHPageBindsAKeyToAHost(t *testing.T) {
	h, provider, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := os.MkdirAll(provider.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(provider.dir, "config"), []byte("Host github.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	h.tester.Frame()
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Bind)
	h.tester.Frame()
	if h.app.sshBindKey != key.Name {
		t.Fatalf("the dialog starts on %q, want the first key %q", h.app.sshBindKey, key.Name)
	}
	h.app.sshBind(key)
	deadline := time.Now().Add(2 * time.Second)
	for {
		managed, err := sshService.ManagedConfigPath()
		if err != nil {
			t.Fatal(err)
		}
		if data, readErr := os.ReadFile(managed); readErr == nil && strings.Contains(string(data), key.PrivatePath) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the binding never reached the managed config")
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
	config := string(readFile(t, filepath.Join(provider.dir, "config")))
	if !strings.Contains(config, service.SSHIncludeLine) {
		t.Fatalf("the include line is missing: %q", config)
	}
}

// Binding a key to a host the tool manages, as the Hosts view's own flow
// does: the block keeps its fields and gains the identity.
func TestSSHPageBindsToAManagedHost(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	ctx := context.Background()
	key, err := sshService.Generate(ctx, domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := sshService.SaveHost(ctx, domain.SSHHost{
		Pattern: "10.10.4.123", HostName: "10.10.4.123", User: "root", Port: "22",
	}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	h.tester.Frame()
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Bind)
	h.tester.Frame()
	if h.app.sshBindKey != key.Name {
		t.Fatalf("the dialog starts on %q, want %q", h.app.sshBindKey, key.Name)
	}
	h.app.sshBind(key)

	managed, err := sshService.ManagedConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if strings.Contains(string(readFile(t, managed)), "IdentityFile "+key.PrivatePath) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the binding never reached the managed block: %q", readFile(t, managed))
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// Two keys can share a file name, one in ~/.ssh and one in ~/.ssh/syskit.
// The dialog labels must tell them apart, and each label must find its own
// key.
func TestSSHPageLabelsLookalikeKeysByDirectory(t *testing.T) {
	h, provider, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "dup"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	userPath := filepath.Join(provider.dir, "dup_ed25519")
	if err := os.WriteFile(userPath, readFile(t, key.PrivatePath), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath+".pub", readFile(t, key.PublicPath), 0o644); err != nil {
		t.Fatal(err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 2)

	labels := h.app.sshKeyLabels()
	if labels[key.PrivatePath] == labels[userPath] {
		t.Fatalf("both keys are labelled %q", labels[key.PrivatePath])
	}
	for path, label := range labels {
		found, ok := h.app.sshKeyByLabel(label)
		if !ok || found.PrivatePath != path {
			t.Fatalf("label %q found %+v, want %s", label, found, path)
		}
	}
}

// Editing a host keeps an identity the key list does not hold: opening the
// dialog must not silently drop it.
func TestSSHHostEditKeepsAnIdentityOutsideTheKeyList(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	ctx := context.Background()
	if err := sshService.SaveHost(ctx, domain.SSHHost{
		Pattern: "weird", HostName: "127.0.0.1", IdentityFiles: []string{"/keys/outside"},
	}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Edit)
	h.tester.Frame()
	if h.app.sshHostKey != "/keys/outside" {
		t.Fatalf("the dialog holds %q, want the block's identity", h.app.sshHostKey)
	}
	h.click(t, h.app.strings.SSH.Save)
	managed, err := sshService.ManagedConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if strings.Contains(string(readFile(t, managed)), "IdentityFile /keys/outside") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("saving dropped the identity: %q", readFile(t, managed))
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// Editing a key rewrites its comment through the dialog.
func TestSSHPageEditsAComment(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "github", Comment: "old@dev"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Edit)
	h.tester.Frame()
	h.app.sshEditComment = "new@dev"
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Save)
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data := readFile(t, key.PublicPath); strings.Contains(string(data), "new@dev") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the comment was not rewritten: %q", readFile(t, key.PublicPath))
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// A refusal while the edit dialog is open is said in the dialog: the page's
// notice line sits behind the modal, where nobody can read it.
func TestSSHPageShowsAnEditErrorInsideTheDialog(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	if _, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "locked", Passphrase: "old pass"}); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Edit)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Save)
	h.tester.Frame()
	h.tester.Frame()
	if !h.app.sshEditOpen {
		t.Fatal("the dialog closed on a refusal")
	}
	if !h.hasText(h.app.strings.SSH.PassphraseNeeded) {
		t.Fatalf("the refusal is not shown in the dialog: %v", h.texts())
	}
}

// The edit dialog opens on the key's file name, so a save that changes
// nothing is no rename.
func TestSSHEditDialogPrefillsTheKeyName(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "github"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Edit)
	h.tester.Frame()
	if got := h.app.sshEditName; got != key.Name {
		t.Fatalf("the dialog shows %q, want the key's name %q", got, key.Name)
	}
	h.click(t, h.app.strings.Kill.Cancel)
}

// A Host made in the dialog is listed as a managed block, with the
// passwordless action its row carries.
func TestSSHPageAddsAManagedHost(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.NewHost)
	h.tester.Frame()
	h.app.sshHostPattern = "lab"
	h.app.sshHostName = "10.0.0.5"
	h.app.sshHostUser = "root"
	h.app.sshHostPort = "2222"
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Save)

	deadline := time.Now().Add(2 * time.Second)
	for {
		h.app.viewMu.Lock()
		hosts := append([]domain.SSHHost(nil), h.app.sshHosts...)
		h.app.viewMu.Unlock()
		for _, host := range hosts {
			if host.Pattern == "lab" && host.Managed && host.HostName == "10.0.0.5" && host.Port == "2222" {
				h.tester.Frame()
				if !h.hasText("lab") {
					t.Fatalf("the new host is not listed: %v", h.texts())
				}
				if !h.hasText(h.app.strings.SSH.Passwordless) {
					t.Fatalf("the new host has no passwordless action: %v", h.texts())
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the host was not added: %+v (err=%q dialog=%v hostsErr=%q)",
				hosts, lastNotice(h.app), h.app.sshHostEdit != nil, h.app.sshHostsErr)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
}

// A diagnosis that meets an unknown server key says so; it does not offer
// to install anything, because that is not what was asked.
func TestSSHDiagnosisDoesNotOfferToInstallAnUnknownKey(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	h.app.openSSHRemote(domain.SSHHost{Pattern: "new.example", User: "root", Port: "22"}, sshRemoteDiagnose)
	h.app.sshRemoteFingerprint = "SHA256:unknown"
	h.tester.Frame()
	if !h.hasText(h.app.strings.SSH.DiagnoseHostKeyUnknown) {
		t.Fatalf("the unknown key is not explained: %v", h.texts())
	}
	if _, ok := h.tester.Find(h.app.strings.SSH.RemoteTrust); ok {
		t.Fatal("the diagnosis offers to install a key")
	}
}

// A Host a tunnel preset connects through cannot be renamed or deleted: the
// preset would lose what it names.
func TestSSHHostUsedByATunnelIsProtected(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	ctx := context.Background()
	if err := sshService.SaveHost(ctx, domain.SSHHost{Pattern: "lab", HostName: "127.0.0.1"}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	// Host names are compared without case, as ssh compares them.
	preset, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: domain.TunnelKindLocal, BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "LAB",
	})
	if err != nil {
		t.Fatalf("Save tunnel: %v", err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Hosts)
	h.tester.Frame()
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Edit)
	h.tester.Frame()
	h.app.sshHostPattern = "lab2"
	h.app.sshHostSave()
	if got := lastNotice(h.app); got != h.app.strings.SSH.HostUsedByTunnel {
		t.Fatalf("rename error = %q, want the tunnel's use named", got)
	}
	h.app.closeSSHHostEdit()

	if len(h.app.sshHosts) != 1 {
		t.Fatalf("hosts = %+v", h.app.sshHosts)
	}
	host := h.app.sshHosts[0]
	h.app.sshHostDelete = &host
	h.app.sshHostDeleteNow()
	if got := lastNotice(h.app); got != h.app.strings.SSH.HostUsedByTunnel {
		t.Fatalf("delete notice = %q, want the tunnel's use named", got)
	}

	if err := h.app.tunnels.Delete(preset.ID); err != nil {
		t.Fatalf("Delete tunnel: %v", err)
	}
	h.app.sshHostDelete = &host
	h.app.sshHostDeleteNow()
	managed, err := sshService.ManagedConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(readFile(t, managed)), "Host lab") {
		t.Fatalf("the host survived its delete: %q", readFile(t, managed))
	}
}

// An identity is pinned to a listed key by path, and by name only when it
// is unique: guessing could check the wrong key.
func TestSSHIdentityFindsTheKeyItNames(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "exact"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)

	if label, ok := h.app.sshKeyLabelForIdentity(key.PrivatePath); !ok || label != key.Name {
		t.Fatalf("exact path: %q, %v; want %q", label, ok, key.Name)
	}
	tilde := "~/.ssh/syskit/" + key.Name
	if label, ok := h.app.sshKeyLabelForIdentity(tilde); !ok || label != key.Name {
		t.Fatalf("named path: %q, %v; want %q", label, ok, key.Name)
	}
	if _, ok := h.app.sshKeyLabelForIdentity("/keys/elsewhere/id_other"); ok {
		t.Fatal("an identity the page does not list was pinned to a key")
	}
	if _, ok := h.app.sshKeyLabelForHost(domain.SSHHost{IdentityFiles: []string{"/keys/elsewhere/id_other"}}); ok {
		t.Fatal("an unlisted identity was pinned to a listed key")
	}
}

// The diagnosis starts on the key the host's block names, so starting it
// checks the key ssh actually uses.
func TestSSHDiagnosisStartsOnTheBoundKey(t *testing.T) {
	h, _, sshService := sshPageHarness(t)
	key, err := sshService.Generate(context.Background(), domain.SSHKeySpec{Name: "ver"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	h.click(t, h.app.strings.SSH.Reload)
	waitSSHKeys(t, h, 1)
	host := domain.SSHHost{Pattern: "lab", HostName: "127.0.0.1", IdentityFiles: []string{key.PrivatePath}}
	h.app.openSSHRemote(host, sshRemoteDiagnose)
	if h.app.sshRemoteKey != key.Name {
		t.Fatalf("the dialog starts on %q, want the block's key %q", h.app.sshRemoteKey, key.Name)
	}
}

// The key-only recheck only passes when the key actually logged in: an
// unrecorded host key is not a pass.
func TestVerifyFailureOnlyPassesAKeyLogin(t *testing.T) {
	if err := verifyFailure(domain.SSHProbe{State: domain.SSHHostKeyKnown}, nil); err != nil {
		t.Fatalf("a key login was read as a failure: %v", err)
	}
	if err := verifyFailure(domain.SSHProbe{State: domain.SSHHostKeyUnknown}, nil); !errors.Is(err, errVerifyHostKeyUnrecorded) {
		t.Fatalf("an unrecorded key was read as a pass: %v", err)
	}
	if err := verifyFailure(domain.SSHProbe{State: domain.SSHHostKeyKnown, AuthError: "denied"}, nil); err == nil || err.Error() != "denied" {
		t.Fatalf("the auth error was not carried: %v", err)
	}
	changed := domain.ErrSSHHostKeyChanged
	if err := verifyFailure(domain.SSHProbe{}, changed); !errors.Is(err, changed) {
		t.Fatalf("the probe error was not carried: %v", err)
	}
}

func TestTunnelTestAddressUsesLoopbackForWildcards(t *testing.T) {
	for _, tc := range []struct{ bind, want string }{
		{"", "127.0.0.1:8080"},
		{"0.0.0.0", "127.0.0.1:8080"},
		{"*", "127.0.0.1:8080"},
		{"::", "[::1]:8080"},
		{"10.0.0.5", "10.0.0.5:8080"},
	} {
		got := tunnelTestAddress(domain.SSHTunnel{BindHost: tc.bind, BindPort: "8080"})
		if got != tc.want {
			t.Errorf("bind %q dialled %q, want %q", tc.bind, got, tc.want)
		}
	}
}

// A tunnel that stops on its own is named in a message, once.
func TestATunnelExitIsReportedOnce(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	preset := domain.SSHTunnel{ID: "p1", Name: "web"}
	h.app.sshTunnelRunning = map[string]bool{"p1": true}
	status := domain.SSHTunnelStatus{ID: "p1", Running: false, AuthFailed: true}
	statuses := map[string]domain.SSHTunnelStatus{"p1": status}

	h.app.trackTunnelExits([]domain.SSHTunnel{preset}, statuses)
	got := lastNotice(h.app)
	if !strings.Contains(got, h.app.strings.SSH.TunnelAuthFailed) ||
		!strings.Contains(got, h.app.strings.SSH.TunnelAuthHint) {
		t.Fatalf("exit notice = %q, want the login refusal named", got)
	}

	h.app.lastMessage = ""
	h.app.trackTunnelExits([]domain.SSHTunnel{preset}, statuses)
	if got := lastNotice(h.app); got != "" {
		t.Fatalf("the same exit was reported twice: %q", got)
	}
}

// A tunnel stopped here was not a failure: no message, and the flags that
// made the two apart go with it.
func TestATunnelStoppedHereIsNotReported(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	preset := domain.SSHTunnel{ID: "p1", Name: "web"}
	h.app.sshTunnelRunning = map[string]bool{"p1": true}
	h.app.sshTunnelStopping = map[string]bool{"p1": true}
	h.app.trackTunnelExits([]domain.SSHTunnel{preset}, map[string]domain.SSHTunnelStatus{
		"p1": {ID: "p1", Running: false, Error: "signal: killed"},
	})
	if got := lastNotice(h.app); got != "" {
		t.Fatalf("an asked-for stop was reported as an exit: %q", got)
	}
	if h.app.sshTunnelStopping["p1"] || h.app.sshTunnelRunning["p1"] {
		t.Fatalf("the stop flags stayed: stopping=%v running=%v",
			h.app.sshTunnelStopping, h.app.sshTunnelRunning)
	}
}

// A stopped tunnel's test is still a button: it says to start the tunnel,
// rather than being a grey box nobody can press.
func TestSSHPageTestsAStoppedTunnelSaysToStartIt(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	if _, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: domain.TunnelKindLocal, BindHost: "127.0.0.1", BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Tunnels)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.TunnelTest)
	h.tester.Frame()
	if got := lastNotice(h.app); got != h.app.strings.SSH.TunnelTestNotRunning {
		t.Fatalf("notice = %q, want the start-first hint", got)
	}
}

// The log dialog's test dials a local listening port, and says why a
// remote tunnel cannot be dialled from here.
func TestSSHPageTestsATunnelPort(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	preset, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: domain.TunnelKindLocal, BindHost: "127.0.0.1", BindPort: port,
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	h.app.openSSHTunnelLog(preset.ID)
	h.app.testSSHTunnel(preset)
	deadline := time.Now().Add(3 * time.Second)
	for {
		h.app.viewMu.Lock()
		msg := lastNotice(h.app)
		h.app.viewMu.Unlock()
		if msg != "" {
			if msg != h.app.strings.SSH.TunnelTestOK {
				t.Fatalf("test said %q, want the port accepted", msg)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the port test never finished")
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}

	remote := preset
	remote.Kind = domain.TunnelKindRemote
	h.app.testSSHTunnel(remote)
	if got := lastNotice(h.app); got != h.app.strings.SSH.TunnelTestRemoteHint {
		t.Fatalf("remote test said %q, want its explanation", got)
	}
}

// The common-commands dialog names every scenario it shows.
func TestSSHPageShowsTheCommonCommands(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	h.click(t, h.app.strings.SSH.CommonCommands)
	h.tester.Frame()
	s := h.app.strings.SSH
	for _, want := range []string{
		s.CmdGenerate, s.CmdInstall, s.CmdLogin, s.CmdLocal,
		s.CmdRemote, s.CmdDynamic, s.CmdKeepAlive, s.CmdEffective,
	} {
		if !h.hasText(want) {
			t.Errorf("the common commands lack %q: %v", want, h.texts())
		}
	}
}

// A new tunnel starts on loopback with the ports most forwards use, so the
// dialog opens on values a Save can keep.
func TestSSHPageStartsANewTunnelFromDefaults(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	h.clickSSHView(t, h.app.strings.SSH.Tunnels)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.NewTunnel)
	h.tester.Frame()
	if h.app.sshTunnelBindHost != "127.0.0.1" || h.app.sshTunnelBindPort != "8080" ||
		h.app.sshTunnelTargetHost != "localhost" || h.app.sshTunnelTargetPort != "80" ||
		h.app.sshTunnelPort != "22" {
		t.Fatalf("new tunnel defaults = %q:%q -> %q:%q via :%q",
			h.app.sshTunnelBindHost, h.app.sshTunnelBindPort,
			h.app.sshTunnelTargetHost, h.app.sshTunnelTargetPort, h.app.sshTunnelPort)
	}
}

func TestTunnelLogTextCarriesTheErrorAndLines(t *testing.T) {
	preset := domain.SSHTunnel{
		Kind: "remote", BindHost: "127.0.0.1", BindPort: "9999",
		TargetHost: "localhost", TargetPort: "8888", Host: "example.com", User: "root",
	}
	status := domain.SSHTunnelStatus{Error: "exit status 255", Log: []string{"one", "two"}}
	text := sshTunnelLogText(preset, status, "No output yet.")
	for _, want := range []string{"ssh ", "root@example.com", "exit status 255", "one", "two"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the log text lacks %q: %q", want, text)
		}
	}
}

// The log dialog shows the whole command and output, so a failure can be
// read and copied rather than cut by the table's last-line column.
func TestSSHPageReadsATunnelsFullLog(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	preset, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: "local", BindHost: "127.0.0.1", BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Tunnels)
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.TunnelLog)
	h.tester.Frame()
	command, err := service.CommandLine(preset)
	if err != nil {
		t.Fatalf("CommandLine: %v", err)
	}
	joined := strings.Join(h.texts(), "\n")
	if !strings.Contains(joined, command) {
		t.Fatalf("the log dialog lacks the command: %v", h.texts())
	}
	if !strings.Contains(joined, h.app.strings.SSH.NoLog) {
		t.Fatalf("the log dialog lacks its empty state: %v", h.texts())
	}
}

// The tunnels view lists presets and stores one made in its dialog.
func TestSSHPageListsAndCreatesTunnels(t *testing.T) {
	h, _, _ := sshPageHarness(t)
	if _, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: "local", BindHost: "127.0.0.1", BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	h.clickSSHView(t, h.app.strings.SSH.Tunnels)
	h.tester.Frame()
	if !h.hasText("web") {
		t.Fatalf("the tunnel is not listed: %v", h.texts())
	}

	h.click(t, h.app.strings.SSH.NewTunnel)
	h.tester.Frame()
	h.app.sshTunnelName = "db"
	h.app.sshTunnelBindPort = "15432"
	h.app.sshTunnelTargetHost = "localhost"
	h.app.sshTunnelTargetPort = "5432"
	h.app.sshTunnelHost = "db.example.com"
	h.tester.Frame()
	h.click(t, h.app.strings.SSH.Save)

	deadline := time.Now().Add(2 * time.Second)
	for {
		presets := h.app.tunnels.Presets()
		if len(presets) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the tunnel was not stored: %+v", presets)
		}
		time.Sleep(2 * time.Millisecond)
		h.tester.Frame()
	}
	h.tester.Frame()
	if !h.hasText("db") {
		t.Fatalf("the new tunnel is not listed: %v", h.texts())
	}
}
