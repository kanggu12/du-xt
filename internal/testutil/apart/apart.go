//go:build linux

// Package apart runs a test again in a process of its own: one that may mount
// filesystems nobody else sees, or one of a user who owns nothing.
package apart

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// again is set in the process that a test was run again in.
const again = "DUXT_TEST_APART"

// Mounter returns true where the test may mount what it likes: nobody else sees it, and it
// goes with the process. Everywhere else it runs the test there, and returns false.
func Mounter(t *testing.T) bool {
	t.Helper()
	if os.Getenv(again) != "" {
		return true
	}
	// Unshared and not cloned: Go then keeps the mounts from spreading to where the test
	// was started.
	attr := &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS}
	// Without root, a user namespace gives the right to mount in it. The root of a container
	// has no more rights than that.
	if os.Geteuid() != 0 || !mayMount() {
		attr.Cloneflags = syscall.CLONE_NEWUSER
		attr.UidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}
		attr.GidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}
	}
	run(t, attr)
	return false
}

// mayMount reports whether this process has the right to mount, by its number in the list that
// the kernel has of its rights.
func mayMount() bool {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return false
	}
	_, rest, _ := strings.Cut(string(b), "CapEff:")
	line, _, _ := strings.Cut(rest, "\n")
	rights, _ := strconv.ParseUint(strings.TrimSpace(line), 16, 64)
	const sysAdmin = 21
	return rights&(1<<sysAdmin) != 0
}

// Stranger returns true where the test is not root, and runs it as the user "nobody" where
// it is.
func Stranger(t *testing.T) bool {
	t.Helper()
	if os.Geteuid() != 0 {
		return true
	}
	run(t, &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}})
	return false
}

// run runs the test in another process and takes its result over.
func run(t *testing.T, attr *syscall.SysProcAttr) {
	t.Helper()
	// The test's program can be in a folder that is closed to another user.
	dir, err := os.MkdirTemp("", "apart")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	tmp, program := filepath.Join(dir, "tmp"), filepath.Join(dir, "program.test")
	if err := errors.Join(os.Chmod(dir, 0o755), os.Mkdir(tmp, 0o777), os.Chmod(tmp, 0o777), copyOwn(program)); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(program, "-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1")
	c.SysProcAttr, c.Dir = attr, dir
	c.Env = append(os.Environ(), again+"=1", "TMPDIR="+tmp)
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		// Some systems keep namespaces from ordinary programs, and from containers.
		t.Skipf("no process for this test: %v", err)
	}
	err = c.Wait()
	switch text := out.String(); {
	case strings.Contains(text, "--- SKIP: "+t.Name()):
		t.Skipf("skipped in its own process:\n%s", text)
	case err != nil:
		t.Errorf("in its own process: %v\n%s", err, text)
	// A pattern that matches no test passes as well.
	case !strings.Contains(text, "--- PASS: "+t.Name()):
		t.Errorf("it did not run in its own process:\n%s", text)
	}
}

// copyOwn copies the program that is running.
func copyOwn(to string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
