package main

import (
	"log"
	"os"
	"strconv"

	"github.com/openovax/syskit/internal/config"
	"github.com/openovax/syskit/internal/desktopui"
)

// The window lifecycle, checked on a real desktop.
//
// MyGo destroys a window when it closes, and every window it builds logs a
// first-responder warning from AppKit: the surface view is made first
// responder before it is installed as the content view, so the system sees
// a view in no window and says "this would eventually crash when the view
// is freed". A person closing the window and reopening it from the tray is
// the shape that produces those freed views. The close button therefore
// hides and shows the one window, and the check below does the same: it
// fails if the window is rebuilt rather than shown, so that a regression
// is visible without a person having to click.
//
// It runs when SYSKIT_LIFECYCLE names a count: the app hides and shows the
// window that many times, then quits. Nothing else about a normal launch
// changes.

// lifecycleCycles is how many hide-show rounds the check runs, or zero for
// a normal launch.
func lifecycleCycles() int {
	value := os.Getenv("SYSKIT_LIFECYCLE")
	if value == "" {
		return 0
	}
	count, err := strconv.Atoi(value)
	if err != nil || count <= 0 {
		return 0
	}
	return count
}

// runLifecycle closes and reopens the window the given number of times.
//
// Each round is the close the close button sends and the reopen the tray
// item sends, in that order. The window is asked whether it is still the
// same window after every round: the close button hides it rather than
// closing it, and a window that was destroyed instead is the one whose
// teardown frees a view the system still believes is a first responder.
// That is the fault this check exists to catch, so a rebuilt window fails
// the check.
func runLifecycle(window *structWindow, view *desktopui.App, settings config.Config, cycles int) {
	win := window.current()
	if win == nil {
		log.Printf("syskit: lifecycle: no window to cycle")
		os.Exit(1)
	}
	for i := 0; i < cycles; i++ {
		win.Close()
		if win.IsDestroyed() {
			log.Printf("syskit: lifecycle: round %d: the close button destroyed the window", i)
			os.Exit(1)
		}
		if win.IsVisible() {
			log.Printf("syskit: lifecycle: round %d: the window is still visible after closing", i)
			os.Exit(1)
		}
		window.show(view, settings)
		if !win.IsVisible() {
			log.Printf("syskit: lifecycle: round %d: the window did not come back", i)
			os.Exit(1)
		}
		if window.current() != win {
			log.Printf("syskit: lifecycle: round %d: the window was rebuilt, not shown", i)
			os.Exit(1)
		}
		win.Update(view.Refresh)
	}
	log.Printf("syskit: lifecycle: %d close-reopen rounds kept one window", cycles)
	os.Exit(0)
}
