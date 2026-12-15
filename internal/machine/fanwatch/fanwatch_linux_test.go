package fanwatch

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// start watches the filesystem of dir, or skips the test where that is not
// allowed.
func start(t *testing.T, dir string) *Watch {
	t.Helper()
	w, err := Start(dir)
	if errors.Is(err, syscall.EPERM) {
		t.Skip("fanotify needs root")
	}
	if err != nil {
		t.Skipf("no fanotify here: %v", err)
	}
	return w
}

func TestWatchTellsMadeWrittenMovedAndDeleted(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, n int) {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("older", 10_000)
	write("gone", 10)
	write("away", 10)
	w := start(t, dir)
	write("new", 20_000)
	// Written again: it was there before the watch.
	write("older", 30_000)
	if err := os.Remove(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	write("brief", 10)
	if err := os.Remove(filepath.Join(dir, "brief")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "away"), filepath.Join(dir, "landed")); err != nil {
		t.Fatal(err)
	}
	// Events wait in the kernel between reads.
	time.Sleep(2 * pause)
	changes, lost := w.Stop()
	if lost {
		t.Error("events were lost")
	}
	at := func(name string) Change {
		c := changes[filepath.Join(dir, name)]
		if c == nil {
			t.Errorf("%s: no change", name)
			return Change{}
		}
		return *c
	}
	if c := at("new"); !c.Made || !c.Written || c.Deleted || c.PID != os.Getpid() {
		t.Errorf("new: %+v", c)
	}
	// The first event about it came after the write, which is measured then.
	if c := at("older"); c.Made || !c.Written || !c.Measured || c.First < 30_000 {
		t.Errorf("older: %+v", c)
	}
	if c := at("gone"); !c.Deleted || c.Made {
		t.Errorf("gone: %+v", c)
	}
	// Made and deleted in the watch: nothing older went.
	if c := at("brief"); c.Deleted || !c.Made {
		t.Errorf("brief: %+v", c)
	}
	if c := at("landed"); !c.Moved || c.Made || c.Written {
		t.Errorf("landed: %+v", c)
	}
	if c, ok := changes[filepath.Join(dir, "away")]; ok {
		t.Errorf("a move away is no change: %+v", c)
	}
}

func TestStopWithNothingDone(t *testing.T) {
	w := start(t, t.TempDir())
	if _, lost := w.Stop(); lost {
		t.Error("lost")
	}
}
