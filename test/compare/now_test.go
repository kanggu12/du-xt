//go:build linux

package compare

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/now"
)

// ownDisk is set in the copy of the test that runs in a mount namespace of its
// own, where it can mount a filesystem nothing else writes to.
const ownDisk = "DUXT_TEST_OWN_DISK"

// onOwnDisk runs the test again in a mount namespace of its own, and returns
// false; or, in that copy, mounts a tmpfs nothing else can see and returns true
// with its path. The tmpfs goes with the namespace.
func onOwnDisk(t *testing.T) (string, bool) {
	t.Helper()
	if os.Getenv(ownDisk) == "" {
		if os.Geteuid() != 0 {
			t.Skip("a filesystem of its own needs root")
		}
		unshare, err := exec.LookPath("unshare")
		if err != nil {
			t.Skip("no unshare")
		}
		// Root in a container is often not allowed to.
		if out, err := exec.Command(unshare, "--mount", "true").CombinedOutput(); err != nil {
			t.Skipf("no mount namespace of its own: %s", out)
		}
		c := exec.Command(unshare, "--mount", "--propagation", "private", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v", "-test.count=1")
		c.Env = append(os.Environ(), ownDisk+"=1")
		out, err := c.CombinedOutput()
		t.Logf("%s", out)
		switch {
		case err != nil:
			t.Fatal(err)
		case strings.Contains(string(out), "--- SKIP"):
			t.Skip("skipped in the namespace")
		}
		return "", false
	}
	dir := t.TempDir()
	if err := syscall.Mount("tmpfs", dir, "tmpfs", 0, "size=64m,mode=700"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Unmount(dir, 0) })
	return dir, true
}

// growing is a file held open and written to.
type growing struct{ *os.File }

// add writes n bytes and waits until the disk counts them.
func (g growing) add(t *testing.T, n int) {
	if _, err := g.Write(make([]byte, n)); err != nil {
		t.Error(err)
	}
	if err := g.Sync(); err != nil {
		t.Error(err)
	}
}

// openToWrite opens a file to add to it, and closes it when the test ends.
func openToWrite(t *testing.T, path string) growing {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return growing{f}
}

// watchWhile watches dir while act runs after the first look, and ends the watch
// when act returns.
func watchWhile(t *testing.T, dir string, o now.Options, act func()) *now.Result {
	ctx, end := context.WithCancel(context.Background())
	defer end()
	var p now.Progress
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer end()
		for !p.Watching.Load() {
			time.Sleep(time.Millisecond)
		}
		act()
	}()
	o.For = time.Minute
	r, err := now.Run(ctx, dir, o, &p)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// explained checks that the files found explain what the disk grew: exactly when
// every one is exact, and within their range when not.
func explained(t *testing.T, r *now.Result, exact bool) {
	t.Helper()
	a := r.Account()
	low, _ := a.Total().Min()
	high, _ := a.Total().Max()
	_, isExact := a.Total().Exact()
	var lines []string
	for _, f := range r.Files {
		lines = append(lines, fmt.Sprintf("%v %s", f.Grew, filepath.Base(f.Path)))
	}
	if a.Reported <= 0 || low > a.Reported || high < a.Reported || (exact && !isExact) {
		t.Errorf("the disk grew %d, the files %d to %d:\n%s", a.Reported, low, high, strings.Join(lines, "\n"))
	}
}

