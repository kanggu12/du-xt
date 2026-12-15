package procs

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// mine finds the files this test holds open below dir.
func mine(t *testing.T, dir string) map[string]Open {
	t.Helper()
	var st syscall.Stat_t
	if err := syscall.Stat(dir, &st); err != nil {
		t.Fatal(err)
	}
	opens, _, err := Scan(func(dev uint64) bool { return dev == st.Dev })
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]Open{}
	for _, o := range opens {
		if o.PID == os.Getpid() && filepath.Dir(o.Path) == dir {
			found[filepath.Base(o.Path)] = o
		}
	}
	return found
}

func TestScanFindsWhatIsHeldOpen(t *testing.T) {
	dir := t.TempDir()
	open := func(name string, flag int) *os.File {
		f, err := os.OpenFile(filepath.Join(dir, name), flag, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	log := open("log", os.O_CREATE|os.O_WRONLY|os.O_APPEND)
	if _, err := log.Write(make([]byte, 100_000)); err != nil {
		t.Fatal(err)
	}
	open("read", os.O_CREATE|os.O_RDONLY)
	gone := open("gone", os.O_CREATE|os.O_RDWR)
	if _, err := gone.Write(make([]byte, 50_000)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone.Name()); err != nil {
		t.Fatal(err)
	}

	found := mine(t, dir)
	if o := found["log"]; !o.Writing || o.Links != 1 || o.Disk < 100_000 || o.Contained {
		t.Errorf("log: %+v", o)
	}
	if o, ok := found["read"]; !ok || o.Writing {
		t.Errorf("read: %+v", o)
	}
	// The kernel's " (deleted)" is not part of the path.
	if o := found["gone"]; !o.Writing || o.Links != 0 || o.Disk < 50_000 {
		t.Errorf("gone: %+v, all %v", o, found)
	}
	if Name(os.Getpid()) == "" {
		t.Error("no name for this program")
	}
}

func TestScanLeavesOtherFilesystemsOut(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	opens, _, err := Scan(func(uint64) bool { return false })
	if err != nil || len(opens) != 0 {
		t.Errorf("%d files, %v", len(opens), err)
	}
}
