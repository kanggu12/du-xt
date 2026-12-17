//go:build !linux

package hsm

import "os/exec"

// apart does nothing: folders are read on Linux only.
func apart(*exec.Cmd) {}
