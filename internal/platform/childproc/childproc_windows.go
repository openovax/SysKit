//go:build windows

// Package childproc keeps the helper processes this app starts from opening
// console windows: the app itself has none to lend them.
package childproc

import (
	"os/exec"
	"syscall"
)

// Hide starts cmd without a console window.
func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
