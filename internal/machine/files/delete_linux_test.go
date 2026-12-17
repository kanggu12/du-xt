//go:build throwaway

package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// log is what a deletion told.
type log struct {
	gone []string
	disk int64
	left map[string]error
	// twice are the paths that were told to be left once more.
	twice []string
	// on is called with each path that is gone, for changing things meanwhile.
	on func(path string)
}

func (l *log) watcher() Watcher {
	l.left = map[string]error{}
	return Watcher{
		Gone: func(path func() string, disk int64) {
			p := path()
			l.gone, l.disk = append(l.gone, p), l.disk+disk
			if l.on != nil {
				// By another thread, as somebody else would: the one that deletes may
				// not touch what is outside of the target.
				done := make(chan struct{})
				go func() { defer close(done); l.on(p) }()
				<-done
			}
		},
		Left: func(path string, err error) {
			if _, told := l.left[path]; told {
				l.twice = append(l.twice, path)
			}
			l.left[path] = err
		},
	}
}

// must ends the test on an error in preparing it.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// aim is Aim for what has to be there.
func aim(t *testing.T, top string, names ...string) *Target {
	t.Helper()
	target, err := Aim(top, names)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(target.Close)
	target.bare = strings.HasSuffix(t.Name(), "/bare")
	return target
}

// both runs a test with all that the kernel refuses by itself, and then without: the checks
// of this package have to be enough alone, as they are before Linux 5.6.
func both(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	t.Run("with the kernel's own", test)
	t.Run("bare", test)
}

