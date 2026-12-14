//go:build linux

package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/pattern"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// folders lists a tree's folders by their path from the top.
func folders(t *tree.Tree) map[string]tree.Sizes {
	found := map[string]tree.Sizes{}
	var visit func(id tree.ID, p string)
	visit = func(id tree.ID, p string) {
		found[p] = t.Sizes(id)
		first, n := t.Children(id)
		for i := range n {
			visit(first+tree.ID(i), path.Join(p, string(t.Name(first+tree.ID(i)))))
		}
	}
	visit(tree.Top, ".")
	return found
}

func TestAnyNumberOfReadersGivesTheSameSizes(t *testing.T) {
	tr := fstree.New(t)
	tr.Random(11, 400)
	want, err := reference.Measure(tr.Path, reference.Options{}, reference.Faults{})
	if err != nil {
		t.Fatal(err)
	}
	for _, readers := range []int{0, 1, 2, 7, 40} {
		res, err := Run(t.Context(), tr.Path, Options{Readers: readers}, &Progress{})
		if err != nil {
			t.Fatal(err)
		}
		got := folders(res.Tree)
		if len(got) != len(want.Folders) || len(res.Problems) > 0 || res.Left > 0 {
			t.Errorf("%d readers: %d folders, want %d (problems %v, left %d)", readers, len(got), len(want.Folders), res.Problems, res.Left)
		}
		for p, w := range want.Folders {
			if g := got[p]; g.Disk != ledger.Exactly(w.Disk) || g.Apparent != ledger.Exactly(w.Apparent) || g.Freed != ledger.Exactly(w.Freed) {
				t.Errorf("%d readers: %q is %v, want %v", readers, p, g, w)
			}
		}
	}
}

func TestProgressEndsAtTheTotal(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 100_000)
	tr.Link("a/file", "b/same")
	tr.File("c", 5000)
	tr.Settle()
	var p Progress
	res, err := Run(t.Context(), tr.Path, Options{}, &p)
	if err != nil {
		t.Fatal(err)
	}
	if disk, _ := res.Tree.Sizes(tree.Top).Disk.Exact(); p.Disk.Load() != disk {
		t.Errorf("progress ends at %d, the scan at %d", p.Disk.Load(), disk)
	}
	// Both names count here: the number only shows that something happens.
	if p.Inodes.Load() != 6 {
		t.Errorf("%d names, want 6", p.Inodes.Load())
	}
}

