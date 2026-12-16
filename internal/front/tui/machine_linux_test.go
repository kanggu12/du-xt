//go:build throwaway

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// real is a tree with folders and files, which the test is in.
func real(t *testing.T) *fstree.Tree {
	t.Helper()
	tr := fstree.New(t)
	tr.File("large/in/deep/file", 900_000)
	tr.File("large/in/other", 500_000)
	tr.File("middle/file", 600_000)
	tr.File("small/file", 10_000)
	tr.File("one.log", 200_000)
	tr.File("two.log", 100_000)
	tr.Symlink("large", "link")
	tr.Settle()
	t.Chdir(tr.Path)
	return tr
}

// left are the paths of a tree that are still there.
func left(t *testing.T, tr *fstree.Tree) string {
	t.Helper()
	var list []string
	for _, name := range []string{"large/in/deep/file", "large/in/other", "large/in", "middle/file", "middle", "small/file", "one.log", "two.log", "link"} {
		if _, err := os.Lstat(filepath.Join(tr.Path, name)); err == nil {
			list = append(list, name)
		}
	}
	return strings.Join(list, " ")
}

// open is the screen on a real folder, measured.
func open(t *testing.T, top string) model {
	t.Helper()
	m := newModel(t.Context(), Machine{Options: scan.Options{Options: files.Options{OneFilesystem: true}}}, top)
	m.width, m.height = 120, 32
	cmd := m.measure(false)
	return step(step(m, cmd), m.findDisk())
}

// TestTheScreenDeletesWhatIsMarked goes all the way on real folders, with the folder given in
// several ways.
func TestTheScreenDeletesWhatIsMarked(t *testing.T) {
	for _, way := range []string{"whole", "here", "by a link"} {
		tr := real(t)
		top := tr.Path
		switch way {
		case "here":
			top = "."
		case "by a link":
			top = filepath.Join(t.TempDir(), "way")
			if err := os.Symlink(tr.Path, top); err != nil {
				t.Fatal(err)
			}
		}
		m := open(t, top)
		if way == "by a link" {
			// The command line follows it.
			m.b = Machine{Options: scan.Options{Options: files.Options{OneFilesystem: true, Follow: true}}}
			cmd := m.measure(false)
			m = step(m, cmd)
		}
		// A folder in a folder, and another one.
		m = run(t, m, "right", "right", "d", "left", "left", "down", "d", "c")
		all := left(t, tr)
		if len(m.del.plan.Going()) != 2 || !strings.Contains(all, "deep") {
			t.Fatalf("%s: %+v, left %s", way, m.del.plan.Items[0], all)
		}
		m = run(t, m, "y", "e", "s", "enter")
		if got := left(t, tr); got != "large/in/other large/in small/file one.log two.log link" {
			t.Errorf("%s: left %s\n%s", way, got, text(m))
		}
		if m.del.result == nil || !m.del.result.Whole() || m.del.result.Items != 4 {
			t.Errorf("%s: %+v", way, m.del.result)
		}
		m = run(t, m, "esc")
		if s := text(m); strings.Contains(s, "middle") || !strings.Contains(s, "large/") {
			t.Errorf("%s: %s", way, s)
		}
		// One of the files right in it.
		m = run(t, m, "home", "down")
		for r, _ := m.selected(); !r.files; r, _ = m.selected() {
			m = run(t, m, "down")
		}
		m = run(t, m, "right", "d", "c", "y", "e", "s", "enter", "esc")
		if got := left(t, tr); got != "large/in/other large/in small/file two.log link" || !m.inFiles || strings.Contains(text(m), "one.log") {
			t.Errorf("%s: left %s\n%s", way, got, text(m))
		}
	}
}

// TestAReviewThatWasLeftCanDeleteNothing keeps the plan of a review that Esc closed, and one
// that came too late.
func TestAReviewThatWasLeftCanDeleteNothing(t *testing.T) {
	tr := real(t)
	all := left(t, tr)
	m := run(t, open(t, tr.Path), "d", "c")
	plan := m.del.plan
	run(t, m, "esc")
	if r := plan.Delete(t.Context(), &remove.Progress{}); r.Items != 0 || left(t, tr) != all {
		t.Errorf("deleted %d: left %s", r.Items, left(t, tr))
	}
	m = run(t, open(t, tr.Path), "d")
	m, cmd := press(t, m, "c")
	late := cmd().(plannedMsg)
	m, _ = press(t, m, "esc")
	m.Update(late)
	if late.plan == nil {
		return
	}
	if r := late.plan.Delete(t.Context(), &remove.Progress{}); r.Items != 0 || left(t, tr) != all {
		t.Errorf("a late one deleted %d: left %s", r.Items, left(t, tr))
	}
}

// TestAFolderPutInItsPlaceStays changes a folder between the review and the word.
func TestAFolderPutInItsPlaceStays(t *testing.T) {
	tr := real(t)
	m := run(t, open(t, tr.Path), "d", "c", "y", "e", "s")
	if err := os.Rename(filepath.Join(tr.Path, "large"), filepath.Join(tr.Path, "kept")); err != nil {
		t.Fatal(err)
	}
	tr.File("large/new", 10)
	m = run(t, m, "enter")
	if _, err := os.Lstat(filepath.Join(tr.Path, "large/new")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Join(tr.Path, "kept/in/deep/file")); err != nil {
		t.Error(err)
	}
	if s := text(m); !strings.Contains(strings.Join(strings.Fields(s), " "), "large: it is not the one that was looked at any more") {
		t.Errorf("%s", s)
	}
}
