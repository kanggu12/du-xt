//go:build linux

package fstree

import (
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"syscall"
	"testing"
)

// list describes every name in a tree: its type, its length and its number of
// links. Blocks are left out, as the filesystem decides on those.
func list(t *testing.T, tr *Tree) map[string]string {
	t.Helper()
	found := map[string]string{}
	// Not os.DirFS, which refuses names that are not UTF-8.
	err := filepath.WalkDir(tr.Path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		p, err = filepath.Rel(tr.Path, p)
		if err != nil {
			return err
		}
		// A folder's length depends on the filesystem.
		if d.IsDir() {
			found[p] = "folder"
			return nil
		}
		found[p] = fmt.Sprintf("%v, %d bytes, %d links", fi.Mode(), fi.Size(), fi.Sys().(*syscall.Stat_t).Nlink)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheSameSeedGivesTheSameTree(t *testing.T) {
	first, again, other := New(t), New(t), New(t)
	first.Random(7, 200)
	again.Random(7, 200)
	other.Random(8, 200)
	want := list(t, first)
	if got := list(t, again); !maps.Equal(want, got) {
		t.Errorf("seed 7 gave two trees:\n%v\n%v", want, got)
	}
	if maps.Equal(want, list(t, other)) {
		t.Error("seeds 7 and 8 gave the same tree")
	}
}
