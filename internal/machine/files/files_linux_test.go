package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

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
	err := r.Read(path, nil, func(e tree.Entry, err error) bool {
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
				_ = r.Read(p, nil, func(e tree.Entry, _ error) bool {
					t.Errorf("%s: read %q behind the link", p, e.Name)
					return true
				})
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
	err := r.Read("", skip, func(e tree.Entry, err error) bool {
		got = append(got, fmt.Sprint(string(e.Name), err))
		return true
	})
	if err != nil || len(got) != 1 || got[0] != "a<nil>" {
		t.Errorf("found %q (%v), want only a", got, err)
	}
	if got := read(t, r, "never/there"); len(got) != 0 {
		t.Errorf("found %v in a folder that is gone", got)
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
			_ = r.Read("a/b/gone", nil, nil)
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
	err := on(t, tr.Path, Options{}, false, false).Reader().Read("", nil, func(tree.Entry, error) bool {
		n++
		return n < 3
	})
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
