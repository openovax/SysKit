package desktopui

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/openovax/syskit/internal/desktop"
)

// Launch is what the command line asked the window to open on. Every field
// is optional: a launch with none opens the saved page, as clicking the
// icon does.
//
// The flags exist because opening on a page with a question already asked
// is a thing people want from a script or a launcher ("show me who holds
// this log file open"), and because it makes each page reachable without
// driving the pointer.
type Launch struct {
	Page     desktop.Tab
	HasPage  bool
	FilePath string
	PID      string
}

// ParseLaunch reads the window's flags. Unknown flags and out-of-range
// values are errors: a launcher that silently ignores what it was asked
// looks like a bug in the window.
func ParseLaunch(args []string, output io.Writer) (Launch, error) {
	flags := flag.NewFlagSet("syskit-gui", flag.ContinueOnError)
	if output != nil {
		flags.SetOutput(output)
	}
	page := flags.String("page", "", "page to open: "+strings.Join(desktop.TabIDs, ", "))
	file := flags.String("file", "", "open the Files page on this path, and look for its owners")
	pid := flags.String("pid", "", "open the Files page on this process's handles")
	if err := flags.Parse(args); err != nil {
		return Launch{}, err
	}
	if flags.NArg() > 0 {
		return Launch{}, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}

	launch := Launch{FilePath: strings.TrimSpace(*file), PID: strings.TrimSpace(*pid)}
	if *page != "" {
		tab, ok := desktop.TabFromID(strings.ToLower(strings.TrimSpace(*page)))
		if !ok {
			return Launch{}, fmt.Errorf("unknown page %q: choose one of %s", *page, strings.Join(desktop.TabIDs, ", "))
		}
		launch.Page, launch.HasPage = tab, true
	}
	if launch.FilePath != "" {
		launch.Page, launch.HasPage = desktop.TabFiles, true
	}
	if launch.PID != "" {
		if _, err := parsePIDText(launch.PID); err != nil {
			return Launch{}, err
		}
		launch.Page, launch.HasPage = desktop.TabFiles, true
	}
	return launch, nil
}

// Apply puts a launch into the view: the page, and the question its page
// should ask. It does not collect; the caller refreshes once the window
// exists, so that the scan has somewhere to publish its result.
func (a *App) Apply(launch Launch) {
	if launch.HasPage {
		a.Model.SetTab(launch.Page)
	}
	if launch.FilePath != "" {
		a.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: launch.FilePath})
		// The field binds to the view's copy, not the model's, so it has to
		// be filled too: a text input keeps the text it shows from frame to
		// frame and does not follow a string set elsewhere.
		a.filePath = launch.FilePath
		a.fileMode = 0
	}
	if launch.PID != "" {
		a.Model.SetHandlePID(launch.PID)
		a.handlePID = launch.PID
		// The merged page has a question switch; asking about a PID means
		// the handle question, so the field that matches it is shown.
		a.fileMode = fileModeHandle
	}
}

// parsePIDText reads a process ID given on the command line, with the rule
// the rest of the app applies: a positive int32.
func parsePIDText(text string) (int32, error) {
	value, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("invalid PID %q: must be a positive integer", text)
	}
	return int32(value), nil
}