func TestDuxtNowExplainsWhatTheDiskGrew(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	// What is written to files held open is seen without fanotify too, and to
	// the byte.
	log := openToWrite(t, filepath.Join(dir, "log"))
	log.add(t, 40_000)
	held := openToWrite(t, filepath.Join(dir, "held"))
	held.add(t, 8_000)
	if err := os.Remove(held.Name()); err != nil {
		t.Fatal(err)
	}
	r := watchWhile(t, dir, now.Options{OpenOnly: true}, func() {
		log.add(t, 300_000)
		held.add(t, 200_000)
	})
	explained(t, r, true)
	if len(r.Held) != 1 || r.Gone != 0 {
		t.Errorf("held %+v, gone %d", r.Held, r.Gone)
	}

	// With fanotify, files written and closed in between are found as well.
	if err := os.WriteFile(filepath.Join(dir, "older"), make([]byte, 20_000), 0o600); err != nil {
		t.Fatal(err)
	}
	// An empty file frees nothing when it is deleted, so the disk still adds
	// up, and it is counted.
	if err := os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r = watchWhile(t, dir, now.Options{}, func() {
		if err := os.Remove(filepath.Join(dir, "empty")); err != nil {
			t.Error(err)
		}
		log.add(t, 100_000)
		held.add(t, 50_000)
		write := func(name string, n int) {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), make([]byte, n), 0o600); err != nil {
				t.Error(err)
			}
		}
		write("made", 150_000)
		for i := range 40 {
			write(fmt.Sprintf("many/%d", i), 5_000)
		}
		// Saved as editors do: written under another name, then moved.
		write("saved.tmp", 70_000)
		if err := os.Rename(filepath.Join(dir, "saved.tmp"), filepath.Join(dir, "saved")); err != nil {
			t.Error(err)
		}
		older := openToWrite(t, filepath.Join(dir, "older"))
		older.add(t, 30_000)
		older.Close()
	})
	if r.NoEvents != nil {
		t.Skipf("no fanotify on tmpfs here: %v", r.NoEvents)
	}
	// Only the older file is a range: it was not open at the start.
	explained(t, r, false)
	if n := len(r.Files); n != 45 || r.Gone != 1 {
		t.Errorf("%d files grew, want 45; %d deleted, want 1", n, r.Gone)
	}

	// A file written through an overlay, as in a container, is seen open on
	// the overlay and made in its upper folder on the disk, and is one file.
	for _, d := range []string{"lower", "upper", "work", "merged"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	merged := filepath.Join(dir, "merged")
	options := fmt.Sprintf("lowerdir=%s/lower,upperdir=%s/upper,workdir=%s/work", dir, dir, dir)
	if err := syscall.Mount("overlay", merged, "overlay", 0, options); err != nil {
		t.Skipf("no overlay: %v", err)
	}
	t.Cleanup(func() { syscall.Unmount(merged, 0) })
	inside := openToWrite(t, filepath.Join(merged, "inside"))
	inside.add(t, 10_000)
	r = watchWhile(t, dir, now.Options{}, func() {
		inside.add(t, 100_000)
		if err := os.WriteFile(filepath.Join(merged, "closed"), make([]byte, 50_000), 0o600); err != nil {
			t.Error(err)
		}
	})
	explained(t, r, true)
	if len(r.Files) != 2 {
		t.Errorf("%d files grew, want 2", len(r.Files))
	}
}

