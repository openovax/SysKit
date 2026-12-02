package desktopui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/service"
)

// The SSH page holds three tables whose columns are fixed: at the window
// size the app opens with, every control has to stay inside it. A column
// width that outgrows the window pushes the page's own buttons off the
// right edge, where a person cannot press them.
func TestSSHPageFitsTheDefaultWindow(t *testing.T) {
	const width, height = 1180, 760
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	provider := &sshTestProvider{dir: filepath.Join(t.TempDir(), ".ssh")}
	sshService := service.NewSSHService(provider)
	h.app.Controller.Services().SSH = sshService
	ctx := context.Background()
	if _, err := sshService.Generate(ctx, domain.SSHKeySpec{Name: "github", Comment: "me@dev"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(provider.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	config := "Host github.com\n  HostName github.com\n  User git\n"
	if err := os.WriteFile(filepath.Join(provider.dir, "config"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	keys, err := sshService.Keys(ctx)
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	if _, err := sshService.BindKey(ctx, "github.com", keys[0]); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if _, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: "local", BindHost: "127.0.0.1", BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	}); err != nil {
		t.Fatal(err)
	}

	h.tester = ui.NewTester(h.app.View, width, height)
	h.app.Model.SetTab(desktop.TabSSH)
	h.tester.Frame()
	waitSSHLoaded(t, h)
	h.tester.Frame()

	insideRadio := func(where, label string) {
		info, ok := h.tester.AccessByRole(ui.RoleRadio, label)
		if !ok {
			t.Fatalf("%s: no view switch %q: %v", where, label, h.texts())
		}
		rect := info.Bounds
		if rect.W <= 0 || rect.H <= 0 {
			t.Fatalf("%s: %q is clipped to %v", where, label, rect)
		}
		if rect.X < 0 || rect.X+rect.W > width {
			t.Fatalf("%s: %q ends at %.0f, outside the %d wide window", where, label, rect.X+rect.W, width)
		}
	}
	inside := func(where, label string) {
		rect, ok := h.tester.Find(label)
		if !ok {
			t.Fatalf("%s: %q is not on screen: %v", where, label, h.texts())
		}
		if rect.W <= 0 || rect.H <= 0 {
			t.Fatalf("%s: %q is clipped to %v, outside the %d wide window", where, label, rect, width)
		}
		if rect.X < 0 || rect.X+rect.W > width {
			t.Fatalf("%s: %q ends at %.0f, outside the %d wide window", where, label, rect.X+rect.W, width)
		}
	}

	inside("keys", "Generate key")
	insideRadio("keys", "Hosts")
	insideRadio("keys", "Tunnels")
	inside("keys", "Common commands")
	inside("keys", "Fingerprint")
	inside("keys", "Actions")
	inside("keys", "Edit")
	inside("keys", "Copy public key")

	h.clickSSHView(t, "Hosts")
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	for _, label := range []string{"New host", "Bind key", "Unbind", "Passwordless login", "Verify", "Edit", "Delete", "Actions"} {
		inside("hosts", label)
	}

	h.clickSSHView(t, "Tunnels")
	for _, label := range []string{"New tunnel", "Type", "Status", "Start", "Edit", "Delete", "Log", "Test", "Last output"} {
		inside("tunnels", label)
	}

	// The dialogs fit too: a field row wider than the window is one a
	// person cannot finish typing.
	h.app.openSSHEdit(keys[0])
	h.tester.Frame()
	inside("key-edit", h.app.strings.SSH.Save)
	inside("key-edit", h.app.strings.Kill.Cancel)
	h.app.closeSSHEdit()

	h.app.openSSHRemote(domain.SSHHost{Pattern: "github.com"}, sshRemoteInstall)
	h.tester.Frame()
	inside("remote", h.app.strings.SSH.RemoteConnect)
	inside("remote", h.app.strings.Kill.Cancel)
	h.app.closeSSHRemote()
	h.app.sshRemoteHost = nil

	h.app.openSSHTunnelNew()
	h.tester.Frame()
	inside("tunnel-edit", h.app.strings.SSH.Save)
	inside("tunnel-edit", h.app.strings.Kill.Cancel)
	h.app.closeSSHTunnelEdit()

	h.app.openSSHHostNew()
	h.tester.Frame()
	inside("host-edit", h.app.strings.SSH.Save)
	inside("host-edit", h.app.strings.Kill.Cancel)
	h.app.closeSSHHostEdit()

	h.app.openSSHCommands()
	h.tester.Frame()
	inside("commands", h.app.strings.Common.Close)
	h.app.closeSSHCommands()
}