// everything lists all names in a folder and below, with the modes and sizes.
func everything(t *testing.T, dir string) (list []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		size := i.Size()
		if d.IsDir() {
			size = 0
		}
		list = append(list, fmt.Sprintf("%s %v %d", strings.TrimPrefix(path, dir), i.Mode(), size))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// TestAFolderIsDeletedWithAllThatIsInIt deletes random trees with names of every kind, and
// looks at what stands beside them.
func TestAFolderIsDeletedWithAllThatIsInIt(t *testing.T) { both(t, aFolderIsDeletedWithAllThatIsInIt) }

func aFolderIsDeletedWithAllThatIsInIt(t *testing.T) {
	for seed := range uint64(20) {
		outer := fstree.New(t)
		outer.File("beside/file", 10_000)
		outer.Dir("it")
		outer.File("itself", 1)
		in := fstree.At(t, filepath.Join(outer.Path, "it"))
		in.Random(seed, 150)
		in.Symlink("../beside", "out")
		in.Symlink("/", "root")
		in.Pipe("pipe")
		in.Socket("socket")
		before := everything(t, filepath.Join(outer.Path, "beside"))
		names := len(everything(t, in.Path))
		l := &log{}
		if !aim(t, outer.Path, "it").Delete(t.Context(), l.watcher()) || len(l.left) != 0 {
			t.Fatalf("seed %d: left %v", seed, l.left)
		}
		if _, err := os.Lstat(in.Path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("seed %d: it is still there: %v", seed, err)
		}
		// Each name was told once, with the folder itself at the end.
		if slices.Sort(l.gone[:len(l.gone)-1]); len(l.gone) != names || len(slices.Compact(l.gone)) != names {
			t.Errorf("seed %d: told of %d names, want %d", seed, len(l.gone), names)
		}
		if after := everything(t, filepath.Join(outer.Path, "beside")); !slices.Equal(before, after) {
			t.Errorf("seed %d: beside it is %v, want %v", seed, after, before)
		}
		if _, err := os.Lstat(filepath.Join(outer.Path, "itself")); err != nil {
			t.Errorf("seed %d: %v", seed, err)
		}
	}
}

// TestTheSpaceComesWithTheLastName counts what files with several names give back: nothing
// while one is left elsewhere, and once when all of them go.
func TestTheSpaceComesWithTheLastName(t *testing.T) {
	tr := fstree.New(t)
	tr.File("it/alone", 8192)
	tr.File("it/both", 40960)
	tr.Link("it/both", "it/sub/again")
	tr.File("it/elsewhere", 81920)
	tr.Link("it/elsewhere", "kept")
	tr.Settle()
	size := func(path string) int64 {
		i, err := os.Lstat(filepath.Join(tr.Path, path))
		if err != nil {
			t.Fatal(err)
		}
		return i.Sys().(*syscall.Stat_t).Blocks * 512
	}
	want := size("it/alone") + size("it/both") + size("it") + size("it/sub")
	l := &log{}
	if !aim(t, tr.Path, "it").Delete(t.Context(), l.watcher()) || l.disk != want {
		t.Errorf("%d bytes given back, want %d; left %v", l.disk, want, l.left)
	}
	if b, err := os.ReadFile(filepath.Join(tr.Path, "kept")); len(b) != 81920 {
		t.Errorf("the other name has %d bytes: %v", len(b), err)
	}
	// A file alone, and its other name alone.
	tr.Link("kept", "second")
	for name, want := range map[string]int64{"second": 0} {
		l := &log{}
		if !aim(t, tr.Path, name).Delete(t.Context(), l.watcher()) || l.disk != want {
			t.Errorf("%s: %d bytes, want %d", name, l.disk, want)
		}
	}
	want = size("kept")
	l = &log{}
	if !aim(t, tr.Path, "kept").Delete(t.Context(), l.watcher()) || l.disk != want || want == 0 {
		t.Errorf("the last name: %d bytes, want %d", l.disk, want)
	}
}

// TestALinkIsDeletedAndNotWhatItLeadsTo gives links as what to delete and on the way to it.
func TestALinkIsDeletedAndNotWhatItLeadsTo(t *testing.T) { both(t, aLinkIsDeletedAndNotWhatItLeadsTo) }

func aLinkIsDeletedAndNotWhatItLeadsTo(t *testing.T) {
	tr := fstree.New(t)
	tr.File("there/file", 10)
	tr.Symlink("there", "link")
	tr.Symlink("nowhere", "broken")
	for _, name := range []string{"link", "broken"} {
		l := &log{}
		if !aim(t, tr.Path, name).Delete(t.Context(), l.watcher()) || len(l.gone) != 1 {
			t.Errorf("%s: %v, left %v", name, l.gone, l.left)
		}
	}
	if len(everything(t, filepath.Join(tr.Path, "there"))) != 2 {
		t.Error("the link led to what it names")
	}
	tr.Symlink("there", "link")
	// Below the top a link leads nowhere, and the top itself may be one.
	if _, err := Aim(tr.Path, []string{"link", "file"}); err != ErrAnother {
		t.Errorf("through a link: %v", err)
	}
	if l := (&log{}); !aim(t, filepath.Join(tr.Path, "link"), "file").Delete(t.Context(), l.watcher()) {
		t.Errorf("below a top that is a link: %v", l.left)
	}
}

// TestOnlyNamesCanBeDeleted gives paths that end in no name.
func TestOnlyNamesCanBeDeleted(t *testing.T) {
	dir := t.TempDir()
	for _, names := range [][]string{nil, {""}, {"."}, {".."}, {"a/b"}, {"..", "a"}, {"a", ".."}} {
		if _, err := Aim(dir, names); err != ErrNoName {
			t.Errorf("%q: %v", names, err)
		}
	}
	if _, err := Aim(dir, []string{"nothing"}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a name that is not there: %v", err)
	}
	if _, err := Aim(filepath.Join(dir, "no"), []string{"nothing"}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a top that is not there: %v", err)
	}
}

// TestAnotherOneUnderTheNameStays changes what has the name between the look and the
// deletion: another folder, another file, and a link to a third.
func TestAnotherOneUnderTheNameStays(t *testing.T) { both(t, anotherOneUnderTheNameStays) }

func anotherOneUnderTheNameStays(t *testing.T) {
	for what, change := range map[string]func(tr *fstree.Tree, at string){
		"another folder":       func(tr *fstree.Tree, at string) { tr.File("it/other", 10) },
		"a file":               func(tr *fstree.Tree, at string) { tr.File("it", 10) },
		"a link to the folder": func(tr *fstree.Tree, at string) { tr.Symlink("moved", "it") },
	} {
		for _, folder := range []bool{true, false} {
			tr := fstree.New(t)
			at := filepath.Join(tr.Path, "it")
			if tr.File("it", 20); folder {
				os.Remove(at)
				tr.File("it/file", 20)
			}
			target := aim(t, tr.Path, "it")
			if err := os.Rename(at, filepath.Join(tr.Path, "moved")); err != nil {
				t.Fatal(err)
			}
			change(tr, at)
			before := everything(t, tr.Path)
			l := &log{}
			if target.Delete(t.Context(), l.watcher()) || l.left[""] != ErrAnother || len(l.gone) != 0 {
				t.Errorf("%s for a folder %v: gone %v, left %v", what, folder, l.gone, l.left)
			}
			if after := everything(t, tr.Path); !slices.Equal(before, after) {
				t.Errorf("%s for a folder %v: %v, want %v", what, folder, after, before)
			}
		}
	}
	// The number of a file that was deleted is given to the next one that is made.
	tr := fstree.New(t)
	tr.File("it", 1)
	target := aim(t, tr.Path, "it")
	e := target.Entry
	for what, change := range map[string]func(*tree.Entry){
		"":              func(*tree.Entry) {},
		"the number":    func(e *tree.Entry) { e.Ino++ },
		"the device":    func(e *tree.Entry) { e.Dev++ },
		"when it began": func(e *tree.Entry) { e.Born++ },
		"what it is":    func(e *tree.Entry) { e.Folder = true },
	} {
		now := e
		if change(&now); target.still(now) != (what == "") {
			t.Errorf("another for %q: %v", what, what != "")
		}
	}
}

// TestNobodyLeadsItElsewhere puts links in the place of folders while they are deleted, and
// moves folders to another place, as another user with a right to write there can.
func TestNobodyLeadsItElsewhere(t *testing.T) { both(t, nobodyLeadsItElsewhere) }

func nobodyLeadsItElsewhere(t *testing.T) {
	tr := fstree.New(t)
	tr.File("precious/file", 10)
	tr.File("precious/sub/file", 10)
	for i := range 30 {
		tr.File(fmt.Sprintf("it/%d/sub/file", i), 10)
	}
	// Where each folder was, once the first of them has gone.
	done := false
	l := &log{on: func(path string) {
		if done {
			return
		}
		done = true
		for i := range 30 {
			at := filepath.Join(tr.Path, "it", fmt.Sprint(i))
			if strings.HasPrefix(path, fmt.Sprint(i)+"/") {
				continue
			}
			if i%2 == 0 {
				must(t, os.Rename(filepath.Join(at, "sub"), filepath.Join(tr.Path, fmt.Sprint("moved", i))))
				tr.Symlink(filepath.Join(tr.Path, "precious"), fmt.Sprintf("it/%d/sub", i))
			} else {
				must(t, os.Rename(at, filepath.Join(tr.Path, fmt.Sprint("moved", i))))
				tr.Symlink("../precious", fmt.Sprintf("it/%d", i))
			}
		}
	}}
	before := everything(t, filepath.Join(tr.Path, "precious"))
	if !aim(t, tr.Path, "it").Delete(t.Context(), l.watcher()) {
		t.Errorf("left %v", l.left)
	}
	if after := everything(t, filepath.Join(tr.Path, "precious")); !slices.Equal(before, after) {
		t.Errorf("behind the links is %v, want %v", after, before)
	}
	// What was moved out in time is not in it any more.
	for i := range 30 {
		if _, err := os.Lstat(filepath.Join(tr.Path, fmt.Sprint("moved", i))); err == nil {
			return
		}
	}
	t.Error("nothing was moved, so nothing was shown")
}

// TestFoldersInEachOtherThousandsDeep deletes a path far longer than a call takes, with more
// folders than a program may have open, and files on every level.
func TestFoldersInEachOtherThousandsDeep(t *testing.T) { both(t, foldersInEachOtherThousandsDeep) }

func foldersInEachOtherThousandsDeep(t *testing.T) {
	tr := fstree.New(t)
	path := "it"
	for i := range 1500 {
		path += "/a folder"
		if i%10 == 0 {
			tr.File(path+"/z", 1)
		}
	}
	tr.Dir(path)
	open, most := openFiles(t), 0
	l := &log{}
	l.on = func(string) {
		// Now and then: on the way down and on the way back.
		if len(l.gone)%50 == 0 {
			most = max(most, openFiles(t))
		}
	}
	if !aim(t, tr.Path, "it").Delete(t.Context(), l.watcher()) || len(l.gone) != 1+1500+150 {
		t.Errorf("%d gone, left %v", len(l.gone), l.left)
	}
	if n := openFiles(t); n > open+1 {
		t.Errorf("%d files open, %d before", n, open)
	}
	if most > open+openLevels+10 {
		t.Errorf("%d files open meanwhile, %d before", most, open)
	}
}

// openFiles is how many files this program has open.
func openFiles(t *testing.T) int {
	t.Helper()
	d, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("no /proc")
	}
	return len(d)
}

