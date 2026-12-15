//go:build linux

package scan

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

func TestTotalCountsWhatIsSharedOnce(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/own", 50_000)
	tr.File("a/sub/file", 30_000)
	tr.File("b/own", 70_000)
	tr.File("c/own", 10_000)
	tr.File("a/linked", 200_000)
	tr.Link("a/linked", "b/linked")
	tr.Link("a/linked", "c/deep/linked")
	tr.Settle()
	// What all three measure together is what the folder around them does,
	// without that folder itself.
	whole, err := reference.Measure(tr.Path, reference.Options{}, reference.Faults{})
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(tr.Path)
	if err != nil {
		t.Fatal(err)
	}
	want := whole.Folders["."].Disk - fi.Sys().(*syscall.Stat_t).Blocks*512

	for _, given := range [][]string{
		{"a", "b", "c"},
		{"c", "b", "a"},
		// Twice, and one inside another, before and after it.
		{"a", "b", "a", "c"},
		{"a/sub", "a", "b", "c"},
		{"a", "a/sub", "a/sub/file", "b", "c"},
		// A file that the folders have under other names.
		{"b/linked", "a", "b", "c"},
		{"a", "b", "c", "c/deep/linked"},
	} {
		others := map[tree.File]bool{}
		for _, g := range given {
			fi, err := os.Lstat(filepath.Join(tr.Path, g))
			if err != nil {
				t.Fatal(err)
			}
			st := fi.Sys().(*syscall.Stat_t)
			others[tree.File{Dev: uint64(st.Dev), Ino: st.Ino}] = true
		}
		var results []*Result
		for _, g := range given {
			r, err := Run(t.Context(), filepath.Join(tr.Path, g), Options{Others: others}, &Progress{})
			if err != nil {
				t.Fatal(err)
			}
			results = append(results, r)
		}
		sum := Total(results)
		if got, _ := sum.Disk.Exact(); got != want {
			t.Errorf("%q: %d on disk, want %d", given, got, want)
		}
		if got, _ := sum.Apparent.Exact(); got != whole.Folders["."].Apparent {
			t.Errorf("%q: %d long, want %d", given, got, whole.Folders["."].Apparent)
		}
		// Five folders below the top and five files.
		if got, _ := sum.Inodes.Exact(); got != 10 {
			t.Errorf("%q: %d inodes, want 10", given, got)
		}
	}
}

// TestTotalOfTwoFoldersThatHaveEachOther adds two folders up of which each is mounted
// somewhere in the other, and one that the first has.
func TestTotalOfTwoFoldersThatHaveEachOther(t *testing.T) {
	result := func(ino uint64, disk int64, met ...uint64) *Result {
		tr := tree.New(tree.Entry{Name: []byte("top"), Folder: true, Dev: 1, Ino: ino, Disk: disk}, tree.Options{})
		tr.Finish(0)
		r := &Result{Tree: tr, File: tree.File{Dev: 1, Ino: ino}}
		for _, m := range met {
			r.Met = append(r.Met, tree.File{Dev: 1, Ino: m})
		}
		return r
	}
	a, b, c := result(1, 100, 2, 3), result(2, 70, 1, 3), result(3, 5)
	for _, given := range [][]*Result{{a, b, c}, {c, a, b}, {a, c, b, a}} {
		if got, _ := Total(given).Disk.Min(); got != 100 {
			t.Errorf("%d, want 100", got)
		}
	}
	if got, _ := Total([]*Result{b, a}).Disk.Min(); got != 70 {
		t.Errorf("the other first: %d, want 70", got)
	}
}
