package desktopui

import (
	"github.com/egoist/mygo"

	"github.com/openovax/syskit/internal/desktop"
)

// browseForPath asks the system for a path, for the Files page.
//
// Typing a path is the exception: what people do is point at a file. The
// dialog is the system's own, so it offers recent places, favorites and the
// sidebar a person already knows.
//
// The dialog blocks until it is answered, so it runs on its own goroutine
// and the answer is applied on the UI thread: a blocking call on the main
// thread would freeze the window behind the sheet.
func (a *App) browseForPath() {
	window := a.Window
	title := a.strings.Files.BrowseTitle
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: window,
			Title:  title,
		})
		if err != nil {
			a.report(title, err)
			return
		}
		if len(paths) == 0 {
			return // the dialog was cancelled
		}
		// One path is what the page asks about: the owner of the first
		// choice, and the field shows what was chosen so that it can be
		// asked again or copied.
		chosen := paths[0]
		if a.Window == nil {
			return
		}
		a.Window.Update(func() {
			a.filePath = chosen
			a.Model.SetFileQuery(desktop.FileQuery{Mode: desktop.FileQueryOwners, Path: chosen})
			a.Refresh()
		})
	}()
}