// TestAMovedFolderDeepDownEndsIt moves a folder while those far below it are deleted, so that
// it is not found from the target any more. A version that went up by ".." came out of the
// target here once its one check was switched off.
func TestAMovedFolderDeepDownEndsIt(t *testing.T) { both(t, aMovedFolderDeepDownEndsIt) }

func aMovedFolderDeepDownEndsIt(t *testing.T) {
	for _, another := range []bool{false, true} {
		tr := fstree.New(t)
		tr.File("other/keep", 1)
		path := "it"
		for range 3 * openLevels {
			path += "/d"
		}
		tr.Dir(path)
		// One that is closed by then, while those below it are open.
		from := "it" + strings.Repeat("/d", openLevels)
		done := false
		l := &log{on: func(string) {
			if done {
				return
			}
			done = true
			if err := os.Rename(filepath.Join(tr.Path, from), filepath.Join(tr.Path, "other/d")); err != nil {
				t.Error(err)
			}
			// Another folder has its name by then, and is not taken for it.
			if another {
				tr.File(from+strings.Repeat("/d", openLevels)+"/new", 1)
			}
		}}
		target := aim(t, tr.Path, "it")
		if target.Delete(t.Context(), l.watcher()) {
			t.Error("all of it was said to be gone")
		}
		moved := 0
		for path, err := range l.left {
			switch {
			case err == ErrMoved:
				moved++
			// The kernel lets nothing go that is not in the target any more.
			case err == syscall.EACCES && !target.bare:
			default:
				t.Errorf("left %s: %v", path, err)
			}
		}
		if moved != 1 {
			t.Errorf("another %v: left %v", another, l.left)
		}
		if _, err := os.Lstat(filepath.Join(tr.Path, "other/keep")); err != nil {
			t.Error(err)
		}
		if _, err := os.Lstat(filepath.Join(tr.Path, from, strings.Repeat("d/", openLevels), "new")); another && err != nil {
			t.Error(err)
		}
	}
}

