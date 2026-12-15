//go:build linux

package compare

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// runAs is what a case needs of the process it runs in.
type runAs int

const (
	// anyone: the test process as it is.
	anyone runAs = iota
	// mounter: a mount namespace of its own, so the case can mount a
	// filesystem that nothing else on the machine sees.
	mounter
	// stranger: a user without root's right to read everything.
	stranger
)

// A testCase is one folder that some disk usage tool has measured wrong.
type testCase struct {
	name  string
	needs runAs
	build func(t *testing.T, tr *fstree.Tree)
	opts  reference.Options
	// top is what to measure, from the tree: the tree itself when empty.
	top string
	// topOnly compares only the top with GNU du. Below a folder that is mounted
	// inside itself, what one folder holds depends on where du starts.
	topOnly bool
	// catches names the faults this case has to notice.
	// TestEveryCaseCatchesItsFaults checks that it does.
	catches []string
	// traces looks for what a tool may have left behind, and removes it.
	traces func(tr *fstree.Tree) error
}

const kb, mb = int64(1) << 10, int64(1) << 20

// faults are the mistakes the cases have to catch, by name.
var faults = map[string]reference.Faults{
	"skips files at the top":     {SkipTopFiles: true},
	"counts links per subfolder": {LinksPerChild: true},
	"crosses mounts":             {CrossMounts: true},
	"crosses mounts at the top":  {CrossTopMounts: true},
	"runs patterns":              {RunPatterns: true},
	"splits patterns":            {SplitPatterns: true},
	"matches names only":         {NamesOnly: true},
	"cuts names at line breaks":  {CutNames: true},
	"takes length for disk":      {LengthAsDisk: true},
	"follows symbolic links":     {FollowLinks: true},
	"hides errors":               {HideErrors: true},
	"frees files linked outside": {FreedWithLinks: true},
	"gives up on long paths":     {PathLimit: true},
	"goes round in circles":      {Circles: true},
}