// TestDuxtNowFindsTheFilesOfAProgramWithMountsOfItsOwn watches a program that sees
// another folder at the path it writes to, as a service with a /tmp of its own does. The
// file is named by the path that leads to it here.
func TestDuxtNowFindsTheFilesOfAProgramWithMountsOfItsOwn(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	for _, d := range []string{"private", "tmp"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// It writes once it has its mount, and again for each line it reads.
	c := exec.Command("unshare", "--mount", "--propagation", "private", "sh", "-c",
		`mount --bind private tmp && exec 3>>tmp/log && while :; do head -c 100000 /dev/zero >&3; echo; read -r go || exit 0; done`)
	c.Dir = dir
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
	// The end of its input ends it.
	t.Cleanup(func() { in.Close(); c.Wait() })
	wrote := func() {
		if _, err := out.Read(make([]byte, 1)); err != nil {
			t.Error(err)
		}
	}
	wrote()
	for _, o := range []now.Options{{}, {OpenOnly: true}} {
		r := watchWhile(t, dir, o, func() {
			fmt.Fprintln(in)
			wrote()
		})
		explained(t, r, true)
		if len(r.Files) != 1 || r.Files[0].Path != filepath.Join(dir, "private/log") || r.Files[0].Contained {
			t.Errorf("%+v", r.Files)
		}
	}
}

// TestDuxtNowCountsTheProgramsOfOthers watches as a user without root's rights: the
// programs of root cannot be looked at, and the watch says so.
func TestDuxtNowCountsTheProgramsOfOthers(t *testing.T) {
	if !inside(t, stranger) {
		return
	}
	// This test was started by one of another user, or the machine has some.
	if _, err := os.ReadDir("/proc/1/fd"); err == nil {
		t.Skip("every program can be looked at here")
	}
	r := watchWhile(t, t.TempDir(), now.Options{}, func() {})
	if r.Refused == 0 {
		t.Error("no program was refused")
	}
}

// TestDuxtNowFollowsAnOpenFileThatIsRenamed renames a file that a program has open and the
// folder above it, without the events that would tell of it: the file is named where it is.
func TestDuxtNowFollowsAnOpenFileThatIsRenamed(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	if err := os.Mkdir(filepath.Join(dir, "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	log := openToWrite(t, filepath.Join(dir, "in/app.log"))
	log.add(t, 10_000)
	r := watchWhile(t, dir, now.Options{OpenOnly: true}, func() {
		log.add(t, 100_000)
		for _, p := range [][2]string{{"in/app.log", "in/app.log.1"}, {"in", "done"}} {
			if err := os.Rename(filepath.Join(dir, p[0]), filepath.Join(dir, p[1])); err != nil {
				t.Error(err)
			}
		}
	})
	explained(t, r, true)
	if len(r.Files) != 1 || r.Files[0].Path != filepath.Join(dir, "done/app.log.1") {
		t.Errorf("%+v", r.Files)
	}
}

// TestDuxtNowSeesTheWholeDiskFromAPartOfIt watches a folder of a disk that is mounted on
// its own, while a file is made elsewhere on the disk.
func TestDuxtNowSeesTheWholeDiskFromAPartOfIt(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	part := filepath.Join(t.TempDir(), "part")
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "shared"), 0o700), os.Mkdir(part, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mount(filepath.Join(dir, "shared"), part, "", syscall.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Unmount(part, 0) })
	r := watchWhile(t, part, now.Options{}, func() {
		if err := os.WriteFile(filepath.Join(dir, "elsewhere"), make([]byte, 100_000), 0o600); err != nil {
			t.Error(err)
		}
	})
	if r.NoEvents != nil {
		t.Skipf("no fanotify on tmpfs here: %v", r.NoEvents)
	}
	explained(t, r, true)
	if len(r.Files) != 1 || r.Files[0].Path != filepath.Join(dir, "elsewhere") || r.Disk.Mount != part {
		t.Errorf("%+v on %+v", r.Files, r.Disk)
	}
}

// TestDuxtNowCountsAFileWithAPathTooLongToTell writes to a file further down than a path can
// say. The kernel does not tell where it is, and it grows all the same.
func TestDuxtNowCountsAFileWithAPathTooLongToTell(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	name := strings.Repeat("d", 200)
	in, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	for range 24 {
		if err := in.Mkdir(name, 0o700); err != nil {
			t.Fatal(err)
		}
		next, err := in.OpenRoot(name)
		if err != nil {
			t.Fatal(err)
		}
		in.Close()
		in = next
	}
	defer in.Close()
	f, err := in.OpenFile("log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	log := growing{f}
	log.add(t, 10_000)
	r := watchWhile(t, dir, now.Options{OpenOnly: true}, func() { log.add(t, 200_000) })
	explained(t, r, true)
	if len(r.Files) != 1 || r.Files[0].Path != "" || len(r.Files[0].By) != 1 {
		t.Errorf("%+v", r.Files)
	}
}
