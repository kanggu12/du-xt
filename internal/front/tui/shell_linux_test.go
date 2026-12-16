package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestAShellIsToldFromAnInit starts programs that leave Ctrl-Z to others, as a shell does, that do
// something about it, as sudo does, and that know nothing of it, as the init of a container.
func TestAShellIsToldFromAnInit(t *testing.T) {
	for script, want := range map[string]bool{
		"trap '' TSTP; echo; read -r x": true,
		"trap : TSTP; echo; read -r x":  true,
		"echo; read -r x":               false,
	} {
		c := exec.Command("sh", "-c", script)
		in, err := c.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		out.Read(make([]byte, 1))
		if got := controls(c.Process.Pid); got != want {
			t.Errorf("%s: %v", script, got)
		}
		in.Close()
		c.Wait()
	}
}

// TestTheFamilyOfAProgramIsRead compares with what the system tells this program of itself.
func TestTheFamilyOfAProgramIsRead(t *testing.T) {
	above, group, session, ok := familyOf(os.Getpid())
	if sid, _ := unix.Getsid(0); !ok || above != os.Getppid() || group != unix.Getpgrp() || session != sid {
		t.Errorf("%d %d %d %v", above, group, session, ok)
	}
	if _, _, _, ok := familyOf(1 << 30); ok {
		t.Error("a program that is not there has a family")
	}
}

// What a terminal is sent when the screen takes it and gives it back.
const (
	taken = "\x1b[?1049h"
	given = "\x1b[?1049l"
)

// seen is what a terminal was sent.
type seen struct {
	mu  sync.Mutex
	all strings.Builder
}

// count says how often something was sent.
func (s *seen) count(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Count(s.all.String(), what)
}

// TestAShellSuspendsTheScreen starts the screen from a shell in a terminal of its own, and presses
// Ctrl-Z in it. Only fg brings it back, and it ends without taking the terminal again.
func TestAShellSuspendsTheScreen(t *testing.T) {
	const own = "DUXT_TEST_SCREEN"
	if os.Getenv(own) != "" {
		// This is the one that the shell started.
		_, err := Run(context.Background(), NewDemo(), "/srv", Options{})
		fmt.Println("ended", err)
		os.Exit(0)
	}
	near, far := terminalPair(t)
	shell := exec.Command("sh", "-i")
	shell.Env = append(os.Environ(), own+"=1", "TERM=xterm-256color", "PS1=$ ", "ENV=")
	shell.Stdin, shell.Stdout, shell.Stderr = far, far, far
	shell.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := shell.Start(); err != nil {
		t.Fatal(err)
	}
	far.Close()
	out := &seen{}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := near.Read(b)
			if err != nil {
				return
			}
			out.mu.Lock()
			out.all.Write(b[:n])
			out.mu.Unlock()
		}
	}()
	// The terminal ends with its shell, and takes what is left in it along.
	defer func() {
		shell.Process.Kill()
		shell.Wait()
		near.Close()
	}()

	until := func(what string, is func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("not %s after 20 seconds: %q", what, out.all.String())
			}
		}
	}
	// The screen is the only program that the shell starts.
	screen := 0
	state := func() string {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", screen))
		if err != nil {
			return "gone"
		}
		return strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))[0]
	}
	stopped := func() bool { return state() == "T" }

	fmt.Fprintf(near, "'%s' -test.run='^%s$'\n", os.Args[0], t.Name())
	until("started", func() bool { return out.count(taken) == 1 })
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%[1]d/children", shell.Process.Pid))
	if n, err := fmt.Sscan(string(b), &screen); n != 1 || screen <= 1 {
		t.Fatalf("no screen in %q, %v", b, err)
	}
	fmt.Fprint(near, "\x1a")
	until("suspended", stopped)
	if n := out.count(given); n != 1 {
		t.Errorf("the terminal was given back %d times", n)
	}
	fmt.Fprint(near, "fg\n")
	until("back", func() bool { return out.count(taken) == 2 })
	fmt.Fprint(near, "\x1a")
	until("suspended again", func() bool { return out.count(given) == 2 && stopped() })

	// In the background it stops again, and leaves the terminal to the shell.
	fmt.Fprint(near, "bg\n")
	time.Sleep(500 * time.Millisecond)
	until("stopped in the background", stopped)
	// What a shell does with what it had stopped when it ends.
	_, group, _, ok := familyOf(screen)
	if !ok || group != screen {
		t.Fatalf("the screen is in the group %d", group)
	}
	unix.Kill(-group, unix.SIGHUP)
	unix.Kill(-group, unix.SIGCONT)
	until("ended", func() bool { return out.count("ended <nil>") == 1 })
	if n := out.count(taken); n != 2 {
		t.Errorf("the terminal was taken %d times", n)
	}
}

// terminalPair opens a terminal of 100 columns and 30 rows: the end of the person, and that of the
// programs.
func terminalPair(t *testing.T) (near, far *os.File) {
	t.Helper()
	near, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	fd := int(near.Fd())
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100}); err != nil {
		t.Fatal(err)
	}
	far, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return near, far
}