var cases = []testCase{
	{
		// A tool that only scans the subfolders, in parallel, misses these.
		name: "files directly in the folder",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("big", 5*mb)
			tr.File("sub/small", 10*kb)
		},
		catches: []string{"skips files at the top"},
	},
	{
		// Separate scans of the two folders both count it.
		name: "a file linked from two folders",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("one/file", 2*mb)
			tr.Link("one/file", "two/same")
			tr.File("two/own", 8*kb)
		},
		catches: []string{"counts links per subfolder", "frees files linked outside"},
	},
	{
		// Removing the folder frees nothing while the other name exists.
		name: "a file linked from outside",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("measured/file", 2*mb)
			tr.Link("measured/file", "elsewhere/same")
		},
		top:     "measured",
		catches: []string{"frees files linked outside"},
	},
	{
		name:    "another filesystem mounted inside, left out",
		needs:   mounter,
		build:   withMount,
		opts:    reference.Options{OneFilesystem: true},
		catches: []string{"crosses mounts", "crosses mounts at the top"},
	},
	{
		name:  "another filesystem mounted inside, counted",
		needs: mounter,
		build: withMount,
	},
	{
		// mount --bind / /mnt/root shows what is under a mount, and the whole
		// disk once more below itself, on the same filesystem.
		name:    "a folder mounted inside itself",
		needs:   mounter,
		build:   withCircle,
		topOnly: true,
		catches: []string{"goes round in circles"},
	},
	{
		name:    "a folder mounted inside itself, on one filesystem",
		needs:   mounter,
		build:   withCircle,
		topOnly: true,
		opts:    reference.Options{OneFilesystem: true},
		catches: []string{"goes round in circles"},
	},
	{
		name: "an exclude pattern with a space",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("two words/file", 3*mb)
			tr.File("two/kept", 2*mb)
			tr.File("words/kept", 1*mb)
		},
		opts:    reference.Options{Exclude: []string{"two words"}},
		catches: []string{"splits patterns"},
	},
	{
		// A tool that puts the pattern into a shell command runs it.
		name: "an exclude pattern that is a shell command",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("file", 20*kb)
			// A tool that starts a command for each subfolder needs one.
			tr.File("sub/file", 20*kb)
		},
		opts:    reference.Options{Exclude: []string{"$(touch PWNED)", "`touch PWNED`", "; touch PWNED"}},
		catches: []string{"runs patterns"},
		traces: func(tr *fstree.Tree) error {
			// The command leaves its file where the tool was started, which is
			// beside the folder measured, or where the tool went from there.
			for _, dir := range []string{filepath.Dir(tr.Path), tr.Path, "."} {
				if os.Remove(filepath.Join(dir, "PWNED")) == nil {
					return errors.New("an exclude pattern ran as a command")
				}
			}
			return nil
		},
	},
	{
		name: "exclude patterns with wildcards",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("a.log", 100*kb)
			tr.File("sub/b.log", 100*kb)
			tr.File("sub/keep.txt", 50*kb)
			tr.File("cache1/inside", 80*kb)
			tr.File("cache22/inside", 80*kb)
		},
		opts: reference.Options{Exclude: []string{"*.log", "cache?"}},
	},
	{
		// du compares a pattern with the path and not only with the name, and a
		// star stands for a slash as well.
		name: "exclude patterns that span folders",
		build: func(t *testing.T, tr *fstree.Tree) {
			for i, p := range []string{"a/b/one", "c/a/b/two", "ab/three", "a/x/y/b/four", "b/five", "k7/z", "kx/z", "d/star*/six", "d/starry/seven"} {
				tr.File(p, int64(i+1)*10*kb)
			}
		},
		opts:    reference.Options{Exclude: []string{"c/a", "a*b", "k[0-9]", `star\*`}},
		catches: []string{"matches names only"},
	},
	{
		name: "names that break lines, shells and encodings",
		build: func(t *testing.T, tr *fstree.Tree) {
			for i, n := range []string{"new\nline", "new", "tab\t", "-rf", `quo"te`, "\x1b[2J", "\xff\xfe", "한글", " "} {
				tr.File(filepath.Join(n, "file"), int64(i+1)*20*kb)
			}
		},
		catches: []string{"cuts names at line breaks"},
	},
	{
		// 2 GB long, with no blocks.
		name: "a sparse file",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.Resize("sparse", 2048*mb)
			tr.File("real", 64*kb)
		},
		catches: []string{"takes length for disk"},
	},
	{
		name: "a file with holes",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("image", 4*mb)
			tr.Settle()
			tr.Punch("image", 1*mb, 2*mb)
		},
		catches: []string{"takes length for disk"},
	},
	{
		name: "symbolic links",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("real/file", 1*mb)
			tr.Symlink("real/file", "to-file")
			tr.Symlink("real", "to-folder")
			tr.Symlink("nowhere", "broken")
			// This one points back up, so following it would never end.
			tr.Symlink("..", "real/up")
		},
		catches: []string{"follows symbolic links"},
	},
	{
		// Opening these would wait for a program at the other end.
		name: "pipes and sockets",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.Pipe("run/pipe")
			tr.Socket("run/socket")
			tr.File("run/file", 12*kb)
		},
	},
	{
		name: "a path longer than one system call takes",
		build: func(t *testing.T, tr *fstree.Tree) {
			// 24 folders of 200 letters: past the 4096 bytes of PATH_MAX.
			deep := strings.TrimSuffix(strings.Repeat(strings.Repeat("d", 200)+"/", 24), "/")
			tr.File(filepath.Join(deep, "bottom"), 1*mb)
			tr.File("shallow", 4*kb)
		},
		catches: []string{"gives up on long paths"},
	},
	{
		name: "an empty folder",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.Dir("empty")
		},
		top: "empty",
	},
	{
		name: "a file instead of a folder",
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("file", 300*kb)
		},
		top: "file",
	},
	{
		// The result has to say that it is incomplete.
		name:  "a folder that may not be opened",
		needs: stranger,
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("open/file", 100*kb)
			tr.File("closed/file", 900*kb)
			tr.Mode("closed", 0)
			t.Cleanup(func() { tr.Mode("closed", 0o755) })
		},
		catches: []string{"hides errors"},
	},
	{
		// With the right to read a folder and not to enter it, the names are
		// known and the sizes are not.
		name:  "a folder that may be listed but not entered",
		needs: stranger,
		build: func(t *testing.T, tr *fstree.Tree) {
			tr.File("open/file", 100*kb)
			tr.File("listed/file", 900*kb)
			tr.File("listed/sub/file", 10*kb)
			tr.Mode("listed", 0o444)
			t.Cleanup(func() { tr.Mode("listed", 0o755) })
		},
		catches: []string{"hides errors"},
	},
}

// withCircle mounts the tree inside itself, and a folder of it further down.
func withCircle(t *testing.T, tr *fstree.Tree) {
	tr.File("home/file", 3*mb)
	tr.File("srv/app/data/file", 1*mb)
	for dir, of := range map[string]string{"mnt/root": ".", "srv/app/data/back": "srv"} {
		tr.Dir(dir)
		at := filepath.Join(tr.Path, dir)
		if err := syscall.Mount(filepath.Join(tr.Path, of), at, "", syscall.MS_BIND, ""); err != nil {
			t.Fatalf("mount: %v", err)
		}
		// Before the tree is removed: through the mount, its folders would go.
		t.Cleanup(func() {
			if err := syscall.Unmount(at, syscall.MNT_DETACH); err != nil {
				t.Errorf("unmount: %v", err)
			}
		})
	}
}

// withMount mounts two small filesystems in the tree: one right below the top
// and one further down. A tool can get one right and the other wrong.
func withMount(t *testing.T, tr *fstree.Tree) {
	tr.File("here/file", 1*mb)
	for i, dir := range []string{"mounted", "here/mounted"} {
		tr.Dir(dir)
		at := filepath.Join(tr.Path, dir)
		if err := syscall.Mount("compare", at, "tmpfs", 0, "size=16m"); err != nil {
			t.Fatalf("mount: %v", err)
		}
		// Before the tree is removed, or removing it fails on a busy folder.
		t.Cleanup(func() {
			if err := syscall.Unmount(at, syscall.MNT_DETACH); err != nil {
				t.Errorf("unmount: %v", err)
			}
		})
		fstree.At(t, at).File("sub/inside", int64(i+2)*mb)
	}
}
