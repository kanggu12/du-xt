package files

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestALockIsWaitedFor has a file open several times, as several programs have it.
func TestALockIsWaitedFor(t *testing.T) {
	defer func(d time.Duration) { lockFor = d }(lockFor)
	lockFor = 50 * time.Millisecond
	name := filepath.Join(t.TempDir(), "file")
	open := func() *os.File {
		t.Helper()
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	one, other, writer := open(), open(), open()
	// Any number can read.
	if err := errors.Join(Lock(one, false), Lock(other, false)); err != nil {
		t.Fatal(err)
	}
	var at *os.PathError
	if err := Lock(writer, true); !errors.Is(err, syscall.EBUSY) || !errors.As(err, &at) || at.Path != name {
		t.Errorf("locked for writing while two read it: %v", err)
	}
	one.Close()
	lockFor = time.Minute
	time.AfterFunc(20*time.Millisecond, func() { other.Close() })
	if err := Lock(writer, true); err != nil {
		t.Error(err)
	}
	lockFor = 50 * time.Millisecond
	if err := Lock(open(), false); !errors.Is(err, syscall.EBUSY) {
		t.Errorf("read while it is written: %v", err)
	}
	// What has no locks is left as it is.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if err := Lock(r, false); err != nil {
		t.Errorf("a pipe: %v", err)
	}
}
