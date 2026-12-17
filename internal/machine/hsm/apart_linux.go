package hsm

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// stopLeft stops what a program that ended left behind in its session, which can hold on to
// its output. Linux gives the numbers of processes in turn, so the one of a program that just
// ended is no other's yet, and while its group has members it is no other's at all.
func stopLeft(cmd *exec.Cmd) {
	// A program that did not start has nothing.
	if cmd.Process == nil {
		return
	}
	// Nothing is left when there is no such group any more.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

// apart runs a program in a session of its own. Stopping it stops what it started as well,
// as the ssh of a pipe, and it has no terminal to wait at for a password.
func apart(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		// The session leader's number is that of its group as well.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
