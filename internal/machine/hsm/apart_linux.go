package hsm

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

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
