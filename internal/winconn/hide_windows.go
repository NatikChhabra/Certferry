//go:build windows

package winconn

import (
	"os/exec"
	"syscall"
)

// hide keeps PowerShell from opening a console window.
func hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
