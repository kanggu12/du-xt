//go:build throwaway

package remove

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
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
	p.Drop(p.Items[0])
	// What was in it goes with it, and the file that both had has a name left.
	if len(p.Items) != 2 || p.Freed() != want || all == want {
		t.Fatalf("%d items, %v of %v comes back, want %v", len(p.Items), p.Freed(), all, want)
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
		"/": files.ErrNoName, ".": files.ErrNoName, "..": files.ErrNoName, "/usr/..": files.ErrNoName, "": files.ErrNoName, "//": files.ErrNoName,
		// The kernel has these as mounts.
		"/proc": files.ErrMounted, "/sys": files.ErrMounted,
		filepath.Join(tr.Path, "home"):        ErrHome,
		filepath.Join(tr.Path, "home/me"):     ErrHome,
		filepath.Join(tr.Path, "way/me"):      ErrHome,
		filepath.Join(tr.Path, "usr/bin"):     ErrSystem,
		filepath.Join(tr.Path, "nothing"):     fs.ErrNotExist,
		filepath.Join(tr.Path, "home/me/no/"): fs.ErrNotExist,
	} {
		p, err := Look(t.Context(), []string{path}, Options{}, &scan.Progress{})
		if err != nil {
			t.Fatal(err)
		}
		if it := p.Items[0]; !errors.Is(it.Err, want) || it.Goes() || len(p.Going()) != 0 || len(p.Staying()) != 1 {
			t.Errorf("%s: %v, want %v", path, it.Err, want)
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
	set(t, &byName, func(name string) string { return map[string]string{"them": "4242"}[name] })
	set(t, &homeOf, func(id string) string { return map[string]string{"4242": them}[id] })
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
	it := aim(filepath.Join(tr.Path, "a"), nil)
	defer it.close()
	if err := os.Rename(filepath.Join(tr.Path, "a"), filepath.Join(tr.Path, "moved")); err != nil {
		t.Fatal(err)
	}
	tr.File("a/new", 1)
	if it.measure(t.Context(), nil, Options{}, &scan.Progress{}); it.Err != files.ErrAnother {
		t.Errorf("%v, %+v", it.Err, it.Sizes)
	}
}

// TestProgramsAreSeen holds files open here: before the deletion they are told, and after it
// those that still take their space.
func TestProgramsAreSeen(t *testing.T) {
	tr := fstree.New(t)
	tr.File("it/log", 200_000)
	tr.File("it/other", 10)
	tr.File("it/before", 100_000)
	tr.File("beside", 10)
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
	if err := os.Remove(filepath.Join(tr.Path, "it/before")); err != nil {
		t.Fatal(err)
	}
	p := look(t, tr, "it")
	by := p.Items[0].Programs
	if len(by) != 1 || by[0].PID != os.Getpid() || by[0].Files != 2 || by[0].Name == "" {
		t.Errorf("open in it: %+v", by)
	}
	r := p.Delete(t.Context(), &Progress{})
	if !r.Whole() || len(r.Held) != 2 {
		t.Fatalf("%+v", r)
	}
	if h := r.Held[0]; h.Path != filepath.Join(tr.Path, "it/log") || h.Disk < 200_000 || len(h.By) != 1 || h.By[0].PID != os.Getpid() {
		t.Errorf("held: %+v", h)
	}
	log.Close()
	// A file that is made there later is open, and not deleted.
	tr.File("it/new", 10)
	open("it/new")
	if held := p.held(); len(held) != 1 || filepath.Base(held[0].Path) != "other" {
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
	if it := p.Items[0]; it.Unread != 1 || !it.Goes() || it.Sizes.Disk.Why() != ledger.Unreadable {
		t.Errorf("a: %+v", it)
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
