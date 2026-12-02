//go:build !windows

// Package childproc keeps the helper processes this app starts from opening
// console windows: the app itself has none to lend them.
package childproc

import "os/exec"

// Hide is a no-op where a child process has no window of its own.
func Hide(*exec.Cmd) {}
