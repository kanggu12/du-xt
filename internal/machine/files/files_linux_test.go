package files

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// systems are the ways the reader can work, by what the kernel offers.
var systems = []struct {
	name               string
	noStatx, noOpenat2 bool
}{
	{"with statx and openat2", false, false},
	{"without either", true, true},
}

// on opens a top as if the kernel had no more than the given calls.
func on(t *testing.T, path string, o Options, noStatx, noOpenat2 bool) *Top {
	t.Helper()
	top, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(top.Close)
	top.noStatx = top.noStatx || noStatx
	top.noOpenat2.Store(noOpenat2)
	return top
}

// read collects a folder by name.
func read(t *testing.T, r *Reader, path string) map[string]tree.Entry {
	t.Helper()
	found := map[string]tree.Entry{}
	here, err := r.Read(Place{Path: path}, nil, func(e tree.Entry, err error) bool {
		if err != nil {
			t.Errorf("%q: %v", e.Name, err)
		}
		name := string(e.Name)
		e.Name = nil
		if _, twice := found[name]; twice {
			t.Errorf("%q came twice", name)
		}
		found[name] = e
		return true
	})
	here.Keep(0)
	if err != nil {
		t.Errorf("%q: %v", path, err)
	}
	return found
}

func TestReadGivesWhatLstatDoes(t *testing.T) {
	tr := fstree.New(t)
	tr.File("file", 70_000)
	tr.Link("file", "linked")
	tr.Resize("sparse", 1<<40)
	tr.Symlink("file", "link")
	tr.Pipe("pipe")
	tr.Dir("folder/below")
	tr.File("new\nline", 1)
	tr.File("\xff", 1)
	// Owners other than the test's, where it may give them, so that an owner
	// left out shows: root owns nothing here then.
	if os.Geteuid() == 0 {
		for i, name := range []string{"file", "link", "folder"} {
			if err := os.Lchown(filepath.Join(tr.Path, name), 1000+i, 2000+i); err != nil {
				t.Fatal(err)
			}
		}
	}
	// More names than one call returns.
	for i := range 3000 {
		tr.File(fmt.Sprintf("%0100d", i), 0)
	}
	tr.Settle()
	for _, s := range systems {
		t.Run(s.name, func(t *testing.T) {
			got := read(t, on(t, tr.Path, Options{}, s.noStatx, s.noOpenat2).Reader(), "")
			names, err := os.ReadDir(tr.Path)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(names) {
				t.Errorf("%d names, want %d", len(got), len(names))
			}
			for _, d := range names {
				fi, err := os.Lstat(filepath.Join(tr.Path, d.Name()))
				if err != nil {
					t.Fatal(err)
				}
				st := fi.Sys().(*syscall.Stat_t)
				want := tree.Entry{Folder: fi.IsDir(), Dev: uint64(st.Dev), Ino: st.Ino, Links: uint64(st.Nlink), Disk: st.Blocks * 512, UID: st.Uid, GID: st.Gid}
				if fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
					want.Length = fi.Size()
				}
				if e := got[d.Name()]; e.Dev != want.Dev || e.Ino != want.Ino || e.Links != want.Links || e.Disk != want.Disk || e.Length != want.Length || e.Folder != want.Folder || e.UID != want.UID || e.GID != want.GID {
					t.Errorf("%q: %+v, want %+v", d.Name(), e, want)
				}
			}
		})
	}
}

func TestDeepFoldersAreRead(t *testing.T) {
	tr := fstree.New(t)
	// Several times longer than the path of one call.
	deep := strings.TrimSuffix(strings.Repeat(strings.Repeat("d", 200)+"/", 60), "/")
	tr.File(deep+"/bottom", 5000)
	for _, s := range systems {
		t.Run(s.name, func(t *testing.T) {
			if got := read(t, on(t, tr.Path, Options{}, s.noStatx, s.noOpenat2).Reader(), deep); got["bottom"].Length != 5000 {
				t.Errorf("found %v", got)
			}
		})
	}
}

