package mounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindNamesTheFilesystem(t *testing.T) {
	d, err := Find(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if d.Mount == "" || d.Type == "" || len(d.Mounts) == 0 || !d.Holds(d.Mounts[0]) || d.Holds(Mount{FS: d.FS + 1}) {
		t.Errorf("%+v", d)
	}
	u, err := d.Usage()
	if err != nil || u.Used <= 0 || u.Free < 0 {
		t.Errorf("%+v, %v", u, err)
	}
	if _, err := Find(filepath.Join(t.TempDir(), "gone")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a path that is not there: %v", err)
	}
}

func TestTheTableIsRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mountinfo")
	text := "36 35 98:0 /mnt1 /mnt\\040two rw,noatime master:1 - ext3 /dev/root rw,errors=continue\n" +
		"604 844 0:77 / /var/lib/docker/x/merged rw shared:329 - overlay overlay rw,lowerdir=/l,upperdir=/var/lib/docker/x/diff,workdir=/w\n" +
		"700 35 98:0 /data /home rw - ext3  rw\n" +
		"701 35 98:0 /data /a\u00a0b\rc rw - ext3 /dev/root rw\n" +
		"broken line\n"
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, odd, err := table(p)
	if err != nil || len(lines) != 4 || odd != "broken line" {
		t.Fatalf("%+v, %v", lines, err)
	}
	if _, err := whole(p); err == nil || !strings.Contains(err.Error(), "broken line") {
		t.Errorf("a table that is not whole: %v", err)
	}
	if l := lines[0]; l.ID != 36 || l.Parent != 35 || l.Root != "/mnt1" || l.Point != "/mnt two" || l.Type != "ext3" || l.Source != "/dev/root" {
		t.Errorf("%+v", l)
	}
	// Mounted with an empty name, and at a point with a space that is none to the kernel.
	if l := lines[2]; l.ID != 700 || l.Root != "/data" || l.Point != "/home" || l.Type != "ext3" || l.Source != "" {
		t.Errorf("%+v", l)
	}
	if l := lines[3]; l.ID != 701 || l.Point != "/a\u00a0b\rc" {
		t.Errorf("%+v", l)
	}
	if up, ok := lines[1].option("upperdir"); !ok || up != "/var/lib/docker/x/diff" {
		t.Errorf("upperdir %q", up)
	}
}

// TestAMountIsOnTheFolderItCovers finds the folder under a mount of another program, whose
// table writes its points from a root of its own.
func TestAMountIsOnTheFolderItCovers(t *testing.T) {
	// The program's root is the folder /c of the disk 8, and the tmpfs is on /c/srv/app/cache.
	table := []Mount{
		{ID: 90, Parent: 80, FS: 8, Root: "/c", Point: "/"},
		{ID: 91, Parent: 90, FS: 50, Root: "/", Point: "/srv/app/cache"},
		{ID: 92, Parent: 91, FS: 50, Root: "/", Point: "/srv/app/cache/in"},
	}
	for _, c := range []struct {
		m    Mount
		want Place
		ok   bool
	}{
		{table[1], Place{8, "/c/srv/app/cache"}, true},
		{table[2], Place{50, "/in"}, true},
		// The first one is on a mount of another table.
		{table[0], Place{}, false},
	} {
		if got, ok := On(table, c.m); got != c.want || ok != c.ok {
			t.Errorf("%d: %+v %v, want %+v %v", c.m.ID, got, ok, c.want, c.ok)
		}
	}
	for _, c := range []struct {
		folder Place
		want   bool
	}{
		{Place{8, "/c/srv"}, true}, {Place{8, "/c/srv/app/cache"}, true}, {Place{8, "/c/srv/app/cache2"}, false},
		{Place{8, "/srv"}, false}, {Place{9, "/c/srv"}, false},
	} {
		if got := c.folder.Holds(Place{8, "/c/srv/app/cache"}); got != c.want {
			t.Errorf("%+v holds it: %v", c.folder, got)
		}
	}
}

// TestSubvolumesAreOneDisk finds folders in the mount table of a Btrfs disk, where stat
// gives the files of each subvolume a device that the table does not have.
func TestSubvolumesAreOneDisk(t *testing.T) {
	lines := []Mount{
		{ID: 30, FS: 34, Root: "/root", Point: "/", Type: "btrfs"},
		{ID: 31, FS: 34, Root: "/home", Point: "/home", Type: "btrfs"},
		{ID: 32, FS: 50, Root: "/", Point: "/tmp", Type: "tmpfs"},
		{ID: 33, FS: 50, Root: "/", Point: "/tmp", Type: "tmpfs", Source: "over it"},
	}
	for _, c := range []struct {
		path string
		dev  uint64
		id   int
		want int
	}{
		{"/home/me", 41, 31, 31},
		{"/etc", 40, 30, 30},
		// Without the mount's number, the device is all there is, and the later
		// of two mounts on one point hides the other.
		{"/tmp/x", 50, 0, 33},
		{"/home/me", 41, 0, 0},
	} {
		if m, ok := holding(lines, c.path, c.dev, c.id); m.ID != c.want || ok != (c.want != 0) {
			t.Errorf("%s on %d: %+v, %v", c.path, c.dev, m, ok)
		}
	}
	d := Disk{FS: 34, Mounts: lines[:2]}
	if !d.Holds(lines[0]) || !d.Holds(lines[1]) || d.Holds(lines[2]) {
		t.Error("the subvolumes are not one disk")
	}
}

