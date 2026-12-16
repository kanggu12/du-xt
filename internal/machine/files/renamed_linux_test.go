package files

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// passes reads the top and counts how often each file and folder came, by its inode number. The
// callbacks are called before a name is measured and after it.
func passes(t *testing.T, r *Reader, before, after func(name string)) map[uint64]int {
	t.Helper()
	came := map[uint64]int{}
	here, err := r.Read(Place{}, func(name []byte) bool {
		before(string(name))
		return false
	}, func(e tree.Entry, err error) bool {
		if err != nil {
			t.Errorf("%q: %v", e.Name, err)
		}
		came[e.Ino]++
		after(string(e.Name))
		return true
	})
	here.Keep(0)
	if err != nil {
		t.Error(err)
	}
	return came
}

// once reports everything in a folder that did not come once.
func once(t *testing.T, at string, came map[uint64]int) {
	t.Helper()
	list, err := os.ReadDir(at)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		var st unix.Stat_t
		if err := unix.Lstat(filepath.Join(at, e.Name()), &st); err != nil {
			t.Fatal(err)
		}
		if came[st.Ino] != 1 {
			t.Errorf("%q came %d times", e.Name(), came[st.Ino])
		}
		delete(came, st.Ino)
	}
	if len(came) > 0 {
		t.Errorf("%d more came, such as what is not there", len(came))
	}
}

// TestWhatIsRenamedWhileItIsReadCountsOnce renames the files and folders of a small folder right
// before each is measured, once more while the names are read again, and right after it.
func TestWhatIsRenamedWhileItIsReadCountsOnce(t *testing.T) {
	for _, s := range systems {
		for _, when := range []string{"before", "after", "twice"} {
			t.Run(s.name+", "+when, func(t *testing.T) {
				tr := fstree.New(t)
				for i := range 10 {
					tr.File(fmt.Sprintf("file%d", i), 5000)
					tr.File(fmt.Sprintf("folder%d/in", i), 5000)
				}
				// Each name has a mark more after it.
				times := 1
				if when == "twice" {
					times = 2
				}
				rename := func(name string) {
					if strings.Count(name, "-") == times {
						return
					}
					if err := os.Rename(filepath.Join(tr.Path, name), filepath.Join(tr.Path, name+"-")); err != nil {
						t.Error(err)
					}
				}
				never := func(string) {}
				before, after := rename, never
				if when == "after" {
					before, after = never, rename
				}
				once(t, tr.Path, passes(t, on(t, tr.Path, Options{}, s.noStatx, false).Reader(), before, after))
			})
		}
	}
}

// TestAnotherNameOfAFileIsNoOtherFile takes one of two names of a file away after the other one
// was measured, as a program does that writes beside a file and puts it in place by a link. What
// is left is the one that was counted.
func TestAnotherNameOfAFileIsNoOtherFile(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a", 5000)
	tr.Link("a", "b")
	first := ""
	came := passes(t, on(t, tr.Path, Options{}, false, false).Reader(), func(name string) {
		if first == "" {
			first = name
		} else if err := os.Remove(filepath.Join(tr.Path, name)); err != nil {
			t.Error(err)
		}
	}, func(string) {})
	once(t, tr.Path, came)
}

// TestSomethingRenamedAllTheTimeIsSaidToBeMissing renames a folder whenever it is looked at.
func TestSomethingRenamedAllTheTimeIsSaidToBeMissing(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("a")
	n, at := 0, "a"
	var got []error
	here, err := on(t, tr.Path, Options{}, false, false).Reader().Read(Place{}, func(name []byte) bool {
		n++
		to := fmt.Sprint("a", n)
		if err := os.Rename(filepath.Join(tr.Path, at), filepath.Join(tr.Path, to)); err != nil {
			t.Error(err)
		}
		at = to
		return false
	}, func(e tree.Entry, err error) bool {
		if !e.Folder {
			t.Errorf("%q is no folder", e.Name)
		}
		got = append(got, err)
		return true
	})
	here.Keep(0)
	if err != nil || len(got) != 1 || got[0] != ErrMoved || n <= rounds {
		t.Errorf("%v, %v after %d names", got, err, n)
	}
}

