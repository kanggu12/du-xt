//go:build throwaway

package remove

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/machine/procs"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// look is Look for paths in a tree.
func look(t *testing.T, tr *fstree.Tree, paths ...string) *Plan {
	t.Helper()
	for i := range paths {
		paths[i] = filepath.Join(tr.Path, paths[i])
	}
	p, err := Look(t.Context(), paths, Options{}, &scan.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// there reports whether something has a name.
func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// blocks is the space of a file.
func blocks(t *testing.T, path string) int64 {
	t.Helper()
	i, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return i.Sys().(*syscall.Stat_t).Blocks * 512
}

// TestLookTouchesNothing measures folders, files and links, and then deletes what it said.
func TestLookTouchesNothing(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/one", 100_000)
	tr.File("a/sub/two", 50_000)
	tr.File("file", 30_000)
	tr.File("stays", 10)
	tr.Symlink("stays", "link")
	tr.Settle()
	p := look(t, tr, "a", "file", "link")
	for _, name := range []string{"a/one", "a/sub/two", "file", "link", "stays"} {
		if !there(filepath.Join(tr.Path, name)) {
			t.Errorf("%s went while it was looked at", name)
		}
	}
	a := blocks(t, filepath.Join(tr.Path, "a")) + blocks(t, filepath.Join(tr.Path, "a/one")) + blocks(t, filepath.Join(tr.Path, "a/sub")) + blocks(t, filepath.Join(tr.Path, "a/sub/two"))
	file, link := blocks(t, filepath.Join(tr.Path, "file")), blocks(t, filepath.Join(tr.Path, "link"))
	for i, want := range []struct {
		kind        Kind
		disk, items int64
	}{{Folder, a, 4}, {File, file, 1}, {Link, link, 1}} {
		it := p.Items[i]
		if it.Kind != want.kind || it.Sizes.Disk != ledger.Exactly(want.disk) || it.Sizes.Freed != ledger.Exactly(want.disk) || it.Sizes.Inodes != ledger.Exactly(want.items) || !it.Goes() {
			t.Errorf("%s: kind %d, %+v, %v; want %+v", it.Path, it.Kind, it.Sizes, it.Err, want)
		}
		if age := time.Since(it.Written); age < 0 || age > time.Hour {
			t.Errorf("%s was written to %v ago", it.Path, age)
		}
	}
	if p.Freed() != ledger.Exactly(a+file+link) || p.Inodes() != ledger.Exactly(6) || len(p.Disks) != 1 || p.Disks[0].Before.Size == 0 {
		t.Errorf("together %v in %v items, disks %+v", p.Freed(), p.Inodes(), p.Disks)
	}
	var now Progress
	r := p.Delete(t.Context(), &now)
	if !r.Whole() || len(r.Gone) != 3 || r.Items != 6 || r.Disk != a+file+link || now.Where() == "" {
		t.Errorf("%+v", r)
	}
	for name, want := range map[string]bool{"a": false, "file": false, "link": false, "stays": true} {
		if there(filepath.Join(tr.Path, name)) != want {
			t.Errorf("%s is there: %v", name, !want)
		}
	}
	// A plan is good for one deletion.
	tr.File("a/new", 1)
	if r := p.Delete(t.Context(), &Progress{}); r.Whole() || len(r.Gone) != 0 || !there(filepath.Join(tr.Path, "a/new")) {
		t.Errorf("a second time: %+v", r)
	}
}

// TestOneInAnotherGoesWithIt gives a folder with folders in it, in any order, and twice.
func TestOneInAnotherGoesWithIt(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/b/c/file", 5000)
	tr.File("ab/file", 5000)
	p := look(t, tr, "a/b/c", "a", "ab", "a/b", "a/")
	a := filepath.Join(tr.Path, "a")
	for i, in := range []string{a, "", "", a, a} {
		if p.Items[i].In != in || p.Items[i].Err != nil {
			t.Errorf("%s is in %q, want %q: %v", p.Items[i].Given, p.Items[i].In, in, p.Items[i].Err)
		}
	}
	if n := len(p.Going()); n != 2 || p.Inodes() != ledger.Exactly(6) {
		t.Errorf("%d go, with %v items", n, p.Inodes())
	}
	if r := p.Delete(t.Context(), &Progress{}); !r.Whole() || r.Items != 6 {
		t.Errorf("%+v", r)
	}
}

// TestWhatComesBackIsCountedTogether has files with names in two folders, and one with a name
// that stays.
func TestWhatComesBackIsCountedTogether(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/both", 80_000)
	tr.Link("a/both", "b/both")
	tr.Link("a/both", "both")
	tr.File("a/kept", 160_000)
	tr.Link("a/kept", "kept")
	tr.File("a/twice", 320_000)
	tr.Link("a/twice", "a/again")
	tr.Settle()
	size := func(name string) int64 { return blocks(t, filepath.Join(tr.Path, name)) }
	both, twice, dirs := size("both"), size("a/twice"), size("a")+size("b")
	// Without its third name, the file stays.
	p := look(t, tr, "a", "b")
	if p.Freed() != ledger.Exactly(dirs+twice) {
		t.Errorf("without the third name %v, want %d", p.Freed(), dirs+twice)
	}
	p = look(t, tr, "b", "a", "both")
	if want := dirs + twice + both; p.Freed() != ledger.Exactly(want) {
		t.Errorf("with all names %v, want %d", p.Freed(), want)
	}
	if p.Items[2].Sizes.Freed != ledger.Exactly(0) {
		t.Errorf("one name alone gives back %v", p.Items[2].Sizes.Freed)
	}
	r := p.Delete(t.Context(), &Progress{})
	if want := dirs + twice + both; r.Disk != want || !r.Whole() {
		t.Errorf("%d came back, want %d: %+v", r.Disk, want, r)
	}
	if !there(filepath.Join(tr.Path, "kept")) {
		t.Error("the name outside is gone")
	}
}

// TestOneCanBeTakenOut drops an item from a plan: it stays, and the sum is of the others.
func TestOneCanBeTakenOut(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/one", 50_000)
	tr.Link("a/one", "b/one")
	tr.File("a/in/file", 10)
	tr.File("c", 20_000)
	tr.Settle()
	p := look(t, tr, "a", "b", "a/in", "c")
	want := p.Items[1].Sizes.Freed.Plus(p.Items[3].Sizes.Freed)
	all := p.Freed()
	out := p.Drop(p.Items[0])
	// What was in it goes with it, and the file that both had has a name left.
	if len(p.Items) != 2 || len(out) != 2 || p.Freed() != want || all == want {
		t.Fatalf("%d items, %v of %v comes back, want %v", len(p.Items), p.Freed(), all, want)
	}
	// One that would go with another is out only when that one is too.
	q := look(t, tr, "a", "b", "a/in", "a/one")
	if out := q.Drop(q.Items[2]); len(out) != 3 || len(q.Items) != 1 || q.Items[0].Path != filepath.Join(tr.Path, "b") {
		t.Fatalf("took %d out, and %d are left", len(out), len(q.Items))
	}
	if r := p.Delete(t.Context(), &Progress{}); !r.Whole() || len(r.Gone) != 2 {
		t.Errorf("%+v", r)
	}
	if !there(filepath.Join(tr.Path, "a/in/file")) || there(filepath.Join(tr.Path, "b")) || there(filepath.Join(tr.Path, "c")) {
		t.Error("another one went than was in the plan")
	}
}

// TestAMadeUpPlanDeletesNothing has the path of a real folder in a plan that was never looked
// at.
func TestAMadeUpPlanDeletesNothing(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 10)
	path := filepath.Join(tr.Path, "a")
	real := look(t, tr, "a")
	p := MadeUp([]*Item{{Given: path, Path: path, Sizes: real.Items[0].Sizes}}, real.Disks[0].Disk, real.Disks[0].Before, time.Now())
	if p.Freed() != real.Freed() || len(p.Going()) != 1 {
		t.Errorf("%v comes back, want %v", p.Freed(), real.Freed())
	}
	if r := p.Delete(t.Context(), &Progress{}); r.Whole() || r.Items != 0 || !there(filepath.Join(path, "file")) {
		t.Errorf("%+v", r)
	}
	// Not even with an item that was looked at.
	p = MadeUp(real.Items, real.Disks[0].Disk, real.Disks[0].Before, time.Now())
	if r := p.Delete(t.Context(), &Progress{}); r.Whole() || r.Items != 0 || !there(filepath.Join(path, "file")) {
		t.Errorf("%+v", r)
	}
}

// TestWhatTheSystemNeedsIsRefused asks for folders of the system by their paths, through links
// and by what is above them. Nothing is deleted here: looking says it.
func TestWhatTheSystemNeedsIsRefused(t *testing.T) {
	tr := fstree.New(t)
	tr.File("home/me/file", 1)
	tr.Symlink("home", "way")
	tr.Symlink("/usr", "usr")
	t.Setenv("HOME", filepath.Join(tr.Path, "home/me"))
	for path, want := range map[string]error{
		"/usr": ErrSystem, "/usr/": ErrSystem, "/etc": ErrSystem, "/bin": ErrSystem, "/var/lib": ErrSystem, "/home": ErrSystem, "/usr/bin/../lib": ErrSystem,
		"/": ErrSystem, "//": ErrSystem, ".": files.ErrNoName, "..": files.ErrNoName, "/usr/..": files.ErrNoName, "": files.ErrNoName,
		// The kernel has these as mounts.
		"/proc": files.ErrMounted, "/sys": files.ErrMounted,
		filepath.Join(tr.Path, "home"):        ErrHome,
		filepath.Join(tr.Path, "home/me"):     ErrHome,
		filepath.Join(tr.Path, "way/me"):      ErrHome,
		filepath.Join(tr.Path, "usr/bin"):     ErrSystem,
		filepath.Join(tr.Path, "nothing"):     fs.ErrNotExist,
		filepath.Join(tr.Path, "home/me/no/"): fs.ErrNotExist,
	} {
		read := &scan.Progress{}
		p, err := Look(t.Context(), []string{path}, Options{}, read)
		if err != nil {
			t.Fatal(err)
		}
		if it := p.Items[0]; !errors.Is(it.Err, want) || it.Goes() || len(p.Going()) != 0 || len(p.Staying()) != 1 {
			t.Errorf("%s: %v, want %v", path, it.Err, want)
		}
		// None of them has to be read for it, also the folders above those needed.
		if n := read.Inodes.Load(); n > 0 {
			t.Errorf("%s: %d files and folders were read", path, n)
		}
		p.Close()
	}
	// The link itself, and what is in those folders.
	for _, path := range []string{"usr", "way", "home/me/file"} {
		if it := look(t, tr, path).Items[0]; it.Err != nil {
			t.Errorf("%s: %v", path, it.Err)
		}
	}
	if it := look(t, tr, "usr").Items[0]; it.Kind != Link || it.Path != filepath.Join(tr.Path, "usr") {
		t.Errorf("a link: %+v", it)
	}
}

// TestTheSystemNeedsItWhoeverAsks is an ordinary user, who could not delete those folders anyway.
func TestTheSystemNeedsItWhoeverAsks(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	for path, want := range map[string]error{"/usr": ErrSystem, "/var/lib": ErrSystem, "/etc/passwd": fs.ErrPermission} {
		p, err := Look(t.Context(), []string{path}, Options{}, &scan.Progress{})
		if err != nil {
			t.Fatal(err)
		}
		if it := p.Items[0]; !errors.Is(it.Err, want) {
			t.Errorf("%s: %v, want %v", path, it.Err, want)
		}
		p.Close()
	}
}

// set changes a variable of the package until the test ends.
func set[T any](t *testing.T, v *T, to T) {
	was := *v
	t.Cleanup(func() { *v = was })
	*v = to
}

// TestTheHomeBehindSudoIsRefused runs as root for somebody else, whose home HOME does not have.
func TestTheHomeBehindSudoIsRefused(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("home/them/folder")
	tr.Dir("other")
	them, other := filepath.Join(tr.Path, "home/them"), filepath.Join(tr.Path, "other")
	set(t, &usual, "")
	set(t, &homeOf, func(user string) string { return map[string]string{"4242": them, "them": them}[user] })
	for _, key := range []string{"HOME", "SUDO_HOME", "SUDO_UID", "PKEXEC_UID", "DOAS_USER"} {
		t.Setenv(key, "")
	}
	for _, c := range []struct {
		key, value, path string
		want             error
	}{
		{"SUDO_UID", "", them, nil},
		{"SUDO_UID", "4242", them, ErrHome},
		{"SUDO_UID", "4242", filepath.Dir(them), ErrHome},
		{"SUDO_UID", "4242", filepath.Join(them, "folder"), nil},
		{"SUDO_UID", "4242", other, nil},
		{"PKEXEC_UID", "4242", them, ErrHome},
		{"DOAS_USER", "them", them, ErrHome},
		{"SUDO_HOME", other, other, ErrHome},
		{"HOME", other, other, ErrHome},
		// What is no path from the root is none to look up from here.
		{"HOME", "other", other, nil},
	} {
		t.Run(c.key+"="+c.value, func(t *testing.T) {
			t.Chdir(tr.Path)
			t.Setenv(c.key, c.value)
			if it := look(t, tr, strings.TrimPrefix(c.path, tr.Path+"/")).Items[0]; it.Err != c.want {
				t.Errorf("%s: %v, want %v", c.path, it.Err, c.want)
			}
		})
	}
	// The list of users has the one who runs this.
	set(t, &homeOf, func(id string) string { return map[string]string{strconv.Itoa(os.Getuid()): other}[id] })
	if it := look(t, tr, "other").Items[0]; it.Err != ErrHome {
		t.Errorf("without HOME: %v", it.Err)
	}
	// Nobody knows the user, as when a directory does not answer. Then the owner tells.
	set(t, &usual, filepath.Join(tr.Path, "home/*"))
	if it := look(t, tr, "home/them").Items[0]; it.Err != nil {
		t.Errorf("not the home: %v", it.Err)
	}
	set(t, &homeOf, func(string) string { return "" })
	for path, want := range map[string]error{"home/them": ErrHome, "home": ErrHome, "home/them/folder": nil, "other": nil} {
		if it := look(t, tr, path).Items[0]; it.Err != want {
			t.Errorf("%s by its owner: %v, want %v", path, it.Err, want)
		}
	}
}

// TestWindowsIsRefused has the folders of a Windows disk as WSL shows them.
func TestWindowsIsRefused(t *testing.T) {
	tr := fstree.New(t)
	for _, name := range []string{"Windows", "Program Files", "Program Files (x86)", "ProgramData", "Users/me/Downloads", "work"} {
		tr.Dir("mnt/c/" + name)
	}
	tr.File("wsl", 1)
	set(t, &disks, filepath.Join(tr.Path, "mnt/[a-z]"))
	set(t, &release, filepath.Join(tr.Path, "wsl"))
	for _, kernel := range []string{"6.6.87.2-microsoft-standard-WSL2", "4.4.0-19041-Microsoft", "6.8.0-generic"} {
		if err := os.WriteFile(release, []byte(kernel+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for path, refused := range map[string]bool{
			"mnt": true, "mnt/c": true, "mnt/c/Windows": true, "mnt/c/Program Files (x86)": true, "mnt/c/ProgramData": true, "mnt/c/Users": true, "mnt/c/Users/me": true,
			"mnt/c/Users/me/Downloads": false, "mnt/c/work": false,
		} {
			// Elsewhere a folder of this name is like any other.
			want := error(nil)
			if refused && kernel != "6.8.0-generic" {
				want = ErrSystem
			}
			if it := look(t, tr, path).Items[0]; it.Err != want {
				t.Errorf("%s on %s: %v, want %v", path, kernel, it.Err, want)
			}
		}
	}
}

// TestAFolderWithAMountStaysWhole mounts something deep in a folder. Nothing of it is deleted,
// and what is beside it is.
func TestAFolderWithAMountStaysWhole(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("has/file", 1)
	tr.File("has/not/file", 1)
	tr.Dir("has/deep/mount")
	tr.File("other/file", 1)
	mount := filepath.Join(tr.Path, "has/deep/mount")
	if err := syscall.Mount("tmpfs", mount, "tmpfs", 0, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(mount, syscall.MNT_DETACH)
	p := look(t, tr, "has", "has/not", "other")
	if it := p.Items[0]; it.Err != files.ErrMounted || it.Where != mount {
		t.Errorf("%v at %q", it.Err, it.Where)
	}
	// One in a folder that stays goes by itself.
	if it := p.Items[1]; !it.Goes() {
		t.Errorf("a folder in it: %v, in %q", it.Err, it.In)
	}
	// One that the table does not have, as a subvolume, is met by the scan, which says where.
	known := mounted
	set(t, &mounted, func() ([]mounts.Mount, error) {
		table, err := known()
		return slices.DeleteFunc(table, func(m mounts.Mount) bool { return m.Point == mount }), err
	})
	if it := look(t, tr, "has").Items[0]; it.Err != files.ErrMounted || it.Where != mount {
		t.Errorf("not in the table: %v at %q", it.Err, it.Where)
	}
	r := p.Delete(t.Context(), &Progress{})
	if len(r.Gone) != 2 || !there(filepath.Join(tr.Path, "has/file")) || there(filepath.Join(tr.Path, "has/not")) || there(filepath.Join(tr.Path, "other")) {
		t.Errorf("%+v", r)
	}
}

// TestAFolderThatIsShownElsewhereStays has the folder that a bind mount shows at another place,
// as /home can be one of a larger disk. Nothing in the folder tells.
func TestAFolderThatIsShownElsewhereStays(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("data/users/me/file", 1)
	tr.File("data/users/other", 1)
	tr.File("data/beside", 1)
	tr.File("data/name", 1)
	tr.Dir("home")
	tr.File("etc/name", 1)
	for from, to := range map[string]string{"data/users": "home", "data/name": "etc/name"} {
		from, to = filepath.Join(tr.Path, from), filepath.Join(tr.Path, to)
		if err := syscall.Mount(from, to, "", syscall.MS_BIND, ""); err != nil {
			t.Skipf("mount: %v", err)
		}
		defer syscall.Unmount(to, syscall.MNT_DETACH)
	}
	for path, want := range map[string]error{
		"data": ErrShown, "data/users": ErrShown, "data/name": ErrShown,
		// What is in it can go, by either way, and what is beside it.
		"data/users/me": nil, "home/me": nil, "data/beside": nil,
		"home": files.ErrMounted,
	} {
		if it := look(t, tr, path).Items[0]; it.Err != want {
			t.Errorf("%s: %v at %q, want %v", path, it.Err, it.Where, want)
		}
	}
	if it := look(t, tr, "data/users").Items[0]; it.Where != filepath.Join(tr.Path, "home") {
		t.Errorf("at %q", it.Where)
	}
}

// TestAMountWithNoNameIsSeen shows a folder elsewhere on a filesystem whose source is empty.
func TestAMountWithNoNameIsSeen(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.Dir("disk")
	tr.Dir("elsewhere")
	disk, elsewhere := filepath.Join(tr.Path, "disk"), filepath.Join(tr.Path, "elsewhere")
	if err := syscall.Mount("", disk, "tmpfs", 0, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(disk, syscall.MNT_DETACH)
	tr.File("disk/data/file", 1)
	if err := syscall.Mount(filepath.Join(disk, "data"), elsewhere, "", syscall.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	defer syscall.Unmount(elsewhere, syscall.MNT_DETACH)
	if it := look(t, tr, "disk/data").Items[0]; it.Err != ErrShown || it.Where != elsewhere {
		t.Errorf("%v at %q", it.Err, it.Where)
	}
}

// TestTheMountsAreReadAfterThePaths is for a filesystem that is mounted when somebody goes there.
func TestTheMountsAreReadAfterThePaths(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 1)
	open := false
	set(t, &mounted, func() ([]mounts.Mount, error) {
		fds, _ := filepath.Glob("/proc/self/fd/*")
		for _, fd := range fds {
			to, _ := os.Readlink(fd)
			open = open || to == tr.Path
		}
		return mounts.Whole()
	})
	if it := look(t, tr, "a").Items[0]; it.Err != nil || !open {
		t.Errorf("%v, open %v", it.Err, open)
	}
}

// TestWithoutItsMountNothingGoes has a table of mounts that lacks the one of the files, and none.
func TestWithoutItsMountNothingGoes(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 1)
	set(t, &mounted, func() ([]mounts.Mount, error) { return []mounts.Mount{{ID: -1, Root: "/", Point: "/"}}, nil })
	if it := look(t, tr, "a").Items[0]; it.Err != ErrUnlisted {
		t.Errorf("%v", it.Err)
	}
	odd := errors.New("a mount that cannot be read")
	set(t, &mounted, func() ([]mounts.Mount, error) { return nil, odd })
	if p, err := Look(t.Context(), []string{filepath.Join(tr.Path, "a")}, Options{}, &scan.Progress{}); p != nil || !errors.Is(err, odd) {
		t.Errorf("%v, %v", p, err)
	}
}

// TestWhatIsMountedSinceTheLookStays has a container mount a folder in one that is to go, and
// another table that cannot be read, between the look and the answer.
func TestWhatIsMountedSinceTheLookStays(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/cache/file", 1)
	tr.File("b/file", 1)
	p := look(t, tr, "a", "b")
	a := p.Items[0]
	if a.Err != nil || p.Items[1].Err != nil {
		t.Fatalf("%v, %v", a.Err, p.Items[1].Err)
	}
	// Its root is on the disk of the folders, and a tmpfs on a/cache.
	set(t, &others, func() []procs.Apart {
		return []procs.Apart{{PID: os.Getpid(), Mounts: []mounts.Mount{
			{ID: 900, Parent: 1, FS: a.place.FS, Root: filepath.Dir(a.place.Inside), Point: "/"},
			{ID: 901, Parent: 900, FS: 77, Root: "/", Point: "/a/cache"},
		}}}
	})
	// Here the same filesystem is at the same path, on another folder: that is no copy.
	known := mounted
	set(t, &mounted, func() ([]mounts.Mount, error) {
		table, err := known()
		if i := slices.IndexFunc(table, func(m mounts.Mount) bool { return m.Point == "/" }); i >= 0 {
			table = append(table, mounts.Mount{ID: 1 << 30, Parent: table[i].ID, FS: 77, Root: "/", Point: "/a/cache"})
		}
		return table, err
	})
	r := p.Delete(t.Context(), &Progress{})
	var seen *SeenError
	if len(r.Left) != 1 || !errors.As(r.Left[0].Err, &seen) || seen.Err != ErrInUse || seen.Where != "/a/cache" || len(seen.Programs) != 1 {
		t.Fatalf("%+v", r.Left)
	}
	if !there(filepath.Join(tr.Path, "a/cache/file")) || there(filepath.Join(tr.Path, "b")) || len(r.Gone) != 1 {
		t.Errorf("a stays, b goes: %+v", r)
	}
	// Without the table, nothing goes.
	set(t, &others, func() []procs.Apart { return nil })
	mounted = known
	p = look(t, tr, "a")
	odd := errors.New("a mount that cannot be read")
	set(t, &mounted, func() ([]mounts.Mount, error) { return nil, odd })
	if r := p.Delete(t.Context(), &Progress{}); len(r.Left) != 1 || !errors.Is(r.Left[0].Err, odd) || !there(filepath.Join(tr.Path, "a")) {
		t.Errorf("%+v", r)
	}
}

// TestOneFolderByTwoPathsGoesOnce gives a folder, and one in it, by way of a bind mount too.
func TestOneFolderByTwoPathsGoesOnce(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("data/users/me/in/file", 100_000)
	tr.File("data/users/me/more", 100_000)
	tr.Dir("h")
	home := filepath.Join(tr.Path, "h")
	if err := syscall.Mount(filepath.Join(tr.Path, "data/users"), home, "", syscall.MS_BIND, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(home, syscall.MNT_DETACH)
	alone := look(t, tr, "data/users/me").Freed()
	// The one in it has the shorter path.
	p := look(t, tr, "h/me/in", "data/users/me", "h/me")
	if in, me, again := p.Items[0], p.Items[1], p.Items[2]; in.In != me.Path || !me.Goes() || again.In != me.Path || p.Freed() != alone {
		t.Fatalf("in %q and %q, %v comes back and not %v", in.In, again.In, p.Freed(), alone)
	}
	if r := p.Delete(t.Context(), &Progress{}); !r.Whole() || there(filepath.Join(home, "me")) {
		t.Errorf("%+v", r)
	}
}

// TestWhatAContainerHasMountedStays has a program with mounts of its own, that shows a folder
// in them.
func TestWhatAContainerHasMountedStays(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("srv/data/in/file", 1)
	tr.File("srv/beside", 1)
	tr.Dir("inside")
	data, inside := filepath.Join(tr.Path, "srv/data"), filepath.Join(tr.Path, "inside")
	c := exec.Command("sh", "-c", `mount --bind "$1" "$2" && echo ready && read -r end`, "sh", data, inside)
	c.SysProcAttr = &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS}
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Skipf("no mounts of its own: %v", err)
	}
	defer c.Wait()
	defer in.Close()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Skipf("mount: %q, %v", line, err)
	}
	for path, want := range map[string]error{"srv": ErrInUse, "srv/data": ErrInUse, "srv/data/in": nil, "srv/beside": nil, "inside": ErrInUse} {
		it := look(t, tr, path).Items[0]
		if it.Err != want {
			t.Errorf("%s: %v, want %v", path, it.Err, want)
		}
		if want != nil && (it.Where != inside || len(it.Programs) != 1 || it.Programs[0] != Program{PID: c.Process.Pid, Name: "sh"}) {
			t.Errorf("%s: at %q by %+v", path, it.Where, it.Programs)
		}
	}
}

// TestACopyOfTheMountsIsNoContainer has a program with a copy of the mounts of this one, as a
// service gets: a mount in a folder is this program's own, and is told so.
func TestACopyOfTheMountsIsNoContainer(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("has/file", 1)
	tr.Dir("has/mount")
	mount := filepath.Join(tr.Path, "has/mount")
	if err := syscall.Mount("tmpfs", mount, "tmpfs", 0, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(mount, syscall.MNT_DETACH)
	c := exec.Command("sh", "-c", `echo ready && read -r end`)
	c.SysProcAttr = &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS}
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Skipf("no mounts of its own: %v", err)
	}
	defer c.Wait()
	defer in.Close()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Skipf("%q, %v", line, err)
	}
	if it := look(t, tr, "has").Items[0]; it.Err != files.ErrMounted || it.Where != mount || len(it.Programs) != 0 {
		t.Errorf("%v at %q by %+v", it.Err, it.Where, it.Programs)
	}
}