// TestAFileOfAnotherProgramIsFoundHere turns paths that a program sees on mounts of its
// own into those that this one sees.
func TestAFileOfAnotherProgramIsFoundHere(t *testing.T) {
	d := Disk{FS: 8, Mounts: []Mount{{FS: 8, Root: "/", Point: "/"}}}
	data := Disk{FS: 9, Mounts: []Mount{{FS: 9, Root: "/vol", Point: "/srv"}, {FS: 9, Root: "/", Point: "/mnt/all"}}}
	for _, c := range []struct {
		disk Disk
		m    Mount
		path string
		want string
	}{
		// A service with a /tmp of its own, and a container with a volume.
		{d, Mount{FS: 8, Root: "/tmp/systemd-private-1/tmp", Point: "/tmp"}, "/tmp/x/log", "/tmp/systemd-private-1/tmp/x/log"},
		{d, Mount{FS: 8, Root: "/srv/data", Point: "/data"}, "/data/db", "/srv/data/db"},
		// One file can be mounted as well.
		{d, Mount{FS: 8, Root: "/etc/hosts.1", Point: "/etc/hosts"}, "/etc/hosts", "/etc/hosts.1"},
		{data, Mount{FS: 9, Root: "/vol/a", Point: "/data"}, "/data/db", "/srv/a/db"},
		{data, Mount{FS: 9, Root: "/other", Point: "/data"}, "/data/db", "/mnt/all/other/db"},
		{d, Mount{FS: 9, Root: "/", Point: "/data"}, "/data/db", ""},
	} {
		if got, ok := c.disk.Here(c.m, c.path); got != c.want || ok != (c.want != "") {
			t.Errorf("%s on %+v: %q, %v, want %q", c.path, c.m, got, ok, c.want)
		}
	}
}

// TestAFilesystemMountedTwiceIsRepeated looks for folders that can be found twice: below the
// folder asked about, and with the filesystem that holds it. One that another program answers for
// can have a folder below itself with a single mount.
func TestAFilesystemMountedTwiceIsRepeated(t *testing.T) {
	table := []Mount{
		{FS: 8, Point: "/", Type: "ext4"}, {FS: 20, Point: "/proc", Type: "proc"}, {FS: 9, Point: "/data", Type: "xfs"}, {FS: 9, Point: "/srv/in", Type: "xfs"},
		{FS: 8, Point: "/home/me/bind", Type: "ext4"}, {FS: 7, Point: "/opt/a", Type: "tmpfs"}, {FS: 7, Point: "/opt/b", Type: "tmpfs"},
		{FS: 11, Point: "/far/host", Type: "fuse.sshfs"}, {FS: 12, Point: "/far/share", Type: "cifs"},
	}
	no, loop, both := [2]bool{}, [2]bool{false, true}, [2]bool{true, true}
	for path, want := range map[string][2]bool{
		"/": both, "/home": both, "/home/me/bind": no, "/opt": both, "/opt/a": no, "/data": no, "/srv": no, "/proc": no, "/homes": no,
		"/far": loop, "/far/host": loop, "/far/share/in": loop, "/farther": no,
	} {
		if twice, below := repeated(table, path); twice != want[0] || below != want[1] {
			t.Errorf("%s: %v %v, want %v", path, twice, below, want)
		}
	}
}

