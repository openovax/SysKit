package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

// crashGuard writes a panic to the log before the process ends.
//
// A desktop app that vanishes leaves nothing to report: the terminal that
// started it is not there when it is launched from the Finder, and macOS's own
// reports only cover native crashes. This puts the stack where a person can
// find it and say what happened.
func crashGuard() {
	if r := recover(); r != nil {
		path := writeCrashReport(r, debug.Stack())
		fmt.Fprintf(os.Stderr, "syskit-gui: %v\n%s\n", r, path)
		panic(r)
	}
}

// writeCrashReport appends one report and returns its path.
func writeCrashReport(recovered any, stack []byte) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "(no log written: " + err.Error() + ")"
	}
	dir = filepath.Join(dir, "syskit")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "(no log written: " + err.Error() + ")"
	}
	path := filepath.Join(dir, "crash.log")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return "(no log written: " + err.Error() + ")"
	}
	defer file.Close()

	fmt.Fprintf(file, "=== %s ===\npanic: %v\n\n%s\n",
		time.Now().Format(time.RFC3339), recovered, stack)
	return path
}