// TestAFileInAFolderThatGoesIsNotHeld gives a folder and a file in it: the file goes with the
// folder, and nothing holds it then, this program neither.
func TestAFileInAFolderThatGoesIsNotHeld(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/big", 1<<20)
	p := look(t, tr, "a", "a/big")
	if p.Items[1].In == "" || len(p.Items[0].Programs) != 0 {
		t.Fatalf("%+v, %+v", p.Items[1], p.Items[0].Programs)
	}
	if r := p.Delete(t.Context(), &Progress{}); !r.Whole() || len(r.Held) != 0 || r.Disk < 1<<20 {
		t.Errorf("%+v", r)
	}
}

// TestAFolderWithASubvolumeStaysWhole has one of a Btrfs disk in the folder, which is mounted
// nowhere. CI makes it and gives the folder that has the subvolume "in".
func TestAFolderWithASubvolumeStaysWhole(t *testing.T) {
	disk := os.Getenv("DUXT_BTRFS_FOLDER")
	if disk == "" {
		t.Skip("DUXT_BTRFS_FOLDER has no folder with a subvolume")
	}
	for path, where := range map[string]string{disk: filepath.Join(disk, "in"), filepath.Join(disk, "in"): ""} {
		p, err := Look(t.Context(), []string{path}, Options{}, &scan.Progress{})
		if err != nil {
			t.Fatal(err)
		}
		if it := p.Items[0]; it.Err != files.ErrMounted || it.Where != where || len(p.Going()) != 0 {
			t.Errorf("%s: %v at %q", path, it.Err, it.Where)
		}
		p.Close()
	}
}