// TestGPFSBelowIsFound looks for GPFS mounted in a folder, below it.
func TestGPFSBelowIsFound(t *testing.T) {
	table := []Mount{{Point: "/", Type: "ext4"}, {Point: "/mnt/gpfs1", Type: "gpfs"}, {Point: "/mnt/gpfs1/in", Type: "xfs"}, {Point: "/data", Type: "xfs"}}
	for path, want := range map[string]bool{"/": true, "/mnt": true, "/mnt/gpfs1": false, "/mnt/gpfs1/in": false, "/data": false, "/mnt/gpfs": false} {
		if got := archiveBelow(table, path); got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
}

// TestTheFolderOneIsInIsResolved goes into a folder by a link. A shell keeps the path with the
// link, and the table of mounts has the one without.
func TestTheFolderOneIsInIsResolved(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	real, link := filepath.Join(dir, "there", "real"), filepath.Join(dir, "link")
	if err := os.MkdirAll(filepath.Join(real, "in"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	for path, want := range map[string]string{".": real, "in": filepath.Join(real, "in"), "..": filepath.Join(dir, "there"), link: real, link + "/..": filepath.Join(dir, "there")} {
		if got, err := resolved(path); err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", path, got, err, want)
		}
	}
}

// TestAFolderBelowAClosedOneIsFound is in a folder while one above it is closed to the user.
func TestAFolderBelowAClosedOneIsFound(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nothing is closed to root")
	}
	above := filepath.Join(t.TempDir(), "above")
	in := filepath.Join(above, "in")
	if err := os.MkdirAll(in, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(in)
	if err := os.Chmod(above, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(above, 0o700)
	if d, err := Find("."); err != nil || d.Mount == "" {
		t.Errorf("%+v, %v", d, err)
	}
}

func TestWhatIsShownElsewhereIsFound(t *testing.T) {
	table := []Mount{
		{ID: 1, FS: 8, Root: "/", Point: "/"}, {ID: 2, FS: 8, Root: "/data/home", Point: "/home"}, {ID: 3, FS: 8, Root: "/", Point: "/mnt/all"},
		{ID: 4, FS: 9, Root: "/data", Point: "/other"}, {ID: 5, FS: 8, Root: "/srv/www", Point: "/www"},
	}
	for _, c := range []struct {
		id         int
		path, want string
	}{
		{1, "/data", "/home"},
		{1, "/data/home", "/home"},
		{1, "/data/home/me", ""},
		{1, "/dat", ""},
		{1, "/srv", "/www"},
		// The same folder by way of another mount of the disk.
		{3, "/mnt/all/data", "/home"},
		{3, "/mnt/all/usr", ""},
		{5, "/www/data", ""},
		// Another disk has a folder of this name.
		{4, "/other/home", ""},
		{7, "/data", ""},
	} {
		if got := strings.Join(Shown(table, c.id, c.path), " "); got != c.want {
			t.Errorf("%s on %d: %q, want %q", c.path, c.id, got, c.want)
		}
	}
}

func TestWhatIsMountedInAFolderIsFound(t *testing.T) {
	table := []Mount{{Point: "/"}, {Point: "/data"}, {Point: "/data/in"}, {Point: "/data/in/deep"}, {Point: "/database"}}
	for path, want := range map[string]string{
		"/data":         "/data/in /data/in/deep",
		"/data/in/deep": "",
		"/dat":          "",
		"/":             "/data /data/in /data/in/deep /database",
	} {
		if got := strings.Join(Below(table, path), " "); got != want {
			t.Errorf("in %s: %q, want %q", path, got, want)
		}
	}
}

// TestTheTableIsWhole reads that of this program, as the kernel writes it.
func TestTheTableIsWhole(t *testing.T) {
	all, err := Whole()
	some, err2 := Table("self")
	if err != nil || err2 != nil || len(all) == 0 || len(all) != len(some) {
		t.Errorf("%d and %d mounts, %v, %v", len(all), len(some), err, err2)
	}
}

// TestAPlaceIsTheSameByEachWay has a folder that two mounts show.
func TestAPlaceIsTheSameByEachWay(t *testing.T) {
	table := []Mount{{ID: 1, FS: 8, Root: "/", Point: "/"}, {ID: 2, FS: 8, Root: "/data/home", Point: "/home"}, {ID: 4, FS: 9, Root: "/data", Point: "/other"}}
	a, _ := PlaceOf(table, 1, "/data/home/me")
	b, _ := PlaceOf(table, 2, "/home/me")
	c, _ := PlaceOf(table, 4, "/other/home/me")
	if a != b || a == c || a != (Place{8, "/data/home/me"}) {
		t.Errorf("%v, %v and %v", a, b, c)
	}
	// What was deleted is not what has its name now. Of a server's folder that is not sure.
	for kind, shown := range map[string]bool{"ext4": false, "nfs4": true} {
		if got := a.ShownBy(Mount{FS: 8, Root: "/data/home/me//deleted", Type: kind}); got != shown {
			t.Errorf("a deleted one on %s: %v", kind, got)
		}
	}
	if !a.ShownBy(Mount{FS: 8, Root: "/data/home/me/in", Type: "ext4"}) {
		t.Error("one in it is not shown")
	}
	if p, ok := PlaceOf(table, 3, "/data"); ok {
		t.Errorf("on no mount: %v", p)
	}
}

// TestOnlyGPFSKeepsFilesOnTape asks of folders that are on other filesystems, and of none.
func TestOnlyGPFSKeepsFilesOnTape(t *testing.T) {
	for _, path := range []string{t.TempDir(), "/proc", "/", "/nothing/here"} {
		if Archive(path) {
			t.Errorf("%s is taken for GPFS", path)
		}
	}
}
