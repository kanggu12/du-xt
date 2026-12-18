package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTheDemoToTryRunsInATerminal opens the demo that --demo opens in a terminal of its own, as
// the demo image does: the folders come, the now screen looks for as long as it says and shows
// what grows, and q ends it all.
func TestTheDemoToTryRunsInATerminal(t *testing.T) {
	const own = "DUXT_TEST_DEMO"
	if os.Getenv(own) != "" {
		// This is the one in the terminal.
		_, err := Run(context.Background(), NewLiveDemo(), "/srv", Options{})
		fmt.Println("ended", err)
		os.Exit(0)
	}
	near, far := terminalPair(t)
	screen := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	screen.Env = append(os.Environ(), own+"=1", "TERM=xterm-256color", "LANG=C.UTF-8")
	screen.Stdin, screen.Stdout, screen.Stderr = far, far, far
	screen.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := screen.Start(); err != nil {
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
	defer func() {
		screen.Process.Kill()
		screen.Wait()
		near.Close()
	}()
	until := func(what string) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); out.count(what) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q after 20 seconds: %q", what, out.all.String())
			}
		}
	}
	until("backup/")
	fmt.Fprint(near, "n")
	// A look takes its seconds before the files that grew are known.
	until("incoming.tmp")
	fmt.Fprint(near, "q")
	until("ended <nil>")
	if err := screen.Wait(); err != nil {
		t.Errorf("%v: %q", err, out.all.String())
	}
	if all := out.all.String(); !strings.Contains(all, "/srv") {
		t.Errorf("no /srv: %q", all)
	}
}
