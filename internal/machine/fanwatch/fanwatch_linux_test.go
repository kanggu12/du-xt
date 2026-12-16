package fanwatch

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/testutil/apart"
)

// start watches the filesystem of dir, or skips the test where that is not
// allowed.
func start(t *testing.T, dir string) *Watch {
	t.Helper()
	w, err := Start(dir)
	if errors.Is(err, syscall.EPERM) {
		if allowed(dir) {
			t.Fatal("the kernel allows a watch here")
		}
		t.Skip("fanotify needs root")
	}
	if err != nil {
		t.Skipf("no fanotify here: %v", err)
	}
	return w
}

// allowed reports whether the kernel lets this user watch the filesystem of dir. Linux 6.16 and
// later do so for one that was mounted in a namespace of the user's.
func allowed(dir string) bool {
	fd, err := unix.FanotifyInit(unix.FAN_CLASS_NOTIF|unix.FAN_CLOEXEC|unix.FAN_REPORT_DFID_NAME, unix.O_RDONLY)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	return unix.FanotifyMark(fd, unix.FAN_MARK_ADD|unix.FAN_MARK_FILESYSTEM, unix.FAN_CREATE|unix.FAN_ONDIR, unix.AT_FDCWD, dir) == nil
}

func TestWatchTellsMadeWrittenMovedAndDeleted(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	dir := apart.Disk(t)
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
	// Made and deleted in the watch: nothing older went, and nothing is left.
	if c, ok := changes[filepath.Join(dir, "brief")]; ok {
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
	if !apart.Mounter(t) {
		return
	}
	w := start(t, apart.Disk(t))
	if _, lost := w.Stop(); lost {
		t.Error("lost")
	}
}

// TestNoWatchWithoutTheRightToFindFolders refuses to open folders by their handles, as the
// kernel does in some containers. All events would be of nothing.
func TestNoWatchWithoutTheRightToFindFolders(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	dir := apart.Disk(t)
	start(t, dir).Stop()
	defer func(was func(int, unix.FileHandle) (int, error)) { openFolder = was }(openFolder)
	openFolder = func(int, unix.FileHandle) (int, error) { return -1, unix.EPERM }
	if w, err := Start(dir); err != unix.EPERM {
		t.Errorf("%v, %v", w, err)
	}
}

// TestAFileMadeAgainInARenamedFolder makes a file, deletes it, and makes it again, in a folder
// that has another name before anything of it is read.
func TestAFileMadeAgainInARenamedFolder(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	dir := apart.Disk(t)
	at := func(p string) string { return filepath.Join(dir, p) }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string) { t.Helper(); do(os.WriteFile(at(name), make([]byte, 10), 0o600)) }
	do(os.Mkdir(at("pkg.tmp"), 0o700))
	w := start(t, dir)
	write("pkg.tmp/known")
	// Its first name is known now.
	time.Sleep(2 * pause)
	write("pkg.tmp/file")
	do(os.Remove(at("pkg.tmp/file")))
	write("pkg.tmp/file")
	do(os.Rename(at("pkg.tmp"), at("pkg")))
	time.Sleep(2 * pause)
	changes, lost := w.Stop()
	if c := changes[at("pkg/file")]; lost || c == nil || !c.Made || !c.Written {
		t.Errorf("lost %v, %+v", lost, c)
	}
}

// TestAFolderRenamedDuringTheWatchKeepsItsFiles writes files in a folder that is renamed
// before, between and after them, as a program that unpacks does. They are told where
// they are in the end. Another folder takes the place of one that was deleted.
func TestAFolderRenamedDuringTheWatchKeepsItsFiles(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	dir := apart.Disk(t)
	at := func(p string) string { return filepath.Join(dir, p) }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, n int) { t.Helper(); do(os.WriteFile(at(name), make([]byte, n), 0o600)) }
	do(os.MkdirAll(at("pkg.tmp/deep"), 0o700))
	do(os.Mkdir(at("build"), 0o700))
	write("pkg.tmp/deep/older", 40_000)
	write("build/old", 10)
	w := start(t, dir)
	write("pkg.tmp/deep/one", 10)
	write("build/new", 10)
	do(os.Remove(at("build/old")))
	// Until the first events were read, with the folder's first name.
	time.Sleep(2 * pause)
	do(os.Rename(at("pkg.tmp"), at("pkg")))
	write("pkg/deep/two", 10)
	f, err := os.OpenFile(at("pkg/deep/older"), os.O_WRONLY|os.O_APPEND, 0)
	do(err)
	_, err = f.Write(make([]byte, 40_000))
	do(err)
	do(f.Close())
	do(os.RemoveAll(at("build")))
	do(os.Mkdir(at("build"), 0o700))
	write("build/new", 10)
	time.Sleep(2 * pause)
	changes, lost := w.Stop()
	if lost {
		t.Error("events were lost")
	}
	for _, name := range []string{"pkg/deep/one", "pkg/deep/two", "build/new"} {
		if c := changes[at(name)]; c == nil || !c.Made || !c.Written {
			t.Errorf("%s: %+v", name, c)
		}
	}
	// It was measured by the folder's new name.
	if c := changes[at("pkg/deep/older")]; c == nil || !c.Measured || c.Made {
		t.Errorf("older: %+v", c)
	}
	if c := changes[at("build/old")]; c == nil || !c.Deleted {
		t.Errorf("a file deleted in a folder that is gone: %+v", c)
	}
	for p := range changes {
		if strings.Contains(p, "pkg.tmp") {
			t.Errorf("a path that is not there any more: %s", p)
		}
	}
}

// TestDroppedEventsAreSaid reads the event that the kernel writes when its queue ran
// over. It has no folder and no name.
func TestDroppedEventsAreSaid(t *testing.T) {
	event := make([]byte, metaSize)
	binary.NativeEndian.PutUint32(event, metaSize)
	binary.NativeEndian.PutUint16(event[6:], metaSize)
	binary.NativeEndian.PutUint64(event[8:], unix.FAN_Q_OVERFLOW)
	w := &Watch{changes: map[place]*Change{}}
	if w.parse(event); !w.lost || len(w.changes) != 0 {
		t.Errorf("lost %v, %d changes", w.lost, len(w.changes))
	}
}
