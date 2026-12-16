//go:build unix

package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"
)

// resumable reports whether a shell started the screen that can bring it back with fg. Such a one
// gives each command a group of its own. In a container, or as the command of a new window, the
// screen is in the group of its session: the system does not stop it there, and it would wait for
// its return forever. The init of a container can give it a group as well, and has no fg.
var resumable = func() bool {
	session, err := unix.Getsid(0)
	group := unix.Getpgrp()
	if err != nil || session == group {
		return false
	}
	// The first program above that is not in the group is the one that gave it. sudo and timeout
	// can be between.
	for pid := os.Getppid(); pid > 0; {
		above, in, inSession, ok := familyOf(pid)
		if !ok {
			// Without /proc the group has to do.
			return true
		}
		if in != group {
			return inSession == session && controls(pid)
		}
		pid = above
	}
	return true
}

// familyOf reads the program above another one, and its group and session.
func familyOf(pid int) (above, group, session int, ok bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	// The name of the program is in parentheses, and can have anything in it.
	i := bytes.LastIndexByte(b, ')')
	if err != nil || i < 0 {
		return 0, 0, 0, false
	}
	var state string
	_, err = fmt.Sscan(string(b[i+1:]), &state, &above, &group, &session)
	return above, group, session, err == nil
}

// controls reports whether a program does something about the signal that Ctrl-Z sends. Each shell
// that can stop a command and bring it back leaves it to the command, and sudo passes it on.
func controls(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return true
	}
	for line := range strings.Lines(string(b)) {
		name, value, _ := strings.Cut(line, ":")
		if name != "SigIgn" && name != "SigCgt" {
			continue
		}
		if signals, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64); err == nil && signals&(1<<(unix.SIGTSTP-1)) != 0 {
			return true
		}
	}
	return false
}

// suspension is what runs in place of the screen between Ctrl-Z and fg. The terminal is the
// shell's in that time. The library has one as well, which takes the terminal back whenever it
// wakes up. A shell wakes it also to end it, and for bg, and the terminal is not the screen's then.
type suspension struct {
	// left is told when the screen is to end and not to come back, with whether the scan it
	// showed was whole.
	left  chan<- bool
	whole bool
}

// SetStdin and the other two do nothing: the terminal is the one of the group.
func (*suspension) SetStdin(io.Reader)  {}
func (*suspension) SetStdout(io.Writer) {}
func (*suspension) SetStderr(io.Writer) {}

// Run stops the screen, with the others in its group as Ctrl-Z does, and returns after fg.
func (s *suspension) Run() error {
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, unix.SIGCONT, unix.SIGTERM, unix.SIGHUP)
	defer signal.Stop(signals)
	// In the background it stops as one does that writes to a terminal that is not its own. After
	// another Ctrl-Z sudo would give the terminal back to the shell at each fg.
	for stop := unix.SIGTSTP; ; stop = unix.SIGTTOU {
		_ = unix.Kill(0, stop)
		// The system does not stop a group whose shell has ended in the meantime, and nobody
		// wakes it then. So this waits for a second at most, beside the time it is stopped.
		ended := false
		select {
		case got := <-signals:
			ended = got != unix.SIGCONT
		case <-time.After(time.Second):
		}
		// The signal that says why it was woken can come a moment later.
		later := 10 * time.Millisecond
		if !front() {
			later *= 10
		}
		for wait := time.After(later); !ended; {
			select {
			case got := <-signals:
				ended = got != unix.SIGCONT
				continue
			case <-wait:
			}
			break
		}
		in, there := terminal()
		switch {
		case ended || !there:
			s.left <- s.whole
			// The program ends now, and the library is not to take the terminal.
			select {}
		case in:
			return nil
		}
		// Let go on in the background, where nobody sees it.
	}
}

// front reports whether the screen's group has the terminal.
func front() bool {
	in, _ := terminal()
	return in
}

// terminal reports whether the screen's group has the terminal, and whether there still is one.
func terminal() (front, there bool) {
	f, err := os.OpenFile("/dev/tty", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return false, false
	}
	defer f.Close()
	group, err := unix.IoctlGetInt(int(f.Fd()), unix.TIOCGPGRP)
	return err == nil && group == unix.Getpgrp(), err == nil
}

// suspend gives the terminal to the shell until fg.
func (m model) suspend() tea.Cmd {
	return tea.Exec(&suspension{left: m.left, whole: m.whole()}, nil)
}