// TestAnotherOneIsNotDeleted puts something else in the place of what was looked at.
func TestAnotherOneIsNotDeleted(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/old", 1)
	tr.File("b/old", 1)
	p := look(t, tr, "a", "b")
	if err := os.Rename(filepath.Join(tr.Path, "a"), filepath.Join(tr.Path, "moved")); err != nil {
		t.Fatal(err)
	}
	tr.File("a/new", 1)
	r := p.Delete(t.Context(), &Progress{})
	if r.Whole() || len(r.Gone) != 1 || len(r.Left) != 1 || r.Left[0].Err != files.ErrAnother || r.Left[0].Path != filepath.Join(tr.Path, "a") {
		t.Errorf("%+v", r)
	}
	if !there(filepath.Join(tr.Path, "a/new")) || !there(filepath.Join(tr.Path, "moved/old")) {
		t.Error("another one was deleted")
	}
}

// TestOnlyTheOneThatWasFoundIsMeasured puts another folder in the place of one between the
// moment it is found and the one it is read. The sizes would be of the wrong one.
func TestOnlyTheOneThatWasFoundIsMeasured(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/old", 1)
	it := aim(filepath.Join(tr.Path, "a"), "", nil)
	defer it.close()
	if err := os.Rename(filepath.Join(tr.Path, "a"), filepath.Join(tr.Path, "moved")); err != nil {
		t.Fatal(err)
	}
	tr.File("a/new", 1)
	if it.measure(t.Context(), nil, nil, nil, Options{}, &scan.Progress{}); it.Err != files.ErrAnother {
		t.Errorf("%v, %+v", it.Err, it.Sizes)
	}
}