// TestAStopLeavesTheRest ends a deletion in its middle.
func TestAStopLeavesTheRest(t *testing.T) { both(t, aStopLeavesTheRest) }

func aStopLeavesTheRest(t *testing.T) {
	tr := fstree.New(t)
	for i := range 3000 {
		tr.File(fmt.Sprintf("it/%d/a/b/%d", i%7, i), 1)
	}
	ctx, stop := context.WithCancel(t.Context())
	l := &log{}
	l.on = func(string) {
		if len(l.gone) == 100 {
			stop()
		}
	}
	target, open := aim(t, tr.Path, "it"), openFiles(t)
	defer func() {
		if n := openFiles(t); n > open+1 {
			t.Errorf("%d files open, %d before", n, open)
		}
	}()
	if target.Delete(ctx, l.watcher()) || len(l.gone) != 100 || len(l.left) != 0 {
		t.Errorf("%d gone, left %v", len(l.gone), l.left)
	}
	if n := len(everything(t, filepath.Join(tr.Path, "it"))); n != 1+7*3+3000-100 {
		t.Errorf("%d names are there", n)
	}
	// Told before it began, it deletes nothing; told to go on, the rest.
	if target.Delete(ctx, l.watcher()) || len(l.gone) != 100 {
		t.Errorf("after the stop %d gone", len(l.gone))
	}
	if !target.Delete(t.Context(), l.watcher()) || len(l.gone) != 1+7*3+3000 {
		t.Errorf("%d gone, left %v", len(l.gone), l.left)
	}
}

// TestWhatComesInMeanwhileGoesAsWell makes files in a folder while it is emptied: a few, and
// one for each that goes.
func TestWhatComesInMeanwhileGoesAsWell(t *testing.T) { both(t, whatComesInMeanwhileGoesAsWell) }

func whatComesInMeanwhileGoesAsWell(t *testing.T) {
	// Right in the target, and in a folder of it.
	for _, in := range []string{"", "sub"} {
		for _, forever := range []bool{false, true} {
			tr := fstree.New(t)
			tr.File(filepath.Join("it", in, "first"), 1)
			made := 0
			l := &log{on: func(path string) {
				if filepath.Dir("/"+path) == "/"+in && path != "" && (forever || made < 3) {
					made++
					tr.File(filepath.Join("it", in, fmt.Sprint("new", made)), 1)
				}
			}}
			whole := aim(t, tr.Path, "it").Delete(t.Context(), l.watcher())
			if whole == forever || forever && l.left[in] != ErrFilling || !forever && len(l.left) != 0 || made == 0 {
				t.Errorf("in %q, forever %v: whole %v, left %v", in, forever, whole, l.left)
			}
		}
	}
}

// TestALargeFolderIsEmptied has more names than one look returns.
func TestALargeFolderIsEmptied(t *testing.T) {
	tr := fstree.New(t)
	for i := range 5000 {
		tr.File(fmt.Sprintf("it/%0100d", i), 0)
		if i%50 == 0 {
			tr.Dir(fmt.Sprintf("it/folder %d/in", i))
		}
	}
	l := &log{}
	if !aim(t, tr.Path, "it").Delete(t.Context(), l.watcher()) || len(l.gone) != 1+5000+200 {
		t.Errorf("%d gone, left %v", len(l.gone), l.left)
	}
}

// TestWhatIsMountedStays mounts another filesystem, a folder of the same one and a file in
// the folder to delete, and tries the places themselves.
func TestWhatIsMountedStays(t *testing.T) { both(t, whatIsMountedStays) }