func TestFilesAreKeptDownToADepth(t *testing.T) {
	tr := fstree.New(t)
	tr.File("top", 1)
	tr.File("a/one", 1)
	tr.File("a/b/two", 1)
	for depth, want := range map[int][]string{
		0: {".", "a", "a/b"},
		1: {".", "a", "a/b", "top"},
		2: {".", "a", "a/b", "a/one", "top"},
		9: {".", "a", "a/b", "a/b/two", "a/one", "top"},
	} {
		res, err := Run(t.Context(), tr.Path, Options{FilesTo: depth}, &Progress{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for p := range folders(res.Tree) {
			got = append(got, p)
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("to depth %d: %q, want %q", depth, got, want)
		}
	}
}

func TestThePathGivenCanBeExcluded(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		{"*.log", "a.log", true},
		{"*.log", "/var/a.log", true},
		{"var/*", "/var/log/", true},
		{"*.log", "a.txt", false},
		// No pattern leaves out the folder one is in.
		{".*", ".", false},
		{".*", "..", false},
		{".*", "../", false},
		{"*", "/", false},
		{".*", ".cache", true},
		{".*", "../src", false},
	} {
		if got := (Options{Exclude: pattern.New([]string{c.pattern})}).Excluded(c.path); got != c.want {
			t.Errorf("%q on %q: %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestHiddenFilesCanBeLeftOutOfTheFolderOneIsIn(t *testing.T) {
	tr := fstree.New(t)
	tr.File(".hidden/file", 1)
	tr.File("a/file", 1)
	t.Chdir(tr.Path)
	for _, p := range []string{".*", ".?*", "./.*"} {
		res, err := Run(t.Context(), ".", Options{Exclude: pattern.New([]string{p})}, &Progress{})
		if err != nil {
			t.Fatal(err)
		}
		got := folders(res.Tree)
		if _, found := got["a"]; !found || len(got) != 2 {
			t.Errorf("without %q: %v, want the top and a", p, got)
		}
	}
}

func TestPatternsSeeThePathAsItWasGiven(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/x/b/file", 1)
	tr.File("a/y", 1)
	t.Chdir(tr.Path)
	for _, c := range []struct {
		pattern string
		want    []string
	}{
		{"a/x", []string{"."}},
		{"a*b", []string{".", "x"}},
		{"/x", []string{".", "x", "x/b"}},
	} {
		res, err := Run(t.Context(), "a/", Options{Exclude: pattern.New([]string{c.pattern})}, &Progress{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for p := range folders(res.Tree) {
			got = append(got, p)
		}
		if slices.Sort(got); !slices.Equal(got, c.want) {
			t.Errorf("without %q: %q, want %q", c.pattern, got, c.want)
		}
	}
}

// made is a source that a test makes up. Every folder has the names in it, and a
// name that ends in a slash is a folder.
type made struct {
	folders map[string][]string
	// before is called with each path that is read.
	before func(path string) error
}

func (m made) source() source {
	return source{top: tree.Entry{Name: []byte("top"), Folder: true, Disk: 1}, reader: func() reader { return m }}
}

func (m made) Close() {}

func (m made) Read(path string, skip files.Skip, each files.Each) error {
	if m.before != nil {
		if err := m.before(path); err != nil {
			return err
		}
	}
	for _, n := range m.folders[path] {
		var err error
		if strings.HasPrefix(n, "!") {
			err = syscall.EACCES
		}
		name, folder := strings.CutSuffix(n, "/")
		if !each(tree.Entry{Name: []byte(name), Folder: folder, Disk: 1}, err) {
			break
		}
	}
	return nil
}

func TestTheFirstLevelsAreReadFirst(t *testing.T) {
	m := made{folders: map[string][]string{
		"":      {"a/", "b/"},
		"a":     {"1/", "2/"},
		"b":     {"3/"},
		"a/1":   {"x/", "y/"},
		"a/2":   {"z/"},
		"b/3":   {"w/"},
		"b/3/w": {"deep/"},
	}}
	var order []string
	m.before = func(p string) error {
		order = append(order, p)
		return nil
	}
	run(t.Context(), "top", m.source(), Options{Readers: 1}, &Progress{})
	want := []string{"", "a", "b", "a/1", "a/2", "b/3", "b/3/w", "b/3/w/deep", "a/2/z", "a/1/y", "a/1/x"}
	if !slices.Equal(order, want) {
		t.Errorf("read in the order %q, want %q", order, want)
	}
}

func TestProblemsAreReportedByFolder(t *testing.T) {
	m := made{folders: map[string][]string{
		"":     {"open/", "closed/"},
		"open": {"!1", "!2", "3"},
	}}
	m.before = func(p string) error {
		if p == "closed" {
			return syscall.EACCES
		}
		return nil
	}
	res, _ := run(t.Context(), "top/", m.source(), Options{}, &Progress{})
	want := []Problem{{Path: "top/closed", Err: syscall.EACCES}, {Path: "top/open", Names: 2, Err: syscall.EACCES}}
	if !slices.Equal(res.Problems, want) {
		t.Errorf("problems %v, want %v", res.Problems, want)
	}
	for p, want := range map[string]ledger.Bytes{
		".":      ledger.AtLeast(4, ledger.Unreadable),
		"closed": ledger.AtLeast(1, ledger.Unreadable),
		"open":   ledger.AtLeast(2, ledger.Unreadable),
	} {
		if got := folders(res.Tree)[p].Disk; got != want {
			t.Errorf("%s: disk %v, want %v", p, got, want)
		}
	}
}

func TestMillionsOfProblemsTakeLittleMemory(t *testing.T) {
	m := made{folders: map[string][]string{}}
	for i := range maxProblems + 50 {
		m.folders[""] = append(m.folders[""], fmt.Sprint(i, "/"))
	}
	m.before = func(p string) error {
		if p != "" {
			return syscall.EACCES
		}
		return nil
	}
	res, _ := run(t.Context(), "top", m.source(), Options{}, &Progress{})
	if len(res.Problems) != maxProblems || res.More != 50 {
		t.Errorf("%d problems and %d more, want %d and 50", len(res.Problems), res.More, maxProblems)
	}
}

func TestAStoppedScanGivesWhatItHas(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	m := made{folders: map[string][]string{"": {"a/", "b/"}, "a": {"1", "2"}, "b": {"3/"}}}
	m.before = func(p string) error {
		if p == "b" {
			stop()
			// Not before the scan knows about it.
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	}
	res, done := run(ctx, "top", m.source(), Options{Readers: 1}, &Progress{})
	// The top, a, b, the two files in a, and 3.
	if got, want := res.Tree.Sizes(tree.Top).Disk, ledger.AtLeast(6, ledger.Interrupted); got != want || !done {
		t.Errorf("disk %v, want %v (done %v)", got, want, done)
	}
	if res.Left != 1 {
		t.Errorf("%d folders left, want 1", res.Left)
	}
}

func TestAScanThatMayNotStartGivesTheTop(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	m := made{before: func(p string) error { t.Errorf("read %q", p); return nil }}
	res, done := run(ctx, "top", m.source(), Options{}, &Progress{})
	if got, want := res.Tree.Sizes(tree.Top).Disk, ledger.AtLeast(1, ledger.Interrupted); got != want || !done {
		t.Errorf("disk %v, want %v (done %v)", got, want, done)
	}
}

// A network filesystem whose server is down answers after minutes, or never.
func TestAReaderThatHangsDoesNotHoldTheResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		answer := make(chan struct{})
		var late sync.WaitGroup
		late.Add(1)
		m := made{folders: map[string][]string{"": {"a/", "dead/", "z"}, "a": {"1"}, "dead": {"9"}}}
		m.before = func(p string) error {
			if p == "dead" {
				<-answer
				defer late.Done()
			}
			return nil
		}
		start := time.Now()
		res, done := run(ctx, "top", m.source(), Options{Readers: 3}, &Progress{})
		if took := time.Since(start); took != time.Minute+grace || done {
			t.Errorf("took %v (done %v)", took, done)
		}
		want := ledger.AtLeast(5, ledger.Interrupted)
		if got := res.Tree.Sizes(tree.Top).Disk; got != want {
			t.Errorf("disk %v, want %v", got, want)
		}
		// The answer comes when the result is already in use.
		close(answer)
		late.Wait()
		synctest.Wait()
		if got := res.Tree.Sizes(tree.Top).Disk; got != want {
			t.Errorf("disk %v after the late answer, want %v", got, want)
		}
	})
}

func TestRunOnAClosedFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can open every folder")
	}
	tr := fstree.New(t)
	tr.Dir("closed")
	tr.Mode("closed", 0)
	t.Cleanup(func() { tr.Mode("closed", 0o755) })
	p := filepath.Join(tr.Path, "closed")
	res, err := Run(t.Context(), p, Options{}, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 1 || res.Problems[0].Path != p || !errors.Is(res.Problems[0].Err, syscall.EACCES) || res.Left != 0 {
		t.Errorf("problems %v, left %d", res.Problems, res.Left)
	}
}