// TestProgramsAreSeen holds files open here: before the deletion they are told, and after it
// those that still take their space.
func TestProgramsAreSeen(t *testing.T) {
	tr := fstree.New(t)
	tr.File("it/log", 4_000_000)
	tr.File("it/other", 10)
	tr.File("it/before", 100_000)
	tr.File("beside", 10)
	// A program that runs from it has it open no more.
	// The shell runs by any name. Where one program is all of the small ones, sleep does not.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	runs := filepath.Join(tr.Path, "it/runs")
	if err := os.WriteFile(runs, b, 0o700); err != nil {
		t.Fatal(err)
	}
	program := exec.Command(runs, "-c", "read -r line")
	// It waits for a line that does not come.
	in, err := program.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { program.Process.Kill(); program.Wait() }()
	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(tr.Path, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	log := open("it/log")
	open("it/other")
	open("beside")
	open("it/before")
	// In its memory as well, it is one file still.
	mapped, err := syscall.Mmap(int(log.Fd()), 0, 4096, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(tr.Path, "it/before")); err != nil {
		t.Fatal(err)
	}
	p := look(t, tr, "it")
	by := p.Items[0].Programs
	if len(by) != 2 || by[0].PID != os.Getpid() || by[0].Files != 2 || by[0].Name == "" || by[1].PID != program.Process.Pid || by[1].Files != 1 || by[1].Name != "runs" {
		t.Errorf("open in it: %+v", by)
	}
	r := p.Delete(t.Context(), &Progress{})
	if !r.Whole() || len(r.Held) != 3 {
		t.Fatalf("%+v", r)
	}
	if i := slices.IndexFunc(r.Held, func(h Held) bool { return h.Path == runs }); i < 0 || r.Held[i].Disk < int64(len(b)) || len(r.Held[i].By) != 1 || r.Held[i].By[0].PID != program.Process.Pid {
		t.Errorf("the program: %+v", r.Held)
	}
	if h := r.Held[0]; h.Path != filepath.Join(tr.Path, "it/log") || h.Disk < 4_000_000 || len(h.By) != 1 || h.By[0].PID != os.Getpid() {
		t.Errorf("held: %+v", h)
	}
	log.Close()
	if err := syscall.Munmap(mapped); err != nil {
		t.Fatal(err)
	}
	// A file that is made there later is open, and not deleted.
	tr.File("it/new", 10)
	open("it/new")
	if held := p.held(); len(held) != 2 || held[0].Path != runs || filepath.Base(held[1].Path) != "other" {
		t.Errorf("after one was closed: %+v", held)
	}
}

// TestWhatCannotGoIsTold is an ordinary user with folders that are closed.
func TestWhatCannotGoIsTold(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("a/fine", 1)
	tr.File("a/fixed/file", 1)
	tr.File("a/hidden/file", 1)
	tr.File("shut/file", 1)
	tr.File("closed/in/file", 1)
	tr.Mode("a/fixed", 0o555)
	tr.Mode("a/hidden", 0)
	tr.Mode("shut", 0)
	tr.Mode("closed", 0o555)
	defer func() {
		for _, name := range []string{"a/fixed", "a/hidden", "shut", "closed"} {
			tr.Mode(name, 0o755)
		}
	}()
	p := look(t, tr, "a", "shut", "closed/in")
	if it := p.Items[0]; it.Unread != 1 || !it.Goes() || it.Sizes.Disk.Why() != ledger.Unreadable || it.Fixed != 1 || it.FixedAt != filepath.Join(tr.Path, "a/fixed") || !it.Part() {
		t.Errorf("a: %+v", it)
	}
	// So less can come back than what was measured, and never more.
	if size, most := p.Disks[0].Back(); size != ledger.Exactly(least(p.Freed())) || !most {
		t.Errorf("%v comes back, at most %v", size, most)
	}
	// Nothing in these would go, or they would stay empty.
	for _, it := range p.Items[1:] {
		if !errors.Is(it.Err, fs.ErrPermission) || it.Goes() {
			t.Errorf("%s: %v", it.Path, it.Err)
		}
	}
	r := p.Delete(t.Context(), &Progress{})
	left := map[string]bool{}
	for _, l := range r.Left {
		left[strings.TrimPrefix(l.Path, tr.Path+"/")] = errors.Is(l.Err, fs.ErrPermission)
	}
	if r.Whole() || len(r.Gone) != 0 || r.Items != 1 || len(left) != 2 || !left["a/fixed/file"] || !left["a/hidden"] {
		t.Errorf("%+v", r)
	}
}

// TestAStopIsTold ends the look, and then the deletion in its middle.
func TestAStopIsTold(t *testing.T) {
	tr := fstree.New(t)
	for i := range 3000 {
		tr.File(fmt.Sprintf("it/%d/%d", i%7, i), 0)
	}
	tr.File("after/file", 0)
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if p, err := Look(ctx, []string{filepath.Join(tr.Path, "it")}, Options{}, &scan.Progress{}); err != context.Canceled || p != nil {
		t.Errorf("a look that was ended: %v, %v", p, err)
	}
	p := look(t, tr, "it", "after")
	ctx, stop = context.WithCancel(t.Context())
	var now Progress
	go func() {
		for now.Items.Load() < 200 {
			time.Sleep(10 * time.Microsecond)
		}
		stop()
	}()
	r := p.Delete(ctx, &now)
	if !r.Stopped || r.Whole() || len(r.Gone) != 0 || len(r.Left) != 0 || !there(filepath.Join(tr.Path, "after/file")) {
		t.Errorf("%+v", r)
	}
	if n := r.Items; n < 200 || n >= 3008 {
		t.Errorf("%d were gone", n)
	}
}

// least is the smallest size it can be.
func least(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}

// TestNoLinkIsFollowedBelowTheTop puts a link in the place of a folder on the way to one. The
// screen found the path when a folder was there, and with the link it leads to another one.
func TestNoLinkIsFollowedBelowTheTop(t *testing.T) {
	tr := fstree.New(t)
	tr.File("top/way/it/file", 1)
	tr.File("precious/it/file", 1)
	tr.Symlink("top", "link")
	it := filepath.Join(tr.Path, "top/way/it")
	for _, c := range []struct {
		top, path, real string
		err             error
	}{
		{filepath.Join(tr.Path, "top"), it, it, nil},
		// The top itself is as it was given.
		{filepath.Join(tr.Path, "link"), filepath.Join(tr.Path, "link/way/it"), it, nil},
		{filepath.Join(tr.Path, "link") + "/", filepath.Join(tr.Path, "link/way/it"), it, nil},
		{"/", it, it, nil},
		{"", it, it, nil},
	} {
		p, err := Look(t.Context(), []string{c.path}, Options{Top: c.top}, &scan.Progress{})
		if err != nil {
			t.Fatal(err)
		}
		if i := p.Items[0]; i.Err != c.err || i.Path != c.real {
			t.Errorf("%s in %q: %s, %v", c.path, c.top, i.Path, i.Err)
		}
		p.Close()
	}
	if err := os.Rename(filepath.Join(tr.Path, "top/way"), filepath.Join(tr.Path, "top/was")); err != nil {
		t.Fatal(err)
	}
	tr.Symlink("../precious", "top/way")
	for top, want := range map[string]error{filepath.Join(tr.Path, "top"): files.ErrAnother, "": nil} {
		p, err := Look(t.Context(), []string{it}, Options{Top: top}, &scan.Progress{})
		if err != nil {
			t.Fatal(err)
		}
		if i := p.Items[0]; i.Err != want || want == nil && i.Path != filepath.Join(tr.Path, "precious/it") {
			t.Errorf("in %q: %s, %v", top, i.Path, i.Err)
		}
		p.Close()
	}
}

// TestWhatIsNeededIsMetInside has a folder that the system needs deep in another one, where no
// path and no table of mounts told of it.
func TestWhatIsNeededIsMetInside(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/deep/in/file", 1)
	tr.File("b/file", 1)
	var st syscall.Stat_t
	if err := syscall.Stat(filepath.Join(tr.Path, "a/deep/in"), &st); err != nil {
		t.Fatal(err)
	}
	needed := map[tree.File]error{{Dev: st.Dev, Ino: st.Ino}: ErrHome}
	for name, want := range map[string]error{"a": ErrHome, "b": nil} {
		it := aim(filepath.Join(tr.Path, name), "", needed)
		if it.measure(t.Context(), nil, nil, needed, Options{}, &scan.Progress{}); it.Err != want {
			t.Errorf("%s: %v, want %v", name, it.Err, want)
		}
		it.close()
	}
}

// TestOfOthersInASharedFolderIsTold has a folder such as /tmp in the one to delete, with a file of
// somebody else and one of this user in it.
func TestOfOthersInASharedFolderIsTold(t *testing.T) {
	const given = "DUXT_TEST_SHARED"
	if os.Geteuid() == 0 && os.Getenv(given) == "" {
		tr := fstree.New(t)
		tr.File("it/shared/theirs", 1)
		for dir := tr.Path; strings.HasPrefix(dir, os.TempDir()+"/"); dir = filepath.Dir(dir) {
			os.Chmod(dir, 0o777)
		}
		tr.Mode("it", 0o777)
		tr.Mode("it/shared", 0o777|os.ModeSticky)
		t.Setenv(given, tr.Path)
		apart.Stranger(t)
		return
	}
	dir := os.Getenv(given)
	if dir == "" {
		t.Skip("a file of somebody else needs root")
	}
	if err := os.WriteFile(filepath.Join(dir, "it/shared/mine"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Look(t.Context(), []string{filepath.Join(dir, "it")}, Options{}, &scan.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if it := p.Items[0]; it.Fixed != 1 || it.FixedAt != filepath.Join(dir, "it/shared/theirs") || !it.Part() {
		t.Errorf("%d at %s, %v", it.Fixed, it.FixedAt, it.Err)
	}
}

// TestADiskInAFileIsInUse has the file of a disk such as loop0 in the folder. No program has it
// open.
func TestADiskInAFileIsInUse(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/disk.img", 1)
	tr.File("b/file", 1)
	set(t, &loops, func() map[string]string {
		return map[string]string{"loop3": filepath.Join(tr.Path, "a/disk.img"), "loop4": filepath.Join(tr.Path, "ab")}
	})
	p := look(t, tr, "a", "b")
	if by := p.Items[0].Programs; len(by) != 1 || by[0] != (Program{Name: "loop3", Files: 1}) || len(p.Items[1].Programs) != 0 {
		t.Errorf("%+v, %+v", by, p.Items[1].Programs)
	}
}

// TestWhatWasNotReadIsAPart has one folder that cannot be read, in one of two. Without that one,
// all that was measured comes back.
func TestWhatWasNotReadIsAPart(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("a/hidden/file", 1)
	tr.File("b/file", 50_000)
	tr.Mode("a/hidden", 0)
	defer tr.Mode("a/hidden", 0o755)
	p := look(t, tr, "a", "b")
	// It can be deleted if it is empty, so it is not one that cannot.
	if it := p.Items[0]; it.Unread != 1 || it.Fixed != 0 || !it.Part() || p.Items[1].Part() {
		t.Errorf("%+v", it)
	}
	if _, most := p.Disks[0].Back(); !most {
		t.Error("all of it is said to come back")
	}
	// An empty folder that is closed can go, and of the others the first one is told.
	tr.File("c/1shut/file", 1)
	tr.File("c/2shut/file", 1)
	tr.Dir("c/0empty")
	for _, name := range []string{"c/0empty", "c/1shut", "c/2shut"} {
		tr.Mode(name, 0o555)
		defer tr.Mode(name, 0o755)
	}
	if it := look(t, tr, "c").Items[0]; it.Fixed != 2 || it.FixedAt != filepath.Join(tr.Path, "c/1shut") {
		t.Errorf("c: %d at %s", it.Fixed, it.FixedAt)
	}
	p.Drop(p.Items[0])
	if size, most := p.Disks[0].Back(); most != p.Disks[0].Shares() || size != p.Items[0].Sizes.Freed {
		t.Errorf("%v, at most %v", size, most)
	}
}

// TestWhatIsLockedIsTold locks one file in a folder, and a folder with all that is in it.
func TestWhatIsLockedIsTold(t *testing.T) {
	tr := fstree.At(t, apart.Memory(t))
	for _, name := range []string{"a/one", "a/shut/file", "a/shut/other", "a/shut/sub/goes", "b/file", "b/open"} {
		tr.File(name, 10)
	}
	tr.File("b/last", 10)
	// Nothing is in the first one, so nothing stays in it.
	tr.Dir("c/0empty")
	tr.File("c/1locked", 10)
	for _, name := range []string{"a/shut", "b/file", "b/last", "c/0empty", "c/1locked"} {
		apart.Lock(t, filepath.Join(tr.Path, name), apart.Unchangeable)
	}
	p := look(t, tr, "a", "b", "a/one", "c")
	// The folder itself and the three names in it, and the first of them.
	if it := p.Items[0]; it.Fixed != 4 || it.FixedAt != filepath.Join(tr.Path, "a/shut") || !it.Part() {
		t.Errorf("a: %d at %s", it.Fixed, it.FixedAt)
	}
	if it := p.Items[3]; it.Fixed != 2 || it.FixedAt != filepath.Join(tr.Path, "c/0empty") {
		t.Errorf("c: %d at %s", it.Fixed, it.FixedAt)
	}
	if it := p.Items[1]; it.Fixed != 2 || it.FixedAt != filepath.Join(tr.Path, "b/file") || !it.Part() {
		t.Errorf("b: %d at %s", it.Fixed, it.FixedAt)
	}
	// As many stay as were told. The folder a/shut does as well, for what is in it, and that is not
	// told once more.
	r := p.Delete(t.Context(), &Progress{})
	if len(r.Left) != 7 || r.Items != 3 || len(r.Gone) != 0 {
		t.Errorf("%d gone, left %+v", r.Items, r.Left)
	}
}

// TestSharedSpaceComesBackAtMost has a disk on which two files can have the same space.
func TestSharedSpaceComesBackAtMost(t *testing.T) {
	for kind, want := range map[string]bool{"btrfs": true, "xfs": true, "overlay": true, "ext4": false} {
		p := MadeUp([]*Item{{Path: "/a", Sizes: tree.Sizes{Freed: ledger.Exactly(10)}}}, mounts.Disk{Type: kind}, mounts.Usage{}, time.Now())
		if size, most := p.Disks[0].Back(); size != ledger.Exactly(10) || most != want {
			t.Errorf("%s: %v, at most %v", kind, size, most)
		}
	}
	// Less than nothing cannot come back.
	p := MadeUp([]*Item{{Path: "/a", Sizes: tree.Sizes{Freed: ledger.Exactly(0)}}}, mounts.Disk{Type: "xfs"}, mounts.Usage{}, time.Now())
	if size, most := p.Back(); size != ledger.Exactly(0) || most {
		t.Errorf("nothing: %v, at most %v", size, most)
	}
}

// TestMorePathsThanOpenFiles asks for more than the system lets this program look at. Those
// that are too many stay, and nobody waits for them.
func TestMorePathsThanOpenFiles(t *testing.T) {
	tr := fstree.New(t)
	// A folder is read as well, with the others open.
	var names []string
	for i := range 100 {
		names = append(names, fmt.Sprintf("f%d", i))
		tr.File(names[i]+"/in/file", 1)
	}
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &was); err != nil {
		t.Fatal(err)
	}
	open, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	few := was
	few.Cur = uint64(len(open) + 50)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &few); err != nil {
		t.Fatal(err)
	}
	defer syscall.Setrlimit(syscall.RLIMIT_NOFILE, &was)
	start := time.Now()
	p := look(t, tr, names...)
	if took := time.Since(start); took > 5*time.Second || len(p.Going()) == 0 || len(p.Staying()) < 50 || len(p.Going())+len(p.Staying()) != 100 {
		t.Errorf("%d go and %d stay, after %v", len(p.Going()), len(p.Staying()), took)
	}
	for _, it := range p.Staying() {
		if !errors.Is(it.Err, syscall.EMFILE) {
			t.Errorf("%s: %v", it.Path, it.Err)
		}
	}
}

// TestAPathThatLeadsToAnotherIsRefused mounts something over the folder that this program is in,
// and gives a path from there. The list would have the path of what people see at that place.
func TestAPathThatLeadsToAnotherIsRefused(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	tr := fstree.New(t)
	tr.File("over/it/file", 1)
	over := filepath.Join(tr.Path, "over")
	t.Chdir(over)
	if err := syscall.Mount("tmpfs", over, "tmpfs", 0, ""); err != nil {
		t.Skipf("mount: %v", err)
	}
	defer syscall.Unmount(over, syscall.MNT_DETACH)
	tr.File("over/it/seen", 1)
	p, err := Look(t.Context(), []string{"it"}, Options{}, &scan.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if it := p.Items[0]; it.Err != files.ErrHidden || it.Goes() {
		t.Errorf("%s: %v", it.Path, it.Err)
	}
	if r := p.Delete(t.Context(), &Progress{}); r.Items != 0 || !there("it/file") || !there(filepath.Join(over, "it/seen")) {
		t.Errorf("%+v", r)
	}
}
