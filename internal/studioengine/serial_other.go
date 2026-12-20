//go:build !linux

package studioengine

import "os/exec"

func bindSerialProcessLifetime(*exec.Cmd) {}
func serialProcessLifetimeBound() bool    { return false }
