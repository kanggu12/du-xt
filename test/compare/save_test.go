//go:build linux

package compare

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/engine/snap"
)

// TestDuxtSaveKeepsTheOlderScanOnAFullDisk saves over a scan on a disk with no room: for
// the draft beside it, and for the copy into it when the draft is elsewhere, as for a file
// that is mounted on its own into a container.
func TestDuxtSaveKeepsTheOlderScanOnAFullDisk(t *testing.T) {
	dir, ok := onOwnDisk(t)
	if !ok {
		return
	}
	disk := filepath.Join(dir, "disk")
	if err := errors.Join(os.Mkdir(disk, 0o700), syscall.Mount("tmpfs", disk, "tmpfs", 0, "size=256k")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Unmount(disk, 0) })
	name, older := filepath.Join(disk, "root.duxt"), bytes.Repeat([]byte("older scan "), 1000)
	if err := os.WriteFile(name, older, 0o600); err != nil {
		t.Fatal(err)
	}
	// The one file of that disk, at a place of its own: nothing can take its place by
	// its name, and it can only be written into.
	alone := filepath.Join(dir, "alone.duxt")
	if err := errors.Join(os.WriteFile(alone, nil, 0o600), syscall.Mount(name, alone, "", syscall.MS_BIND, "")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Unmount(alone, 0) })
	// save writes n bytes over a file, as duxt save does.
	save := func(at string, n int) error {
		f, err := snap.CreateAt(at)
		if err != nil {
			return err
		}
		if _, err := f.Write(bytes.Repeat([]byte("newer scan "), n/11)); err != nil {
			f.Drop()
			return err
		}
		_, err = f.Keep()
		return err
	}
	for _, at := range []string{name, alone} {
		if err := save(at, 400_000); !errors.Is(err, syscall.ENOSPC) {
			t.Errorf("%s: %v", at, err)
		}
		if b, _ := os.ReadFile(name); !bytes.Equal(b, older) {
			t.Errorf("%s: the older scan is gone, %d bytes of %d are left", at, len(b), len(older))
		}
	}
	if err := save(alone, 50_000); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(name); len(b) != 50_000/11*11 || !bytes.HasPrefix(b, []byte("newer")) {
		t.Errorf("the newer scan is %d bytes", len(b))
	}
	for _, d := range []string{dir, disk} {
		names, _ := filepath.Glob(filepath.Join(d, ".saving-*"))
		if len(names) > 0 {
			t.Errorf("left behind: %q", names)
		}
	}
}
