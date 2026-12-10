//go:build !windows

package winconn

import "os/exec"

func hide(*exec.Cmd) {}
