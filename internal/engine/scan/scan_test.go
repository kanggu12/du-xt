//go:build linux

package scan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
		// The slash is part of what is compared, as in du.
		{"log", "log", true},
		{"log", "log/", false},
		{"log", "/var/log/", false},
		{"log/", "log/", true},
		{"*/", "log", false},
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
	return source{top: tree.Entry{Name: []byte("top"), Folder: true, Disk: 1}, reader: func() reader { return m }, stop: func() {}, most: func(int) {}, close: func() {}}
}

func (m made) Close() {}

func (m made) Read(at files.Place, skip files.Skip, each files.Each) (*files.Folder, error) {
	if m.before != nil {
		if err := m.before(at.Path); err != nil {
			return nil, err
		}
	}
	for _, n := range m.folders[at.Path] {
		var err error
		if strings.HasPrefix(n, "!") {
			err = syscall.EACCES
		}
		name, folder := strings.CutSuffix(n, "/")
		if !each(tree.Entry{Name: []byte(name), Folder: folder, Disk: 1}, err) {
			break
		}
	}
	return nil, nil
}

// TestTheFirstLevelsAreReadFirst takes folders from the list as one reader does. Below the
// first levels the newest comes first, or the next one by its number when there is one reader.
func TestTheFirstLevelsAreReadFirst(t *testing.T) {
	folders := map[string][]job{}
	for _, f := range []struct {
		path   string
		number uint64
	}{
		{"a", 9}, {"b", 8}, {"a/1", 7}, {"a/2", 6}, {"b/3", 5},
		{"a/1/x", 40}, {"a/1/y", 20}, {"a/2/z", 30}, {"b/3/w", 10}, {"b/3/w/deep", 25},
	} {
		dir, name := path.Split(f.path)
		dir = strings.TrimSuffix(dir, "/")
		folders[dir] = append(folders[dir], job{depth: 1 + strings.Count(f.path, "/"), dir: dir, name: name, file: tree.File{Ino: f.number}})
	}
	for most, want := range map[int][]string{
		0: {"", "a", "b", "a/1", "a/2", "b/3", "b/3/w", "b/3/w/deep", "a/2/z", "a/1/y", "a/1/x"},
		1: {"", "a", "b", "a/1", "a/2", "b/3", "b/3/w", "a/1/y", "b/3/w/deep", "a/2/z", "a/1/x"},
	} {
		s := &scan{most: most}
		s.ready.L = &s.mu
		var order []string
		for j, ok := s.next([]job{{}}, true); ok; j, ok = s.next(folders[j.path()], false) {
			order = append(order, j.path())
		}
		if !slices.Equal(order, want) {
			t.Errorf("at most %d: read in the order %q, want %q", most, order, want)
		}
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
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		m := made{folders: map[string][]string{"": {"a/", "b/"}, "a": {"1", "2"}, "b": {"3/"}}}
		m.before = func(p string) error {
			if p == "b" {
				stop()
				// Not before the scan knows about it.
				synctest.Wait()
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
	})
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

// hook is the real reader with something done before each folder.
type hook struct {
	*files.Reader
	before func(path string)
}

func (h hook) Read(at files.Place, skip files.Skip, each files.Each) (*files.Folder, error) {
	h.before(at.Path)
	return h.Reader.Read(at, skip, each)
}

// hooked is a folder as a source that does something before each folder in it is read.
func hooked(t *testing.T, path string, before func(path string)) source {
	t.Helper()
	top, err := files.Open(path, files.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return source{top: top.Entry, reader: func() reader { return hook{top.Reader(), before} }, stop: top.Stop, most: top.Most, close: top.Close}
}

// TestAFolderRenamedDuringTheScanIsMeasured renames a folder high up between the
// reading of it and of what is in it. Nothing left the folder that is measured.
func TestAFolderRenamedDuringTheScanIsMeasured(t *testing.T) {
	tr := fstree.New(t)
	for _, name := range []string{"one", "two", "three"} {
		tr.File("work/data/"+name+"/deep/file", 50_000)
	}
	tr.Settle()
	whole, err := Run(t.Context(), tr.Path, Options{}, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	// Before each of these is read, the folder above has another name.
	for _, at := range []string{"work", "work/data", "work/data/two", "work/data/two/deep"} {
		from, to := filepath.Join(tr.Path, "work"), filepath.Join(tr.Path, "done")
		src := hooked(t, tr.Path, func(p string) {
			if p == at {
				if err := os.Rename(from, to); err != nil {
					t.Error(err)
				}
			}
		})
		res, _ := run(t.Context(), tr.Path, src, Options{Readers: 1}, &Progress{})
		if got, want := res.Tree.Sizes(tree.Top).Disk, whole.Tree.Sizes(tree.Top).Disk; got != want || len(res.Problems) > 0 {
			t.Errorf("renamed before %s was read: %v, want %v (%v)", at, got, want, res.Problems)
		}
		if err := os.Rename(to, from); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAScanLeavesNoFolderOpen counts the open files after scans that ended, that were
// stopped with folders left to read, and that had a reader come back late.
func TestAScanLeavesNoFolderOpen(t *testing.T) {
	tr := fstree.New(t)
	for i := range 60 {
		tr.File(fmt.Sprintf("a%d/b/c/d/file", i), 1)
		tr.File(fmt.Sprintf("a%d/b/e/file", i), 1)
	}
	open := func() int {
		names, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skip(err)
		}
		return len(names)
	}
	before := open()
	if _, err := Run(t.Context(), tr.Path, Options{}, &Progress{}); err != nil {
		t.Fatal(err)
	}
	if after := open(); after != before {
		t.Errorf("a whole scan: %d files open, %d before", after, before)
	}

	ctx, stop := context.WithCancel(t.Context())
	var late sync.WaitGroup
	late.Add(1)
	closed := make(chan struct{})
	src := hooked(t, tr.Path, func(p string) {
		if p == "a7/b/c" {
			stop()
			// Back only when the result is out.
			late.Wait()
		}
	})
	end := src.close
	src.close = func() { end(); close(closed) }
	if _, done := run(ctx, tr.Path, src, Options{Readers: 3}, &Progress{}); done {
		t.Error("the scan waited for the reader")
	}
	late.Done()
	<-closed
	if after := open(); after != before {
		t.Errorf("a stopped scan: %d files open, %d before", after, before)
	}
}

// TestOnlyTheFirstFilesAreKept scans a folder of many files, some of them with several
// links, with all of them kept and with a few: the first by rank are the same, and what
// was left out is in the numbers of the folder.
func TestOnlyTheFirstFilesAreKept(t *testing.T) {
	tr := fstree.New(t)
	for i := range 300 {
		tr.File(fmt.Sprintf("f%03d", i), int64((i*37)%300)*1000)
	}
	tr.File("sub/in", 5000)
	for i := range 20 {
		tr.Link(fmt.Sprintf("f%03d", i*7), fmt.Sprintf("sub/l%d", i))
	}
	tr.Settle()
	rank := func(e tree.Entry) int64 { return e.Disk }
	all, err := Run(t.Context(), tr.Path, Options{FilesTo: 1, Files: true}, &Progress{})
	if err != nil {
		t.Fatal(err)
	}
	type file struct {
		name string
		disk int64
	}
	list := func(r *Result) (files []file) {
		first, n := r.Tree.Children(tree.Top)
		for i := range n {
			if id := first + tree.ID(i); r.Tree.IsFile(id) {
				disk, _ := r.Tree.Sizes(id).Disk.Exact()
				files = append(files, file{string(r.Tree.Name(id)), disk})
			}
		}
		slices.SortFunc(files, func(a, b file) int { return cmp.Or(cmp.Compare(b.disk, a.disk), strings.Compare(a.name, b.name)) })
		return files
	}
	whole := list(all)
	ranked := 0
	for _, f := range whole {
		if f.disk > 0 {
			ranked++
		}
	}
	for _, most := range []int{1, 7, 299, 1000} {
		few, err := Run(t.Context(), tr.Path, Options{FilesTo: 1, FilesMost: most, Rank: rank, Files: true}, &Progress{})
		if err != nil {
			t.Fatal(err)
		}
		kept := list(few)
		if len(kept) != min(most, ranked) || few.Dropped != ranked-len(kept) {
			t.Errorf("most %d: %d kept and %d dropped, of %d", most, len(kept), few.Dropped, ranked)
		}
		var sum int64
		for i, f := range kept {
			sum += f.disk
			// Of files of one size, the first by name.
			if f != whole[i] {
				t.Errorf("most %d: %v in place %d, want %v", most, f, i, whole[i])
			}
		}
		rest, _ := few.Tree.Files(tree.Top).Disk.Minus(few.Tree.Own()).Exact()
		var want int64
		for _, f := range whole {
			want += f.disk
		}
		if sum+rest != want || few.Tree.Sizes(tree.Top) != all.Tree.Sizes(tree.Top) {
			t.Errorf("most %d: %d and %d left, want %d; %v", most, sum, rest, want, few.Tree.Sizes(tree.Top))
		}
	}
}

// TestFoldersAreReadSideBySide holds a reader in one folder until another folder is being
// read as well. With one reader at a time that never happens.
func TestFoldersAreReadSideBySide(t *testing.T) {
	both := make(chan struct{})
	var reading atomic.Int32
	m := made{folders: map[string][]string{"": {"a/", "b/"}}}
	m.before = func(p string) error {
		if p == "" {
			return nil
		}
		if reading.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(10 * time.Second):
			t.Errorf("%s was read with nothing beside it", p)
		}
		return nil
	}
	if _, done := run(t.Context(), "top", m.source(), Options{Readers: 2}, &Progress{}); !done {
		t.Error("not done")
	}
}

// TestLargestNamesTheFilesOfOneFolder lists the largest files right in a folder, in order,
// and none of those further down.
func TestLargestNamesTheFilesOfOneFolder(t *testing.T) {
	tr := fstree.New(t)
	for i := range 2500 {
		tr.File(fmt.Sprintf("a-name-that-is-not-too-short-%04d", i), int64(i%50)*4096)
	}
	tr.File("sub/larger", 900_000)
	tr.File("biggest", 800_000)
	tr.File("left out.tmp", 850_000)
	tr.Settle()
	got, err := Largest(t.Context(), tr.Path, 3, Options{Exclude: pattern.New([]string{"*.tmp"})})
	if err != nil || len(got) != 3 {
		t.Fatalf("%v, %v", got, err)
	}
	for i, want := range []string{"biggest", "a-name-that-is-not-too-short-0049", "a-name-that-is-not-too-short-0099"} {
		if got[i].Name != want || got[i].Disk < 49*4096 || time.Since(got[i].Born) > time.Hour {
			t.Errorf("%d: %+v, want %s", i, got[i], want)
		}
	}
	if _, err := Largest(t.Context(), filepath.Join(tr.Path, "nothing"), 3, Options{}); !errors.Is(err, syscall.ENOENT) {
		t.Errorf("a folder that is not there: %v", err)
	}
}

// TestPlacesOfOtherFilesystemsAreCounted stays on the filesystem of /proc, in which others
// are mounted on most machines, and on one with none.
func TestPlacesOfOtherFilesystemsAreCounted(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/file", 1)
	res, err := Run(t.Context(), tr.Path, Options{Options: files.Options{OneFilesystem: true}}, &Progress{})
	if err != nil || len(res.Elsewhere) != 0 {
		t.Errorf("%v, %v", res.Elsewhere, err)
	}
	if _, err := os.Stat("/dev/pts/ptmx"); err != nil {
		t.Skip("nothing is mounted in /dev here")
	}
	res, err = Run(t.Context(), "/dev", Options{Options: files.Options{OneFilesystem: true}}, &Progress{})
	if err != nil || res.Elsewhere[tree.Top] == 0 {
		t.Errorf("/dev: %v, %v", res.Elsewhere, err)
	}
	// The first by name, and one that is mounted.
	if at, err := os.Stat(res.ElsewhereAt); err != nil || filepath.Dir(res.ElsewhereAt) != "/dev" || at.Sys().(*syscall.Stat_t).Dev == res.File.Dev {
		t.Errorf("at %q, %v", res.ElsewhereAt, err)
	}
}

// TestASlowDiskIsReadTheFasterWay scans made-up disks. One has an arm: it answers one
// question at a time, and takes longer when the next one is of another reader. One is far
// away: each answer takes its time, however many are asked at once. And one is quick.
func TestASlowDiskIsReadTheFasterWay(t *testing.T) {
	const folders = 6000
	m := made{folders: map[string][]string{}}
	for i := range folders {
		name := fmt.Sprint(i)
		m.folders[""] = append(m.folders[""], name+"/")
		m.folders[name] = []string{"a", "b"}
	}
	for _, c := range []struct {
		name string
		// disk gives what is called for each folder that is read.
		disk func() func(path string) error
		// one is whether a single reader has to be left at work, and within how long
		// the scan has to end.
		one    bool
		within time.Duration
		// asked is set when the number of readers was given on the command line.
		asked bool
	}{
		{"with an arm", func() func(string) error {
			// A channel, as time in the test stands still while a Mutex is waited for.
			arm := make(chan struct{}, 1)
			var asking atomic.Int32
			return func(string) error {
				asking.Add(1)
				defer asking.Add(-1)
				arm <- struct{}{}
				defer func() { <-arm }()
				if asking.Load() > 1 {
					time.Sleep(10 * time.Millisecond)
				}
				time.Sleep(10 * time.Millisecond)
				return nil
			}
		}, true, 75 * time.Second, false},
		{"far away", func() func(string) error {
			return func(string) error { time.Sleep(50 * time.Millisecond); return nil }
		}, false, 25 * time.Second, false},
		{"far away, with a number given", func() func(string) error {
			return func(string) error { time.Sleep(50 * time.Millisecond); return nil }
		}, false, 19 * time.Second, true},
		{"quick", func() func(string) error { return nil }, false, time.Second, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			m.before = c.disk()
			src, last := m.source(), -1
			src.most = func(n int) { last = n }
			start := time.Now()
			res, done := run(t.Context(), "top", src, Options{Readers: 16, paced: !c.asked}, &Progress{})
			took := time.Since(start)
			if n, _ := res.Tree.Sizes(tree.Top).Inodes.Exact(); !done || n != 1+3*folders {
				t.Errorf("%s: %d names, want %d", c.name, n, 1+3*folders)
			}
			if c.one != (last == 1) || took > c.within {
				t.Errorf("%s: one reader %v, want %v; %v", c.name, last == 1, c.one, took)
			}
			// Nothing of the pace is left when the scan is over.
			synctest.Wait()
		})
	}
}

// TestASweepGoesOneWay takes folders by their numbers from where the last one was, and starts
// again at the lowest. Those that are found on the way join it where they belong.
func TestASweepGoesOneWay(t *testing.T) {
	var s sweep
	add := func(numbers ...uint64) {
		for _, n := range numbers {
			s.add([]job{{file: tree.File{Ino: n}}})
		}
	}
	add(50, 20, 90, 70)
	var got []uint64
	for len(s.ahead)+len(s.behind) > 0 {
		n := s.next().file.Ino
		got = append(got, n)
		if len(got) == 2 {
			add(60, 10, 50)
		}
	}
	if want := []uint64{20, 50, 50, 60, 70, 90, 10}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// disk is a made-up one for larger trees: the top has folders with so many files each, and
// wait takes the time that some names of a folder need. arm is for a disk that has one.
type disk struct {
	files []int
	arm   chan struct{}
	wait  func(d disk, folder, names int)
}

func (d disk) Close() {}

func (d disk) Read(at files.Place, _ files.Skip, each files.Each) (*files.Folder, error) {
	if at.Path == "" {
		for i := range d.files {
			each(tree.Entry{Name: []byte(fmt.Sprint(i)), Folder: true, Ino: uint64(i + 10)}, nil)
		}
		return nil, nil
	}
	i, _ := strconv.Atoi(at.Path)
	// Some names at a time, so that the test is quick.
	for n := 0; n < d.files[i]; n += 100 {
		names := min(100, d.files[i]-n)
		d.wait(d, i, names)
		for k := range names {
			each(tree.Entry{Name: []byte(fmt.Sprint(n + k)), Links: 1}, nil)
		}
	}
	return nil, nil
}

// took is how long a scan of the disk takes with 16 readers, and with the pace.
func (d disk) took(t *testing.T) (plain, paced time.Duration) {
	for _, with := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			// Time stands still for a channel from outside the test.
			d.arm = make(chan struct{}, 1)
			src := source{top: tree.Entry{Name: []byte("top"), Folder: true, Disk: 1}, reader: func() reader { return d }, stop: func() {}, most: func(int) {}, close: func() {}}
			start := time.Now()
			run(t.Context(), "top", src, Options{Readers: 16, paced: with}, &Progress{})
			if plain == 0 {
				plain = time.Since(start)
			} else {
				paced = time.Since(start)
			}
		})
	}
	return plain, paced
}

// TestLargeFoldersFarAwayKeepAllReaders scans a disk over a network with folders that take
// longer than a trial. What the other readers finish in it is not the work of the one, also
// when the disk is faster just then, as others use it too.
func TestLargeFoldersFarAwayKeepAllReaders(t *testing.T) {
	for _, c := range []struct {
		folders, least, most int
		answer               time.Duration
	}{
		{100, 2000, 6000, 5 * time.Millisecond},
		{400, 200, 2000, 20 * time.Millisecond},
	} {
		for seed := range uint64(3) {
			r := rand.New(rand.NewPCG(seed, 1))
			d := disk{wait: func(_ disk, _, names int) {
				took := time.Duration(names) * c.answer
				// It is slow for four seconds, and fast for the next four.
				if time.Now().Unix()/4%2 == 0 {
					took *= 2
				}
				time.Sleep(took)
			}}
			for range c.folders {
				d.files = append(d.files, c.least+r.IntN(c.most-c.least))
			}
			if plain, paced := d.took(t); paced > plain+plain/20 {
				t.Errorf("%d folders of %d to %d files, seed %d: %v, and %v without the pace", c.folders, c.least, c.most, seed, paced, plain)
			}
		}
	}
}

// TestASecondDiskIsLookedAtAgain scans a disk with an arm and then one that answers many at
// once, as for a computer with both.
func TestASecondDiskIsLookedAtAgain(t *testing.T) {
	const onArm = 3000
	d := disk{files: slices.Repeat([]int{20}, onArm+100_000)}
	d.wait = func(d disk, folder, _ int) {
		if folder >= onArm {
			time.Sleep(2 * time.Millisecond)
			return
		}
		took := 10 * time.Millisecond
		// It comes from the place of another reader.
		if len(d.arm) > 0 {
			took *= 2
		}
		d.arm <- struct{}{}
		time.Sleep(took)
		<-d.arm
	}
	// It is seen at once, and not at the next try.
	if plain, paced := d.took(t); paced > plain*3/4 {
		t.Errorf("%v, and %v without the pace", paced, plain)
	}
}

// TestALargeFolderIsCountedAsItIsRead looks at the progress in the middle of one folder.
func TestALargeFolderIsCountedAsItIsRead(t *testing.T) {
	var p Progress
	read := 0
	d := disk{files: []int{1000}, wait: func(_ disk, _, names int) {
		if n := p.Inodes.Load(); n < int64(read) {
			t.Errorf("%d names are counted, and %d were read", n, read)
		}
		read += names
	}}
	src := source{top: tree.Entry{Name: []byte("top"), Folder: true, Disk: 1}, reader: func() reader { return d }, stop: func() {}, most: func(int) {}, close: func() {}}
	run(t.Context(), "top", src, Options{Readers: 1}, &p)
	if n := p.Inodes.Load(); n != 1002 {
		t.Errorf("%d names at the end, want 1002", n)
	}
}

// TestThePaceEndsWithAStop stops a slow scan while a reader hangs, on a server that does not
// answer for an hour. Nothing looks at the rate in that time.
func TestThePaceEndsWithAStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// last is when the number of readers was set the last time, after the start.
		var last atomic.Int64
		start := time.Now()
		d := disk{files: slices.Repeat([]int{100}, 16), wait: func(disk, int, int) { time.Sleep(time.Hour) }}
		src := source{top: tree.Entry{Name: []byte("top"), Folder: true, Disk: 1}, reader: func() reader { return d }, stop: func() {}, most: func(int) { last.Store(int64(time.Since(start))) }, close: func() {}}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if _, done := run(ctx, "top", src, Options{Readers: 16, paced: true}, &Progress{}); done {
			t.Error("the scan ended while a reader hangs")
		}
		time.Sleep(2 * time.Hour)
		if at := time.Duration(last.Load()); at > 10*time.Second {
			t.Errorf("the number of readers was still set %v after the start", at)
		}
	})
}

// TestAFolderThatDoesNotAnswerIsLeft has the folder hang as it is opened, as on a server that does
// not answer: the scan does not wait past its ctx.
func TestAFolderThatDoesNotAnswerIsLeft(t *testing.T) {
	never := make(chan struct{})
	real := openTop
	openTop = func(string, files.Options) (*files.Top, error) { <-never; return nil, nil }
	t.Cleanup(func() { openTop = real })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if r, err := Run(ctx, t.TempDir(), Options{}, &Progress{}); r != nil || !errors.Is(err, ErrUnanswered) || time.Since(start) > 2*time.Second {
		t.Errorf("%v, %v after %v", r, err, time.Since(start))
	}
	// One that answers is measured.
	openTop = real
	if r, err := Run(t.Context(), t.TempDir(), Options{}, &Progress{}); r == nil || err != nil {
		t.Errorf("%v, %v", r, err)
	}
}
