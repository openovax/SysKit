package desktopui

import (
	"time"

	"github.com/openovax/syskit/internal/desktop"
)

// What each page is, in one place.
//
// A page answers "which section do I show" once, with its section as a view
// of the model: the heading's state, the count, the refresh, the export and
// the skeleton all read it. A page that shows one of two sections, as the
// Files page does, is the reason: a second switch per consumer drifts, and
// one of them ends up reporting a section that is not on screen.

// sectionView is one section's state, as a page reads it.
type sectionView struct {
	Rows        int
	State       desktop.LoadState
	Err         string
	CollectedAt time.Time
	Complete    bool
	Warnings    []string
	Loaded      bool
}

// section returns the section the page shown displays.
//
// The merged Files page answers with the section behind the question it is
// asking, so its heading and its count describe the table the person sees.
//
// The answer is memoized for the frame: several parts of the page ask for
// it, and building it filters and sorts every row. View clears the cache,
// so a frame reads one ordering while every part of it agrees.
func (a *App) section() sectionView {
	if a.sectionCached {
		return a.sectionCache
	}
	a.sectionCache = a.computeSection()
	a.sectionCached = true
	return a.sectionCache
}

func (a *App) computeSection() sectionView {
	switch a.Model.Tab() {
	case desktop.TabOverview:
		s := a.Model.Overview()
		return sectionView{
			Rows: s.Data.Processes, State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Loaded: s.Loaded,
		}
	case desktop.TabProcesses:
		s := a.Model.Processes()
		count := 0
		if a.viewAsTree {
			// The heading counts the processes the tree holds: the lifted
			// launchd or init is not one of its rows. The tree cache answers
			// without walking the rows again.
			count = len(a.processTree().ByKey)
		} else {
			count = len(a.Model.ProcessRows())
		}
		return sectionView{Rows: count, State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Loaded: s.Loaded,
		}
	case desktop.TabPorts:
		s := a.Model.Ports()
		return sectionView{
			Rows: len(a.Model.PortRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Loaded: s.Loaded,
		}
	case desktop.TabNetwork:
		s := a.Model.Connections()
		return sectionView{
			Rows: len(a.Model.ConnectionRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Loaded: s.Loaded,
		}
	case desktop.TabFiles:
		if a.fileMode == fileModeHandle {
			s := a.Model.Handles()
			return sectionView{
				Rows: len(a.Model.HandleRows()), State: s.State, Err: s.Err,
				CollectedAt: s.CollectedAt, Complete: s.Complete,
				Warnings: s.Warnings, Loaded: s.Loaded,
			}
		}
		s := a.Model.Files()
		return sectionView{
			Rows: len(a.Model.FileRows()), State: s.State, Err: s.Err,
			CollectedAt: s.CollectedAt, Complete: s.Complete,
			Warnings: s.Warnings, Loaded: s.Loaded,
		}
	case desktop.TabHosts:
		return sectionView{
			Rows: len(a.hostsDrafts), State: a.hostsState, Err: a.hostsErr,
			CollectedAt: a.hostsAt, Complete: true, Loaded: a.hostsLoaded,
		}
	case desktop.TabSSH:
		return sectionView{
			Rows: len(a.sshKeys), State: a.sshState, Err: a.sshErr,
			CollectedAt: a.sshAt, Complete: true, Loaded: a.sshLoaded,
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

// pageCount is how many rows the page shows.
func (a *App) pageCount() int { return a.section().Rows }