func whatIsMountedStays(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("home/me/file", 100)
	tr.File("it/deep/file", 100)
	tr.File("it/plain/file", 100)
	mount := func(from, at, kind string, flags uintptr) {
		t.Helper()
		if kind == "" {
			from = filepath.Join(tr.Path, from)
		}
		if err := syscall.Mount(from, filepath.Join(tr.Path, at), kind, flags, ""); err != nil {
			t.Skipf("mount: %v", err)
		}
		t.Cleanup(func() { syscall.Unmount(filepath.Join(tr.Path, at), syscall.MNT_DETACH) })
	}
	for _, at := range []string{"it/deep/bind", "it/deep/other"} {
		tr.Dir(at)
	}
	tr.File("it/deep/hosts", 0)
	mount("home", "it/deep/bind", "", syscall.MS_BIND)
	mount("tmpfs", "it/deep/other", "tmpfs", 0)
	mount("home/me/file", "it/deep/hosts", "", syscall.MS_BIND)
	tr.File("it/deep/other/file", 100)
	// The places themselves are refused before anything is deleted.
	for _, name := range []string{"bind", "other", "hosts"} {
		if _, err := Aim(tr.Path, []string{"it", "deep", name}); err != ErrMounted {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Nor does the kernel open them, where it is asked to.
	target := aim(t, tr.Path, "it")
	if d := (deletion{Target: target, r: asker()}); !target.bare {
		deep, err := syscall.Open(filepath.Join(tr.Path, "it/deep"), syscall.O_RDONLY, 0)
		must(t, err)
		defer syscall.Close(deep)
		for _, name := range []string{"bind", "other"} {
			if _, err := d.step(deep, name); err != ErrMounted {
				t.Errorf("a step to %s: %v", name, err)
			}
		}
	}
	l := &log{}
	if target.Delete(t.Context(), l.watcher()) {
		t.Error("all of it was said to be gone")
	}
	if l.left["deep/bind"] != ErrMounted || l.left["deep/other"] != ErrMounted || l.left["deep/hosts"] != syscall.EBUSY || len(l.left) != 3 {
		t.Errorf("left %v", l.left)
	}
	for _, path := range []string{"home/me/file", "it/deep/other/file", "it/deep/hosts"} {
		if i, err := os.Lstat(filepath.Join(tr.Path, path)); err != nil || i.Size() != 100 {
			t.Errorf("%s: %v", path, err)
		}
	}
	// The rest of it went.
	for _, path := range []string{"it/plain", "it/deep/file"} {
		if _, err := os.Lstat(filepath.Join(tr.Path, path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v", path, err)
		}
	}
	// Inside of what is mounted, things can be deleted as anywhere.
	if l := (&log{}); !aim(t, tr.Path, "it", "deep", "other", "file").Delete(t.Context(), l.watcher()) {
		t.Errorf("a file on the other filesystem: %v", l.left)
	}
}

// TestASubvolumeStays has a subvolume of a Btrfs disk in the folder to delete. It is mounted
// nowhere, and a filesystem of its own all the same. Making one takes a disk and root, so CI
// does it and gives the folder that has the subvolume "in".
func TestASubvolumeStays(t *testing.T) {
	disk := os.Getenv("DUXT_BTRFS_FOLDER")
	if disk == "" {
		t.Skip("DUXT_BTRFS_FOLDER has no folder with a subvolume")
	}
	must(t, os.WriteFile(filepath.Join(disk, "in/kept"), nil, 0o600))
	must(t, os.WriteFile(filepath.Join(disk, "goes"), nil, 0o600))
	if _, err := Aim(disk, []string{"in"}); err != ErrMounted {
		t.Errorf("the subvolume itself: %v", err)
	}
	l := &log{}
	if aim(t, filepath.Dir(disk), filepath.Base(disk)).Delete(t.Context(), l.watcher()) || l.left["in"] != ErrMounted || len(l.left) != 1 || len(l.gone) != 1 {
		t.Errorf("gone %v, left %v", l.gone, l.left)
	}
	if _, err := os.Lstat(filepath.Join(disk, "in/kept")); err != nil {
		t.Error(err)
	}
}

// TestWhatMayNotBeDeletedIsToldFirst is a user who may not write everywhere.
func TestWhatMayNotBeDeletedIsToldFirst(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	tr := fstree.New(t)
	// Nothing in it goes when the folder itself would have to stay.
	tr.File("closed/it/file", 10)
	tr.Mode("closed", 0o555)
	defer tr.Mode("closed", 0o755)
	_, err := Aim(tr.Path, []string{"closed", "it"})
	if e := (*fs.PathError)(nil); !errors.As(err, &e) || e.Err != syscall.EACCES || filepath.Base(e.Path) != "closed" {
		t.Errorf("in a closed folder: %v", err)
	}
	// Folders in it that are closed stay, with those above them, and the rest goes.
	tr.File("it/open/file", 10)
	tr.File("it/fixed/file", 10)
	tr.File("it/fixed/sub/file", 10)
	// So deep that the closed folder is read once more on the way back.
	tr.File("it/fixed/sub"+strings.Repeat("/d", openLevels+10)+"/file", 10)
	tr.File("it/hidden/file", 10)
	tr.Dir("it/empty")
	tr.Mode("it/fixed", 0o555)
	tr.Mode("it/hidden", 0)
	tr.Mode("it/empty", 0)
	defer func() { tr.Mode("it/fixed", 0o755); tr.Mode("it/hidden", 0o755) }()
	l := &log{}
	if aim(t, tr.Path, "it").Delete(t.Context(), l.watcher()) {
		t.Error("all of it was said to be gone")
	}
	want := map[string]error{"fixed/file": syscall.EACCES, "fixed/sub": syscall.EACCES, "hidden": syscall.EACCES}
	if len(l.left) != len(want) || len(l.twice) > 0 {
		t.Errorf("left %v, and told again %v", l.left, l.twice)
	}
	for path, err := range want {
		if l.left[path] != err {
			t.Errorf("%s: %v, want %v", path, l.left[path], err)
		}
	}
	if _, err := os.Lstat(filepath.Join(tr.Path, "it/fixed/sub/file")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file in an open folder below: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(tr.Path, "it/empty")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an empty folder that is closed: %v", err)
	}
	// The same as what is to be deleted, and one that is not empty.
	tr.Dir("empty")
	tr.File("full/file", 1)
	tr.Mode("empty", 0)
	tr.Mode("full", 0)
	defer tr.Mode("full", 0o755)
	if l := (&log{}); !aim(t, tr.Path, "empty").Delete(t.Context(), l.watcher()) || len(l.gone) != 1 {
		t.Errorf("an empty one that is closed: gone %v, left %v", l.gone, l.left)
	}
	if l := (&log{}); aim(t, tr.Path, "full").Delete(t.Context(), l.watcher()) || l.left[""] != syscall.EACCES {
		t.Errorf("a closed one: gone %v, left %v", l.gone, l.left)
	}
}

// TestOfOthersInTmpIsRefused tries a folder of root's in one where everybody may write and
// only owners delete.
func TestOfOthersInTmpIsRefused(t *testing.T) {
	if os.Geteuid() == 0 && os.Getenv("DUXT_TEST_STICKY") == "" {
		dir, err := os.MkdirTemp("", "sticky")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		if err := errors.Join(os.Chmod(dir, 0o777|os.ModeSticky), os.Mkdir(filepath.Join(dir, "it"), 0o777), os.Chmod(filepath.Join(dir, "it"), 0o777), os.WriteFile(filepath.Join(dir, "it/file"), nil, 0o666)); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DUXT_TEST_STICKY", dir)
		apart.Stranger(t)
		return
	}
	dir := os.Getenv("DUXT_TEST_STICKY")
	if dir == "" {
		t.Skip("a folder of somebody else needs root")
	}
	if _, err := Aim(dir, []string{"it"}); err != syscall.EPERM {
		t.Errorf("%v", err)
	}
	// What is in it belongs to nobody in particular.
	if target, err := Aim(dir, []string{"it", "file"}); err != nil {
		t.Error(err)
	} else {
		target.Close()
	}
}

// TestTheMountIsToldByProcAsWell asks for the mount as before Linux 5.8, from /proc.
func TestTheMountIsToldByProcAsWell(t *testing.T) {
	f, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	a, err := mountOf(int(f.Fd()))
	b, err2 := mountByProc(int(f.Fd()))
	if err != nil || err2 != nil || a != b || a == 0 {
		t.Errorf("%d %v, and %d %v by /proc", a, err, b, err2)
	}
}

// TestTheHolderIsToldWithoutLinks asks for the path of something found through a link.
func TestTheHolderIsToldWithoutLinks(t *testing.T) {
	tr := fstree.New(t)
	tr.File("real/file", 1)
	tr.Symlink("real", "link")
	real, err := filepath.EvalSymlinks(tr.Path)
	if err != nil {
		t.Fatal(err)
	}
	if p := aim(t, filepath.Join(tr.Path, "link"), "file").Path(); p != filepath.Join(real, "real/file") {
		t.Errorf("%s", p)
	}
	// Nobody else may delete there.
	if os.Geteuid() != 0 {
		return
	}
	if p := aim(t, "/", "tmp").Path(); p != "/tmp" {
		t.Errorf("below the root: %s", p)
	}
}

// TestTheKernelHoldsTheLine asks the kernel for what no check in here would ask for: a way
// up, through a link and by a path, and deletions beside the target.
func TestTheKernelHoldsTheLine(t *testing.T) {
	tr := fstree.New(t)
	tr.File("beside/file", 1)
	tr.File("it/sub/file", 1)
	tr.File("it/file", 1)
	tr.Symlink("../beside", "it/link")
	target := aim(t, tr.Path, "it")
	d := deletion{Target: target, r: asker()}
	fd, _, err := d.enter(d.in, "it")
	must(t, err)
	defer syscall.Close(fd)
	sub, _, err := d.enter(fd, "sub")
	must(t, err)
	defer syscall.Close(sub)
	in, err := syscall.Open(filepath.Join(tr.Path, "beside"), syscall.O_RDONLY, 0)
	must(t, err)
	defer syscall.Close(in)
	for _, c := range []struct {
		name string
		want error
	}{{"..", ErrMounted}, {"../beside", ErrMounted}, {"/", ErrMounted}, {"link/file", syscall.ELOOP}, {"link", syscall.ENOTDIR}} {
		if to, err := d.step(fd, c.name); err != c.want {
			t.Errorf("a step to %s: %v, want %v", c.name, err, c.want)
			syscall.Close(to)
		}
	}
	// The same by the checks in here, and what is deleted by a name.
	for _, name := range []string{"", ".", "..", "../beside", "sub/file", "/"} {
		if _, _, err := d.enter(fd, name); err != ErrNoName {
			t.Errorf("enter %q: %v", name, err)
		}
		if err := unlink(fd, name, 0); err != ErrNoName {
			t.Errorf("unlink %q: %v", name, err)
		}
	}
	if !landlocked(t) {
		t.Skip("no Landlock")
	}
	// Past every check, and from a folder that was open before.
	refused, allowed := map[string]error{}, error(nil)
	must(t, d.confined(fd, func() {
		refused["a file"] = syscall.Unlink(filepath.Join(tr.Path, "beside/file"))
		refused["by an open folder"] = unlink(in, "file", 0)
		refused["the target itself"] = syscall.Rmdir(filepath.Join(tr.Path, "it"))
		refused["a move out"] = syscall.Rename(filepath.Join(tr.Path, "it/file"), filepath.Join(tr.Path, "beside/moved"))
		allowed = errors.Join(unlink(sub, "file", 0), unlink(fd, "link", 0))
	}))
	must(t, allowed)
	for what, err := range refused {
		if err != syscall.EACCES && err != syscall.EXDEV {
			t.Errorf("%s: %v", what, err)
		}
	}
	if len(refused) != 4 {
		t.Errorf("it did not run: %v", refused)
	}
	// Only that thread is held to it, and nobody after it.
	for range 50 {
		done := make(chan error)
		go func() {
			name := filepath.Join(tr.Path, "beside/again")
			done <- errors.Join(os.WriteFile(name, nil, 0o600), os.Remove(name))
		}()
		must(t, <-done)
	}
	must(t, os.Remove(filepath.Join(tr.Path, "beside/file")))
}

// landlocked reports whether this kernel has Landlock, by asking for its version.
func landlocked(t *testing.T) bool {
	t.Helper()
	n, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	return errno == 0 && n > 0
}

// TestAFolderThatIsMovedAtTheEndStays moves the target away once it is empty, and puts another
// one in its place or none. The last thing that is deleted is a name, and the folder that has
// the name then is not the one that was looked at.
func TestAFolderThatIsMovedAtTheEndStays(t *testing.T) { both(t, aFolderThatIsMovedAtTheEndStays) }

func aFolderThatIsMovedAtTheEndStays(t *testing.T) {
	for what, change := range map[string]func(tr *fstree.Tree) error{
		"another one": func(tr *fstree.Tree) error {
			err := os.Rename(filepath.Join(tr.Path, "it"), filepath.Join(tr.Path, "moved"))
			tr.Dir("it")
			return err
		},
		"nothing": func(tr *fstree.Tree) error {
			return os.Rename(filepath.Join(tr.Path, "it"), filepath.Join(tr.Path, "moved"))
		},
		"one deleted": func(tr *fstree.Tree) error { return os.Remove(filepath.Join(tr.Path, "it")) },
	} {
		tr := fstree.New(t)
		tr.File("it/file", 10)
		l := &log{on: func(path string) {
			if path == "file" {
				must(t, change(tr))
			}
		}}
		whole := aim(t, tr.Path, "it").Delete(t.Context(), l.watcher())
		// Deleted by somebody else in the meantime, it is as gone as it can be.
		if what == "one deleted" {
			if !whole || len(l.left) != 0 {
				t.Errorf("%s: whole %v, left %v", what, whole, l.left)
			}
			continue
		}
		if whole || l.left[""] != ErrMoved || len(l.left) != 1 || len(l.gone) != 1 {
			t.Errorf("%s: whole %v, gone %v, left %v", what, whole, l.gone, l.left)
		}
		if _, err := os.Lstat(filepath.Join(tr.Path, "moved")); err != nil {
			t.Errorf("%s: the folder that was moved: %v", what, err)
		}
		if _, err := os.Lstat(filepath.Join(tr.Path, "it")); err != nil && what == "another one" {
			t.Errorf("%s: the one that came: %v", what, err)
		}
	}
}

// TestWhatIsLockedIsToldFirst locks files and folders, so that root cannot delete them either.
func TestWhatIsLockedIsToldFirst(t *testing.T) {
	tr := fstree.At(t, apart.Memory(t))
	tr.File("file", 10)
	tr.File("log", 10)
	tr.File("shut/file", 10)
	tr.File("deep/in/file", 10)
	tr.File("deep/other", 10)
	for name, how := range map[string]int{"file": apart.Unchangeable, "log": apart.OnlyAdded, "shut": apart.Unchangeable, "deep/in/file": apart.Unchangeable} {
		apart.Lock(t, filepath.Join(tr.Path, name), how)
	}
	for _, name := range []string{"file", "log", "shut"} {
		if _, err := Aim(tr.Path, []string{name}); err != ErrFixed {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Here it is the folder that has it.
	_, err := Aim(tr.Path, []string{"shut", "file"})
	if e := (*fs.PathError)(nil); !errors.As(err, &e) || e.Err != ErrFixed || filepath.Base(e.Path) != "shut" {
		t.Errorf("in a locked folder: %v", err)
	}
	// One further down is met on the way, and the rest goes.
	l := &log{}
	if aim(t, tr.Path, "deep").Delete(t.Context(), l.watcher()) || l.left["in/file"] != syscall.EPERM || len(l.left) != 1 || len(l.gone) != 1 {
		t.Errorf("gone %v, left %v", l.gone, l.left)
	}
}

// TestWhatIsHiddenIsSeen mounts something over the folder that this program is in. What is in it
// has a path that leads to something else by then, or to nothing.
func TestWhatIsHiddenIsSeen(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("over/it/file", 10)
	tr.File("over/alone/file", 10)
	tr.File("beside/file", 10)
	over := filepath.Join(tr.Path, "over")
	t.Chdir(over)
	if err := aim(t, ".", "it").Seen(); err != nil {
		t.Errorf("before: %v", err)
	}
	if err := syscall.Mount("tmpfs", over, "tmpfs", 0, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(over, syscall.MNT_DETACH)
	tr.File("over/it/other", 10)
	for _, name := range []string{"it", "alone"} {
		if err := aim(t, ".", name).Seen(); err != ErrHidden {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := aim(t, tr.Path, "beside").Seen(); err != nil {
		t.Errorf("beside it: %v", err)
	}
}

// TestTheTargetKeepsItsNumber deletes the file that was looked at and makes another one with
// its name: that one cannot have its inode number, which a filesystem that records no time of
// making would take for the same file. The one that was looked at is held until then.
func TestTheTargetKeepsItsNumber(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	for range 20 {
		if err := os.WriteFile(path, []byte("first"), 0o600); err != nil {
			t.Fatal(err)
		}
		target := aim(t, dir, "file")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("second"), 0o600); err != nil {
			t.Fatal(err)
		}
		var st unix.Stat_t
		if err := unix.Stat(path, &st); err != nil {
			t.Fatal(err)
		}
		if st.Ino == target.Entry.Ino {
			t.Fatalf("the new file has the number %d of the one looked at", st.Ino)
		}
		// Deleting lets it go, so that its space comes back.
		if target.Delete(t.Context(), Watcher{Gone: func(func() string, int64) {}, Left: func(string, error) {}}) || target.self >= 0 {
			t.Fatalf("deleted another file, or still held: %d", target.self)
		}
		target.Close()
		os.Remove(path)
	}
	// The one that is deleted is held until it is gone.
	if err := os.WriteFile(path, []byte("third"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := aim(t, dir, "file")
	held := false
	if !target.Delete(t.Context(), Watcher{Gone: func(func() string, int64) { held = target.self >= 0 }, Left: func(string, error) {}}) || !held || target.self >= 0 {
		t.Errorf("held while it was deleted: %v, after: %d", held, target.self)
	}
}