// TestSomethingRenamedManyTimesIsFound renames a folder the first dozen times it is looked at.
func TestSomethingRenamedManyTimesIsFound(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("a")
	n, at := 0, "a"
	came := passes(t, on(t, tr.Path, Options{}, false, false).Reader(), func(string) {
		if n++; n > 12 {
			return
		}
		to := fmt.Sprint("a", n)
		if err := os.Rename(filepath.Join(tr.Path, at), filepath.Join(tr.Path, to)); err != nil {
			t.Error(err)
		}
		at = to
	}, func(string) {})
	once(t, tr.Path, came)
}

// TestWhatIsNewIsNotOneRenamed makes a folder in a large one once all of it was measured. Looking
// for what was renamed meanwhile finds it, and it was not there when the scan came by.
func TestWhatIsNewIsNotOneRenamed(t *testing.T) {
	const all = 3000
	tr := fstree.New(t)
	for i := range all {
		tr.Dir(fmt.Sprintf("a-folder-with-a-name-that-is-long-%05d", i))
	}
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, tr.Path, 0, unix.STATX_BTIME, &st); err != nil || st.Mask&unix.STATX_BTIME == 0 {
		t.Skip("this filesystem does not tell when a folder was made")
	}
	n := 0
	came := passes(t, on(t, tr.Path, Options{}, false, false).Reader(), func(string) {}, func(string) {
		if n++; n == all {
			// The times of files go in steps.
			time.Sleep(slack)
			if err := os.Mkdir(filepath.Join(tr.Path, "new"), 0o700); err != nil {
				t.Error(err)
			}
		}
	})
	if len(came) != all || n != all {
		t.Errorf("%d came, and %d in all", len(came), n)
	}
}

// TestFoldersOfALargeFolderCountOnce renames some of the folders in one whose names take several
// buffers, at any time: those that were not read yet can get a place that was, and those that
// were one that comes later. Files there are found by what they were when they were measured.
func TestFoldersOfALargeFolderCountOnce(t *testing.T) {
	const all = 8000
	tr := fstree.New(t)
	for i := range all {
		tr.Dir(fmt.Sprintf("a-folder-with-a-name-that-is-long-%05d", i))
	}
	for i := range 3 {
		tr.File(fmt.Sprintf("large%d", i), 3*worth)
	}
	for _, readers := range []int{1, 4} {
		for seed := range uint64(5) {
			random := rand.New(rand.NewPCG(seed, 9))
			now := map[string]string{}
			var known []string
			list, err := os.ReadDir(tr.Path)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range list {
				if e.IsDir() {
					known = append(known, e.Name())
				}
			}
			n := 0
			some := func(string) {
				if n++; n%50 != 0 {
					return
				}
				i := random.IntN(len(known))
				to := fmt.Sprintf("a-folder-renamed-%d-%d-%d", readers, seed, n)
				if err := os.Rename(filepath.Join(tr.Path, known[i]), filepath.Join(tr.Path, to)); err != nil {
					t.Error(err)
				}
				now[known[i]], known[i] = to, to
			}
			came := passes(t, on(t, tr.Path, Options{Readers: readers}, false, false).Reader(), some, some)
			if len(now) < 100 {
				t.Errorf("only %d were renamed", len(now))
			}
			once(t, tr.Path, came)
		}
	}
}

// TestNamesOfOneFileAreNotOneRenamed reads a folder that changed meanwhile and has a file by two
// names. Each of these counts, as the space is freed only with both. A file with one name came a
// second time by the one it has now.
func TestNamesOfOneFileAreNotOneRenamed(t *testing.T) {
	for links, want := range map[uint64]bool{1: true, 2: false} {
		r := Reader{listing: listing{parts: 2, changed: true}}
		e := tree.Entry{Ino: 5, Links: links, Disk: worth}
		if r.twice(&Folder{}, 5, false, &e) {
			t.Errorf("%d names: the first one was there before", links)
		}
		if got := r.twice(&Folder{}, 5, false, &e); got != want {
			t.Errorf("%d names: the second one %v, want %v", links, got, want)
		}
	}
}