func TestALinkInThePathIsNotFollowed(t *testing.T) {
	tr := fstree.New(t)
	tr.File("outside/secret/file", 1)
	tr.Dir("top/a")
	// As if a folder had been replaced by a link after its name was read.
	tr.Symlink("../../outside", "top/a/b")
	for _, s := range systems {
		t.Run(s.name, func(t *testing.T) {
			r := on(t, filepath.Join(tr.Path, "top"), Options{}, s.noStatx, s.noOpenat2).Reader()
			for _, p := range []string{"a/b", "a/b/secret"} {
				here, _ := r.Read(Place{Path: p}, nil, func(e tree.Entry, _ error) bool {
					t.Errorf("%s: read %q behind the link", p, e.Name)
					return true
				})
				here.Keep(0)
			}
		})
	}
}

func TestWhatIsDeletedDuringTheScanIsLeftOut(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a", 1)
	tr.File("b", 1)
	r := on(t, tr.Path, Options{}, false, false).Reader()
	// skip is called after the name was read and before it is measured.
	skip := func(name []byte) bool {
		if string(name) == "b" {
			if err := os.Remove(filepath.Join(tr.Path, "b")); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	var got []string
	here, err := r.Read(Place{}, skip, func(e tree.Entry, err error) bool {
		got = append(got, fmt.Sprint(string(e.Name), err))
		return true
	})
	if err != nil || len(got) != 1 || got[0] != "a<nil>" {
		t.Errorf("found %q (%v), want only a", got, err)
	}
	here.Keep(0)
}

// names lists a folder and the places of the folders in it.
func names(t *testing.T, r *Reader, at Place) (list []string, in []Place, err error) {
	t.Helper()
	here, err := r.Read(at, nil, func(e tree.Entry, err error) bool {
		if err != nil {
			t.Errorf("%q: %v", e.Name, err)
		}
		list = append(list, string(e.Name))
		if e.Folder {
			in = append(in, Place{Path: strings.TrimPrefix(at.Path+"/"+string(e.Name), "/"), Name: string(e.Name), File: e.File()})
		}
		return true
	})
	for i := range in {
		in[i].In = here
	}
	here.Keep(len(in))
	return list, in, err
}

// TestAFolderIsFoundWhereItWasMoved renames folders between the reading of one and of
// those in it. With room to keep them open, each is found by the folder it is in, also when
// that left the top. Without, each is found while it is below the top, and is an error
// when it is not. A folder that was deleted is none.
func TestAFolderIsFoundWhereItWasMoved(t *testing.T) {
	tr := fstree.New(t)
	tr.File("top/a/b/c/file", 1)
	tr.File("top/a/b/gone/file", 1)
	at := func(p string) string { return filepath.Join(tr.Path, p) }
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	top := on(t, at("top"), Options{}, false, false)
	r := top.Reader()
	_, in, err := names(t, r, Place{})
	do(err)
	a := in[0]
	// Renamed in the folder it is in, which is looked through for it.
	do(os.Rename(at("top/a"), at("top/a2")))
	_, in, err = names(t, r, a)
	if err != nil || len(in) != 1 {
		t.Fatalf("a folder with another name: %v, %v", in, err)
	}
	b := in[0]
	// Renamed above, and out of the top altogether: it is still read from a.
	do(os.Rename(at("top/a2"), at("elsewhere")))
	_, in, err = names(t, r, b)
	if err != nil || len(in) != 2 {
		t.Fatalf("a folder that moved along: %v, %v", in, err)
	}
	for _, p := range in {
		if p.Name == "gone" {
			do(os.RemoveAll(at("elsewhere/b/gone")))
		}
		list, _, err := names(t, r, p)
		if want := map[string]int{"c": 1, "gone": 0}[p.Name]; err != nil || len(list) != want {
			t.Errorf("%s: %q, %v", p.Name, list, err)
		}
	}

	// The same with no room: the path is all there is.
	do(os.Rename(at("elsewhere"), at("top/a")))
	tr.File("top/a/b/gone/file", 1)
	top.room.Store(0)
	top.later = 0
	_, in, err = names(t, r, Place{})
	do(err)
	_, in, err = names(t, r, in[0])
	do(err)
	b = in[0]
	_, in, err = names(t, r, b)
	if err != nil || len(in) != 2 {
		t.Fatalf("by path: %v, %v", in, err)
	}
	for _, p := range in {
		if p.Name == "gone" {
			do(os.RemoveAll(at("top/a/b/gone")))
			if list, _, err := names(t, r, p); err != nil || list != nil {
				t.Errorf("a deleted folder: %q, %v", list, err)
			}
		}
	}
	// Where the path leads nowhere, or to a link, the way is looked for from the top.
	do(os.Rename(at("top/a"), at("top/a2")))
	if list, _, err := names(t, r, b); err != nil || len(list) != 1 {
		t.Errorf("a path that leads nowhere: %q, %v", list, err)
	}
	do(os.Symlink("a2", at("top/a")))
	if list, _, err := names(t, r, b); err != nil || len(list) != 1 {
		t.Errorf("a link in the path: %q, %v", list, err)
	}
	// Out of the top altogether, it may be anywhere.
	do(os.Rename(at("top/a2"), at("elsewhere")))
	if list, _, err := names(t, r, b); err != ErrMoved {
		t.Errorf("a folder that left: %q, %v", list, err)
	}
}

func TestOpenTheTop(t *testing.T) {
	tr := fstree.New(t)
	tr.File("folder/file", 10)
	tr.Symlink("folder", "link")
	tr.Symlink("nowhere", "broken")
	for _, c := range []struct {
		path   string
		follow bool
		folder bool
		err    error
	}{
		{"folder", false, true, nil},
		{"folder/file", false, false, nil},
		// A link is measured itself, unless told otherwise or written with a
		// slash behind it.
		{"link", false, false, nil},
		{"link", true, true, nil},
		{"link/", false, true, nil},
		{"broken", false, false, nil},
		{"broken", true, false, syscall.ENOENT},
		{"gone", false, false, syscall.ENOENT},
		{"folder/file/", false, false, syscall.ENOTDIR},
	} {
		top, err := Open(tr.Path+"/"+c.path, Options{Follow: c.follow})
		if !errors.Is(err, c.err) {
			t.Errorf("%s, follow %v: error %v, want %v", c.path, c.follow, err, c.err)
		}
		if err != nil {
			continue
		}
		if top.Entry.Folder != c.folder || top.Refused != nil {
			t.Errorf("%s, follow %v: folder %v (%v), want %v", c.path, c.follow, top.Entry.Folder, top.Refused, c.folder)
		}
		top.Close()
	}
}

func TestNumbersTooLargeAreBelowZero(t *testing.T) {
	e := entry(syscall.S_IFREG, 1, 2, 1, 1<<63, 1<<60)
	if e.Length != -1 || e.Disk != -1 {
		t.Errorf("length %d and disk %d, want -1", e.Length, e.Disk)
	}
	for _, c := range []struct {
		disk, length uint64
		want         bool
	}{
		{1 << 40, 0, false},
		// As seen on a Windows drive in WSL.
		{27866495147377152, 348, true},
		{8094949907740455936, 384, true},
		// A file can take more than it is long, and one this large may be real.
		{2 << 50, 1 << 50, false},
		{2 << 50, 1 << 30, true},
		{1 << 61, 1 << 61, true},
	} {
		if got := entry(syscall.S_IFREG, 1, 2, 1, c.length, c.disk/512).Disk < 0; got != c.want {
			t.Errorf("%d on disk, %d long: impossible %v", c.disk, c.length, got)
		}
	}
}

// TestABirthThatCannotBeIsNone reads the times of a file whose birth is at the start of
// 1970, as a clock that was not set gives it. Its last change says when it came.
func TestABirthThatCannotBeIsNone(t *testing.T) {
	r := Reader{top: &Top{opts: Options{Times: true}}}
	r.info.Mask = unix.STATX_BTIME
	r.info.Mtime.Sec, r.info.Ctime.Sec = 100, 2000
	if e := r.entry(); e.Born != 0 || e.Written != 2000e9 {
		t.Errorf("born %d, written %d", e.Born, e.Written)
	}
	r.info.Btime.Sec = 1500
	if e := r.entry(); e.Born != 1500e9 || e.Written != 100e9 {
		t.Errorf("born %d, written %d", e.Born, e.Written)
	}
}

func TestReadClosesWhatItOpens(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/b/c/file", 1)
	open := func() int {
		names, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skip(err)
		}
		return len(names)
	}
	for _, s := range systems {
		r := on(t, tr.Path, Options{OneFilesystem: true}, s.noStatx, s.noOpenat2).Reader()
		before := open()
		for range 20 {
			read(t, r, "a/b/c")
			here, _ := r.Read(Place{Path: "a/b/gone"}, nil, nil)
			here.Keep(0)
		}
		if after := open(); after != before {
			t.Errorf("%s: %d files open, %d before", s.name, after, before)
		}
	}
}

func TestReadStopsWhenToldTo(t *testing.T) {
	tr := fstree.New(t)
	for i := range 10 {
		tr.File(fmt.Sprint(i), 1)
	}
	n := 0
	here, err := on(t, tr.Path, Options{}, false, false).Reader().Read(Place{}, nil, func(tree.Entry, error) bool {
		n++
		return n < 3
	})
	here.Keep(0)
	if err != nil || n != 3 {
		t.Errorf("read %d names (%v), want 3", n, err)
	}
}

func TestTimesAreReadOnlyWhenAskedFor(t *testing.T) {
	tr := fstree.New(t)
	tr.File("file", 10)
	written := time.Date(2001, 2, 3, 4, 5, 6, 7, time.UTC)
	tr.Touch("file", written)
	tr.Settle()
	for _, s := range systems {
		t.Run(s.name, func(t *testing.T) {
			if e := read(t, on(t, tr.Path, Options{}, s.noStatx, s.noOpenat2).Reader(), "")["file"]; e.Born != 0 || e.Written != 0 {
				t.Errorf("times without asking: %d, %d", e.Born, e.Written)
			}
			e := read(t, on(t, tr.Path, Options{Times: true}, s.noStatx, s.noOpenat2).Reader(), "")["file"]
			// Without a birth, the change of the time is the last change.
			if s.noStatx != (e.Written != written.UnixNano()) {
				t.Errorf("written %d, set to %d", e.Written, written.UnixNano())
			}
			// The file was made just now. Without statx nobody says when.
			if born := time.Unix(0, e.Born); s.noStatx != (e.Born == 0) || (e.Born != 0 && time.Since(born) > time.Minute) {
				t.Errorf("born %v", born)
			}
		})
	}
}

// TestALongScanMakesRoomForMoreFolders keeps more folders open than there is room for
// at first: the rest are opened by their paths, and after a while there is more room.
func TestALongScanMakesRoomForMoreFolders(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("a/b")
	top := on(t, tr.Path, Options{}, false, false)
	if top.later <= 0 {
		t.Skip("this process may not open more files")
	}
	r := top.Reader()
	_, in, err := names(t, r, Place{})
	if err != nil {
		t.Fatal(err)
	}
	// keep reads the folder again and again, and leaves it open each time.
	keep := func(n int) (kept []*Folder) {
		for range n {
			here, err := r.Read(Place{Path: "a", Name: "a", File: in[0].File, In: in[0].In}, nil, func(tree.Entry, error) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			here.Keep(1)
			kept = append(kept, here)
		}
		return kept
	}
	all := keep(fewKept + 5)
	if top.room.Load() != 0 || all[fewKept-1].fd < 0 || all[fewKept].fd >= 0 {
		t.Errorf("room for %d more, the last two at %d and %d", top.room.Load(), all[fewKept-1].fd, all[fewKept].fd)
	}
	if top.grown.Load() {
		t.Error("a short scan made more room")
	}
	top.opened = top.opened.Add(-2 * shortScan)
	all = append(all, keep(1)...)
	for wait := 0; top.room.Load() == 0; wait++ {
		if wait > 5000 {
			t.Fatal("no more room")
		}
		time.Sleep(time.Millisecond)
	}
	all = append(all, keep(3)...)
	if last := all[len(all)-1]; last.fd < 0 {
		t.Error("the folder was not kept open with room for it")
	}
	for _, f := range all {
		f.Leave()
	}
	if got := top.room.Load(); got != top.later+fewKept {
		t.Errorf("room for %d after all were left, want %d", got, top.later+fewKept)
	}
}

// TestALargeFolderIsSharedOut reads a folder of several buffers with helpers and without:
// the same names with the same answers in the same order, and never more at work than
// there are readers.
func TestALargeFolderIsSharedOut(t *testing.T) {
	tr := fstree.New(t)
	for i := range 9000 {
		tr.File(fmt.Sprintf("a-name-that-is-not-too-short-%05d", i), int64(i%5)*1000)
	}
	tr.Dir("folder")
	tr.Settle()
	for _, s := range systems {
		t.Run(s.name, func(t *testing.T) {
			list := func(readers int, stop int) (all []tree.Entry) {
				top := on(t, tr.Path, Options{Readers: readers, Times: true}, s.noStatx, s.noOpenat2)
				skip := func(name []byte) bool { return strings.HasSuffix(string(name), "7") }
				here, err := top.Reader().Read(Place{}, skip, func(e tree.Entry, err error) bool {
					if err != nil {
						t.Errorf("%q: %v", e.Name, err)
					}
					if n := top.busy.Load(); int(n) > max(readers, 1) {
						t.Errorf("%d at work, and %d readers", n, readers)
					}
					e.Name = bytes.Clone(e.Name)
					all = append(all, e)
					return len(all) != stop
				})
				here.Keep(0)
				if err != nil {
					t.Error(err)
				}
				if n := top.busy.Load(); n != 0 {
					t.Errorf("%d still at work", n)
				}
				return all
			}
			alone, helped := list(1, 0), list(8, 0)
			if len(alone) != 9000-900+1 || len(helped) != len(alone) {
				t.Fatalf("%d names alone and %d with helpers", len(alone), len(helped))
			}
			for i := range alone {
				if !reflect.DeepEqual(alone[i], helped[i]) {
					t.Fatalf("name %d: %+v, with helpers %+v", i, alone[i], helped[i])
				}
			}
			// Stopped in the middle of a buffer that was shared out.
			if got := list(8, 5000); len(got) != 5000 {
				t.Errorf("stopped after %d names, want 5000", len(got))
			}
		})
	}
}

// TestFoldersThatChangePlacesAreNotMixedUp gives folders the names of others between the
// reading of the folder they are in and their own: two change places, one takes the place
// of one that is deleted, and more than a few get new names. With room to keep the folder
// open and without, each is read once, as the one whose name was listed.
func TestFoldersThatChangePlacesAreNotMixedUp(t *testing.T) {
	for _, room := range []int64{fewKept, 0} {
		tr := fstree.New(t)
		for _, d := range []string{"a", "b", "new", "old"} {
			tr.File("top/in/"+d+"/of-"+d, 1)
		}
		for i := range 30 {
			tr.File(fmt.Sprintf("top/in/many%02d/of-many%02d", i, i), 1)
		}
		at := func(p string) string { return filepath.Join(tr.Path, "top/in", p) }
		do := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		top := on(t, filepath.Join(tr.Path, "top"), Options{}, false, false)
		top.room.Store(room)
		top.later = 0
		r := top.Reader()
		_, in, err := names(t, r, Place{})
		do(err)
		_, in, err = names(t, r, in[0])
		do(err)
		do(os.Rename(at("a"), at("x")))
		do(os.Rename(at("b"), at("a")))
		do(os.Rename(at("x"), at("b")))
		do(os.RemoveAll(at("old")))
		do(os.Rename(at("new"), at("old")))
		for i := range 30 {
			do(os.Rename(at(fmt.Sprintf("many%02d", i)), at(fmt.Sprintf("moved%02d", i))))
		}
		for _, p := range in {
			list, _, err := names(t, r, p)
			want := []string{"of-" + p.Name}
			if p.Name == "old" {
				want = nil
			}
			if err != nil || !slices.Equal(list, want) {
				t.Errorf("room %d, %s: %q, %v", room, p.Name, list, err)
			}
		}
	}
}

// TestLookingForFoldersHasAnEnd spends the time there is for it: what is not found then may
// be anywhere, and is no longer taken for deleted.
func TestLookingForFoldersHasAnEnd(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("a")
	top := on(t, tr.Path, Options{}, false, false)
	r := top.Reader()
	_, in, err := names(t, r, Place{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(tr.Path, "a"), filepath.Join(tr.Path, "b")); err != nil {
		t.Fatal(err)
	}
	top.searched.Store(int64(time.Hour))
	if list, _, err := names(t, r, in[0]); err != ErrMoved {
		t.Errorf("%q, %v", list, err)
	}
	// There is as much for each reader that may be at work, and only for those.
	top.opts.Readers = 1000
	top.searched.Store(int64(10 * time.Second))
	top.Most(1)
	if list, _, err := names(t, r, in[0]); err != ErrMoved {
		t.Errorf("%q, %v", list, err)
	}
	top.Most(0)
	if list, _, err := names(t, r, in[0]); err != nil {
		t.Errorf("%q, %v", list, err)
	}
}

// TestAFolderDeletedInABusyOneIsNoError deletes folders of a large one in which another program
// makes and deletes files all the time. Every list of it has changed by its end, and none has them.
func TestAFolderDeletedInABusyOneIsNoError(t *testing.T) {
	tr := fstree.New(t)
	for i := range 4000 {
		tr.Dir(fmt.Sprintf("a-name-that-is-not-too-short-%05d", i))
	}
	r := on(t, tr.Path, Options{}, false, false).Reader()
	_, in, err := names(t, r, Place{})
	if err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		at := filepath.Join(tr.Path, "busy")
		for {
			select {
			case <-stop:
				return
			default:
			}
			if err := errors.Join(os.WriteFile(at, nil, 0o600), os.Remove(at)); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for _, at := range in[:20] {
		if err := os.Remove(filepath.Join(tr.Path, at.Path)); err != nil {
			t.Error(err)
		}
		// A slow machine would reach the limit for all of them together.
		r.top.searched.Store(0)
		if list, _, err := names(t, r, at); err != nil || len(list) != 0 {
			t.Errorf("%q, %v", list, err)
		}
	}
	close(stop)
	<-done
}

// TestAStoppedReaderGivesWhatItHas stops a reader in the middle of a large folder whose
// names are shared out.
func TestAStoppedReaderGivesWhatItHas(t *testing.T) {
	tr := fstree.New(t)
	for i := range 6000 {
		tr.File(fmt.Sprintf("a-name-that-is-not-too-short-%05d", i), 0)
	}
	top := on(t, tr.Path, Options{Readers: 4}, false, false)
	n := 0
	here, err := top.Reader().Read(Place{}, nil, func(tree.Entry, error) bool {
		if n++; n == 3000 {
			top.Stop()
		}
		return !top.stopped.Load()
	})
	here.Keep(0)
	// The answers that were there are passed on after the stop, and no more are
	// asked for.
	if err != ErrStopped || n <= 3000 || n >= 6000 {
		t.Errorf("%d names, %v", n, err)
	}
}

// TestAFolderWithANewNumberIsStillTheOne takes a folder that tells another number than when
// its name was read. Where the list of names has that number as well, it is another folder.
// Where the list has a third one, numbers mean nothing, and it is read.
func TestAFolderWithANewNumberIsStillTheOne(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 1)
	top := on(t, tr.Path, Options{}, false, false)
	r := top.Reader()
	_, in, err := names(t, r, Place{})
	if err != nil {
		t.Fatal(err)
	}
	at, number := in[0], in[0].File.Ino
	at.File.Ino = 1
	for _, c := range []struct {
		listed uint64
		want   bool
	}{{number, false}, {number + 1, true}} {
		fd, err := r.renumbered(top.fd, at, c.listed)
		if (fd >= 0) != c.want || err != nil {
			t.Errorf("the list has %d and the folder %d: %d, %v", c.listed, number, fd, err)
		}
		if fd >= 0 {
			unix.Close(fd)
		}
	}
	// Replaced by a file, or gone, it is none.
	if err := os.RemoveAll(filepath.Join(tr.Path, "a")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if fd, err := r.renumbered(top.fd, at, number+1); fd >= 0 || err != nil {
			t.Errorf("%d, %v", fd, err)
		}
		tr.File("a", 1)
	}
}
