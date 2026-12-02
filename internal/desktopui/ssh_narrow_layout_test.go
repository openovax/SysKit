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

// A window narrower than the app's default folds the sidebar and leaves
// less room for the tables: the rows have to stay inside it, with the
// columns the wide form shows folded into the Host cell.
func TestSSHPageFitsANarrowWindow(t *testing.T) {
	const width, height = 880, 700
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
	if err := os.WriteFile(filepath.Join(provider.dir, "config"), []byte("Host github.com\n  HostName github.com\n  User git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keys, err := sshService.Keys(ctx)
	if err != nil || len(keys) != 1 {
		t.Fatalf("Keys = %+v, %v", keys, err)
	}
	if _, err := sshService.BindKey(ctx, "github.com", keys[0]); err != nil {
		t.Fatalf("BindKey: %v", err)
	}
	if err := sshService.SaveHost(ctx, domain.SSHHost{Pattern: "lab", HostName: "10.0.0.5"}, ""); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}
	if _, err := h.app.tunnels.Save(domain.SSHTunnel{
		Name: "web", Kind: domain.TunnelKindLocal, BindHost: "127.0.0.1", BindPort: "18080",
		TargetHost: "localhost", TargetPort: "80", Host: "example.com",
	}); err != nil {
		t.Fatal(err)
	}

	h.tester = ui.NewTester(h.app.View, width, height)
	h.app.Model.SetTab(desktop.TabSSH)
	h.tester.Frame()
	waitSSHLoaded(t, h)
	h.tester.Frame()

	inside := func(where, label string) {
		rect, ok := h.tester.Find(label)
		if !ok {
			t.Fatalf("%s: %q is not on screen: %v", where, label, h.texts())
		}
		if rect.W <= 0 || rect.H <= 0 {
			t.Fatalf("%s: %q is clipped to %v", where, label, rect)
		}
		if rect.X < 0 || rect.X+rect.W > width {
			t.Fatalf("%s: %q ends at %.0f, outside the %d wide window", where, label, rect.X+rect.W, width)
		}
	}
	inside("keys", "Generate key")
	inside("keys", "Edit")
	inside("keys", "Copy public key")

	h.clickSSHView(t, "Hosts")
	waitSSHHostsLoaded(t, h)
	h.tester.Frame()
	for _, label := range []string{"New host", "Bind key", "Passwordless login", "Verify", "Edit", "Delete"} {
		inside("hosts", label)
	}

	h.clickSSHView(t, "Tunnels")
	for _, label := range []string{"New tunnel", "Type", "Status", "Start", "Edit", "Delete", "Log", "Test"} {
		inside("tunnels", label)
	}
}