// TestMadeUpNumbersAreNoOtherFolders has a filesystem as FAT: it makes up a number for a folder that
// nobody asked about yet, and has the folder's own one in the list from then on. And the top of
// another filesystem has the same number as many others.
func TestMadeUpNumbersAreNoOtherFolders(t *testing.T) {
	r := Reader{listing: listing{parts: 1}}
	if r.twice(&Folder{}, 1000, true, &tree.Entry{Ino: 7, Folder: true}) || !r.listing.has(7) {
		t.Error("the folder is not known by its own number")
	}
	if r.twice(&Folder{}, 1001, true, &tree.Entry{Ino: 2, Dev: 1, Folder: true}) || r.listing.has(2) || !r.listing.has(1001^elsewhere) {
		t.Error("the number of another filesystem is taken for one here")
	}
	// What a program of FUSE gives no number for says nothing of anything.
	if r.twice(&Folder{}, unknown, true, &tree.Entry{Ino: 8, Folder: true}) || len(r.listing.others) != 1 {
		t.Errorf("%v have the name of another one", r.listing.others)
	}
}

// TestAListWithOtherNumbersCountsOnce scans an overlay of two filesystems, where folders have the
// numbers of the lower one in the list, while something is made and deleted in it, and another
// folder is renamed.
func TestAListWithOtherNumbersCountsOnce(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	low, up, at := apart.Disk(t), apart.Disk(t), t.TempDir()
	for _, many := range []int{20, 3000} {
		for i := range many {
			if err := os.MkdirAll(filepath.Join(low, fmt.Sprintf("%d/a-name-that-is-not-too-short-%05d", many, i)), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := errors.Join(os.Mkdir(filepath.Join(up, "up"), 0o700), os.Mkdir(filepath.Join(up, "work"), 0o700)); err != nil {
		t.Fatal(err)
	}
	options := fmt.Sprintf("lowerdir=%s,upperdir=%s/up,workdir=%[2]s/work,xino=off,userxattr", low, up)
	if err := unix.Mount("overlay", at, "overlay", 0, options); err != nil {
		t.Skipf("no overlay: %v", err)
	}
	defer unix.Unmount(at, unix.MNT_DETACH)
	for _, many := range []int{20, 3000} {
		dir := filepath.Join(at, fmt.Sprint(many))
		made, moved := filepath.Join(dir, "made"), filepath.Join(dir, "moved")
		if err := os.Mkdir(made, 0o700); err != nil {
			t.Fatal(err)
		}
		renamed := false
		once(t, dir, passes(t, on(t, dir, Options{}, false, false).Reader(), func(name string) {
			busy := filepath.Join(dir, "busy")
			if err := errors.Join(os.Mkdir(busy, 0o700), os.Remove(busy)); err != nil {
				t.Error(err)
			}
			if name == "made" && !renamed {
				renamed = true
				// Older kernels do not rename folders there for everybody.
				if err := os.Rename(made, moved); err != nil && !errors.Is(err, unix.EXDEV) {
					t.Error(err)
				}
			}
		}, func(string) {}))
	}
}

// TestATimeToComeSaysNothing asks about what was made after a moment, and by a clock that was ahead.
func TestATimeToComeSaysNothing(t *testing.T) {
	now := time.Now()
	r := Reader{top: &Top{}}
	r.info.Mask = unix.STATX_BTIME
	for after, want := range map[time.Duration]bool{-2 * time.Minute: false, -30 * time.Second: true, time.Hour: false} {
		r.info.Btime.Sec = now.Add(after).Unix()
		if got := r.bornAfter(now.Add(-time.Minute)); got != want {
			t.Errorf("made %v from now: %v", after, got)
		}
	}
}

// TestWhatLostItsNameToAnotherIsFound gives the name of something to something else, right before it
// is measured: as for a log that is rotated, for a new version of a service that is put in place,
// and for two that change places. All are in a small folder and in a large one.
func TestWhatLostItsNameToAnotherIsFound(t *testing.T) {
	for _, many := range []int{5, 3000} {
		for what, change := range map[string]func(name, next string) error{
			"rotated": func(name, _ string) error {
				return errors.Join(os.Rename(name, name+".1"), os.Mkdir(name, 0o700))
			},
			"put in place": func(name, next string) error {
				return errors.Join(os.Rename(name, name+".1"), os.Rename(next, name))
			},
			"changed": func(name, next string) error {
				return errors.Join(os.Rename(name, name+".1"), os.Rename(next, name), os.Rename(name+".1", next))
			},
		} {
			for _, at := range []string{"first", "second"} {
				t.Run(fmt.Sprintf("%s, the %s of %d", what, at, many), func(t *testing.T) {
					tr := fstree.New(t)
					for i := range many {
						tr.Dir(fmt.Sprintf("a-name-that-is-not-too-short-%05d", i))
					}
					last := ""
					n := 0
					came := passes(t, on(t, tr.Path, Options{}, false, false).Reader(), func(name string) {
						// The names of the first buffer are asked one after the other.
						if n++; at == "first" && n == 1 || at == "second" && n == 2 {
							next := last
							for i := 0; next == "" || next == name; i++ {
								next = fmt.Sprintf("a-name-that-is-not-too-short-%05d", i)
							}
							if err := change(filepath.Join(tr.Path, name), filepath.Join(tr.Path, next)); err != nil {
								t.Error(err)
							}
						}
						last = name
					}, func(string) {})
					once(t, tr.Path, came)
				})
			}
		}
	}
}

// TestWhatIsMadeAndDeletedAllTheTimeIsNotMissing scans a folder in which another program makes a
// folder and deletes it, again and again. Many filesystems give it the number of the one before, as
// if that was renamed.
func TestWhatIsMadeAndDeletedAllTheTimeIsNotMissing(t *testing.T) {
	tr := fstree.New(t)
	for i := range 20 {
		tr.Dir(fmt.Sprint("stays", i))
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			at := filepath.Join(tr.Path, fmt.Sprint("comes", i%7))
			if err := errors.Join(os.Mkdir(at, 0o700), os.Remove(at)); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	missing := 0
	r := on(t, tr.Path, Options{}, false, false).Reader()
	for range 2000 {
		n := 0
		here, err := r.Read(Place{}, nil, func(e tree.Entry, err error) bool {
			if err != nil {
				missing++
			}
			if strings.HasPrefix(string(e.Name), "stays") {
				n++
			}
			return true
		})
		here.Keep(0)
		if err != nil || n != 20 {
			t.Fatalf("%d, %v", n, err)
		}
	}
	close(stop)
	<-done
	if missing > 0 {
		t.Errorf("something was said to be missing %d times", missing)
	}
}

// TestWhatMayNotBeMeasuredIsToldOnce lists a large folder in which nothing may be looked at, and
// which changes all the time.
func TestWhatMayNotBeMeasuredIsToldOnce(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	const all = 3000
	tr := fstree.New(t)
	for i := range all {
		tr.Dir(fmt.Sprintf("in/a-folder-with-a-name-that-is-long-%05d", i))
	}
	in := filepath.Join(tr.Path, "in")
	change := func() {
		if err := os.Chmod(in, 0o400); err != nil {
			t.Fatal(err)
		}
	}
	defer os.Chmod(in, 0o700)
	r := on(t, tr.Path, Options{}, false, false).Reader()
	change()
	n := 0
	here, err := r.Read(Place{Path: "in", Name: "in"}, nil, func(e tree.Entry, err error) bool {
		if !errors.Is(err, unix.EACCES) {
			t.Errorf("%q: %v", e.Name, err)
		}
		n++
		change()
		return true
	})
	here.Keep(0)
	if err != nil || n != all {
		t.Errorf("%d of %d, %v", n, all, err)
	}
}
