package desktopui

import (
	"strings"
	"testing"

	"github.com/openovax/syskit/internal/desktop"
)

func TestParseLaunchWithNoFlagsOpensTheSavedState(t *testing.T) {
	launch, err := ParseLaunch(nil, nil)
	if err != nil {
		t.Fatalf("ParseLaunch: %v", err)
	}
	if launch.HasPage {
		t.Errorf("page %v chosen without being asked for", launch.Page)
	}
	if launch.FilePath != "" || launch.PID != "" {
		t.Errorf("launch %+v asks a question nobody asked", launch)
	}
}

func TestParseLaunchReadsAPageByItsSidebarID(t *testing.T) {
	for _, id := range desktop.TabIDs {
		launch, err := ParseLaunch([]string{"--page", id}, nil)
		if err != nil {
			t.Fatalf("ParseLaunch --page %s: %v", id, err)
		}
		want, _ := desktop.TabFromID(id)
		if !launch.HasPage || launch.Page != want {
			t.Errorf("--page %s opened %v (has %v), want %v", id, launch.Page, launch.HasPage, want)
		}
	}
	// The page name is matched as typed, whatever its case.
	launch, err := ParseLaunch([]string{"--page", "PORTS"}, nil)
	if err != nil {
		t.Fatalf("ParseLaunch: %v", err)
	}
	if launch.Page != desktop.TabPorts {
		t.Errorf("--page PORTS opened %v, want ports", launch.Page)
	}
}

func TestParseLaunchAFileOpensTheFilesPageWithItsQuestion(t *testing.T) {
	launch, err := ParseLaunch([]string{"--file", " /var/log/system.log "}, nil)
	if err != nil {
		t.Fatalf("ParseLaunch: %v", err)
	}
	if launch.Page != desktop.TabFiles || !launch.HasPage {
		t.Errorf("opened %v (has %v), want the files page", launch.Page, launch.HasPage)
	}
	if launch.FilePath != "/var/log/system.log" {
		t.Errorf("path %q, want it trimmed of its padding", launch.FilePath)
	}
}

func TestParseLaunchAPIDOpensTheHandlesPage(t *testing.T) {
	launch, err := ParseLaunch([]string{"--pid", "1234"}, nil)
	if err != nil {
		t.Fatalf("ParseLaunch: %v", err)
	}
	// The handle question lives on the merged files page now.
	if launch.Page != desktop.TabFiles || launch.PID != "1234" {
		t.Errorf("launch %+v, want the files page on PID 1234", launch)
	}
}

func TestParseLaunchRejectsWhatItCannotHonour(t *testing.T) {
	tests := map[string][]string{
		"unknown page":     {"--page", "nonsense"},
		"zero PID":         {"--pid", "0"},
		"negative PID":     {"--pid", "-4"},
		"PID not a number": {"--pid", "nginx"},
		"unknown flag":     {"--nonsense"},
		"stray argument":   {"extra"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseLaunch(args, nil); err == nil {
				t.Fatalf("%v accepted", args)
			}
		})
	}
	// A rejected page names the alternatives, so a launcher can be fixed
	// without reading the source.
	_, err := ParseLaunch([]string{"--page", "nonsense"}, nil)
	if err == nil || !strings.Contains(err.Error(), "processes") {
		t.Errorf("error %v does not list the pages", err)
	}
}

func TestApplyPutsTheLaunchIntoTheModel(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Apply(Launch{Page: desktop.TabFiles, HasPage: true, PID: "42"})
	if tab := h.app.Model.Tab(); tab != desktop.TabFiles {
		t.Errorf("tab %v, want files", tab)
	}
	if h.app.fileMode != fileModeHandle {
		t.Errorf("mode %d, want the handle question", h.app.fileMode)
	}
	if pid := h.app.Model.HandlePID(); pid != "42" {
		t.Errorf("PID %q, want 42", pid)
	}
}

func TestALaunchedFilePageCollectsItsQuestion(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Apply(Launch{Page: desktop.TabFiles, HasPage: true, FilePath: "/var/log/system.log"})
	h.app.Refresh()
	h.settle(t)

	if _, path, calls := h.system.fileScan(); calls != 1 || path != "/var/log/system.log" {
		t.Fatalf("%d scans of %q, want one scan of the launched path", calls, path)
	}
	// The field holds the launched path, and the answer is below it. The
	// field's own text is not part of the plain texts a frame reports (it
	// is an editing widget), so the check is on the state it feeds.
	if got := h.app.Model.FileQuery().Path; got != "/var/log/system.log" {
		t.Errorf("the file question is %q, want the launched path", got)
	}
	if !h.hasText("postgres") {
		t.Errorf("the file's owners are not on screen: %v", h.texts())
	}
}

func TestALaunchedHandlesPageCollectsItsPID(t *testing.T) {
	h := newHarness(t, nil)
	h.app.Apply(Launch{Page: desktop.TabFiles, HasPage: true, PID: "10"})
	h.app.Refresh()
	h.settle(t)

	if pid, calls := h.system.handleScan(); calls != 1 || pid != 10 {
		t.Fatalf("%d scans of PID %d, want one scan of PID 10", calls, pid)
	}
	if !h.hasText("/tmp/log") {
		t.Errorf("the process's handles are not on screen: %v", h.texts())
	}
}
