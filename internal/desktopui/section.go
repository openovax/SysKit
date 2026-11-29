package desktopui

import (
	"time"

	"syskit/internal/desktop"
)

// What each page is, in one place.
//
// The view used to answer "which section does this page show" with its own
// switch in eleven places: the heading's state, the count, the refresh, the
// export, the skeleton. Every new page, and every page that shows one of two
// sections as the merged Files page does, had to be edited in all of them,
// and one of them was always missed — the merged page's heading reported the
// file section while the handle table was on screen, which read as "not
// loaded" above rows the person could see.
//
// A page now answers once: its section, as a view of the model. Everything
// that needs the state or the rows goes through it.

// sectionView is one section's state, as a page reads it.
type sectionView struct {
	Rows        int
	State       desktop.LoadState
	Err         string
	CollectedAt time.Time
	Complete    bool
	Warnings    []string
	Refreshing  bool
	Loaded      bool
}

// section returns the section the page shown displays.
//
// The merged Files page answers with the section behind the question it is
// asking, so its heading and its count describe the table the person sees.
func (a *App) section() sectionView {
	switch a.Model.Tab() {
	case desktop.TabOverview:
		s := a.Model.Overview()
		return sectionView{
			Rows: s.Data.Processes, State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
		}
	case desktop.TabProcesses:
		s := a.Model.Processes()
		return sectionView{
			Rows: len(a.Model.ProcessRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
		}
	case desktop.TabPorts:
		s := a.Model.Ports()
		return sectionView{
			Rows: len(a.Model.PortRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
		}
	case desktop.TabNetwork:
		s := a.Model.Connections()
		return sectionView{
			Rows: len(a.Model.ConnectionRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
		}
	case desktop.TabFiles:
		if a.fileMode == fileModeHandle {
			s := a.Model.Handles()
			return sectionView{
				Rows: len(a.Model.HandleRows()), State: s.State, Err: s.Err,
				CollectedAt: s.CollectedAt, Complete: s.Complete,
				Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
			}
		}
		s := a.Model.Files()
		return sectionView{
			Rows: len(a.Model.FileRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Refreshing: s.Refreshing, Loaded: s.Loaded,
		}
	default:
		// Settings inspects nothing.
		return sectionView{State: desktop.StateIdle}
	}
}

// pageStatus is the state of the page shown.
func (a *App) pageStatus() (desktop.LoadState, string, time.Time, bool, []string) {
	s := a.section()
	return s.State, s.Err, s.CollectedAt, s.Complete, s.Warnings
}

// pageRefreshing reports whether the page holds rows and is collecting again.
func (a *App) pageRefreshing() bool { return a.section().Refreshing }

// pageCount is how many rows the page shows.
func (a *App) pageCount() int { return a.section().Rows }
