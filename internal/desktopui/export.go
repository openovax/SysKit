package desktopui

import (
	"os"

	"github.com/egoist/mygo"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktop"
	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/export"
)

// exportCurrentNow writes the page shown as CSV. It is what the person
// sees, not the whole collection: the search left those rows on screen.
func (a *App) exportCurrentNow() {
	switch a.Model.Tab() {
	case desktop.TabProcesses:
		// The periodic list carries the fields the table shows, and the CSV
		// has a command line column: one full read here keeps the file whole,
		// and the search the person typed still decides its rows. The read
		// runs beside the frames, so a slow scan does not freeze the window.
		services := a.services()
		if services == nil {
			return
		}
		window := a.Window
		go func() {
			result, err := services.Processes.ListProcesses(a.ctx)
			apply := func() {
				a.viewMu.Lock()
				defer a.viewMu.Unlock()
				if err != nil {
					a.report(a.strings.Chrome.ExportFailed, err)
					return
				}
				rows := a.Model.ProcessRowsFrom(result.Data)
				items := make([]domain.Process, len(rows))
				for i, row := range rows {
					items[i] = row.Process
				}
				exportCSV(a, "processes.csv", export.Processes(), items)
			}
			if window == nil {
				apply()
				return
			}
			window.Update(apply)
		}()
	case desktop.TabPorts:
		rows := a.Model.PortRows()
		items := make([]domain.Port, len(rows))
		for i, row := range rows {
			items[i] = row.Port
		}
		exportCSV(a, "ports.csv", export.Ports(), items)
	case desktop.TabNetwork:
		rows := a.Model.ConnectionRows()
		items := make([]domain.Connection, len(rows))
		for i, row := range rows {
			items[i] = row.Connection
		}
		exportCSV(a, "connections.csv", export.Connections(), items)
	case desktop.TabFiles:
		// The merged page exports what it is showing: file owners, or the
		// handles of one process.
		if a.fileMode == fileModeHandle {
			rows := a.Model.HandleRows()
			items := make([]domain.Handle, len(rows))
			for i, row := range rows {
				items[i] = row.Handle
			}
			exportCSV(a, "handles.csv", export.Handles(), items)
			return
		}
		rows := a.Model.FileRows()
		items := make([]domain.FileOwner, len(rows))
		for i, row := range rows {
			items[i] = row.Owner
		}
		exportCSV(a, "files.csv", export.Files(), items)
	default:
		// The overview is counts, not rows: a one-record CSV would be a
		// worse version of what the page already shows. The button is not
		// built on that page, so this is a guard rather than a path.
	}
}

// exportCSV asks where to write and writes the rows there. The dialog
// blocks, so the work happens on its own goroutine and the window stays
// responsive while the person chooses a file.
func exportCSV[T any](a *App, fileName string, spec export.Spec[T], rows []T) {
	window := a.Window
	// The dialog runs on its own goroutine while the person chooses a file,
	// and a language switch is a write to the same strings: read them here,
	// on the thread that draws, and carry them in.
	strings := a.strings.Chrome
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      window,
			Title:       strings.ExportCSVDialog,
			DefaultPath: fileName,
		})
		if err != nil {
			a.report(strings.ExportFailed, err)
			return
		}
		if path == "" {
			return // the dialog was cancelled
		}
		file, err := os.Create(path)
		if err != nil {
			a.report(strings.ExportFailed, err)
			return
		}
		writeErr := export.WriteCSV(file, spec, rows)
		closeErr := file.Close()
		if writeErr != nil {
			a.report(strings.ExportFailed, writeErr)
			return
		}
		if closeErr != nil {
			a.report(strings.ExportFailed, closeErr)
		}
	}()
}

// SaveSettings writes the settings, exported for the app's quit handler.
func (a *App) SaveSettings(base config.Config) { a.saveSettings(base) }

// saveSettings writes the settings the app is in. A setting that cannot be
// saved is reported, because a preference that silently does not persist
// is worse than one that is refused.
func (a *App) saveSettings(base config.Config) {
	if a.Store.Path == "" {
		return
	}
	if err := a.Store.Save(a.Settings(base)); err != nil {
		a.report(a.strings.Chrome.SettingsNotSaved, err)
	}
}

// report shows a problem as a dialog: the person asked for the work, and
// a log line they will never see is not an answer.
func (a *App) report(title string, err error) {
	if err == nil {
		return
	}
	mygo.Dialog.Error(title, err.Error())
}
