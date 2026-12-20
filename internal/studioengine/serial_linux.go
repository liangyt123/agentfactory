//go:build linux

package studioengine

import (
	"os/exec"
	"syscall"
)

func bindSerialProcessLifetime(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

func serialProcessLifetimeBound() bool { return true }
