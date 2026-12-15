//go:build linux

package compare

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestTheSecondInterruptEndsDuxt holds duxt where a scan cannot: reading its patterns
// from a pipe that nobody writes. The first Ctrl-C asks it to end in order, and the
// second ends it at once.
func TestTheSecondInterruptEndsDuxt(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	dir := t.TempDir()
	pipe := filepath.Join(dir, "patterns")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	// Open at both ends, so that duxt opens it and then waits.
	f, err := os.OpenFile(pipe, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out bytes.Buffer
	c := exec.Command(bin, "-X", pipe, dir)
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- c.Wait() }()
	// Once it waits for the patterns, it has taken the signal over.
	time.Sleep(500 * time.Millisecond)
	c.Process.Signal(os.Interrupt)
	select {
	case err := <-ended:
		t.Fatalf("the first interrupt ended it: %v %s", err, out.String())
	case <-time.After(300 * time.Millisecond):
	}
	c.Process.Signal(os.Interrupt)
	select {
	case <-ended:
		if s, ok := c.ProcessState.Sys().(syscall.WaitStatus); !ok || !s.Signaled() || s.Signal() != syscall.SIGINT {
			t.Errorf("ended with %v", c.ProcessState)
		}
	case <-time.After(5 * time.Second):
		c.Process.Kill()
		t.Error("the second interrupt did not end it")
	}
}
