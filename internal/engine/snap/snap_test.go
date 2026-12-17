package snap

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// folder is one folder for a tree made by build.
type folder struct {
	path string
	disk int64
	id   tree.Identity
	// empty is how many empty files it has.
	empty int
}

// add puts a folder's empty files in its contents.
func (f folder) add(c *tree.Contents) {
	for i := range f.empty {
		c.Add(tree.Entry{Name: fmt.Appendf(nil, "empty%d", i), Ino: uint64(1000 + i), Links: 1}, false)
	}
}

// build makes a finished tree of folders. The parent of each comes before it.
// A folder whose disk is below 0 could not be read.
func build(t *testing.T, folders ...folder) *tree.Tree {
	t.Helper()
	tr := tree.New(tree.Entry{Name: []byte("/top"), Folder: true, Ino: 1, Born: 1}, tree.Options{Identity: true})
	ids := map[string]tree.ID{"": tree.Top}
	byParent, byPath := map[string][]folder{}, map[string]folder{}
	var order []string
	for _, f := range folders {
		byPath[f.path] = f
		parent := ""
		if i := bytes.LastIndexByte([]byte(f.path), '/'); i >= 0 {
			parent = f.path[:i]
		}
		if _, ok := byParent[parent]; !ok {
			order = append(order, parent)
		}
		byParent[parent] = append(byParent[parent], f)
	}
	for _, parent := range order {
		id, ok := ids[parent]
		if !ok {
			t.Fatalf("%q comes before its parent", parent)
		}
		c := tr.Contents()
		byPath[parent].add(&c)
		kids := byParent[parent]
		for _, f := range kids {
			name := f.path[len(parent):]
			if parent != "" {
				name = name[1:]
			}
			c.Add(tree.Entry{Name: []byte(name), Folder: true, Disk: max(f.disk, 0), Ino: f.id.Ino, Born: f.id.Born}, false)
		}
		first, _ := tr.Fill(id, &c)
		for i, f := range kids {
			ids[f.path] = first + tree.ID(i)
		}
	}
	// What was not filled is not read.
	for _, f := range folders {
		if _, ok := byParent[f.path]; !ok && f.disk >= 0 {
			c := tr.Contents()
			f.add(&c)
			tr.Fill(ids[f.path], &c)
		}
	}
	tr.Finish(ledger.Unreadable)
	return tr
}

// all reads a source to the end.
func all(t *testing.T, s Source) []Folder {
	t.Helper()
	var got []Folder
	for f, ok := s.Next(); ok; f, ok = s.Next() {
		f.Path = bytes.Clone(f.Path)
		got = append(got, f)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

// saved writes a tree and returns the file.
func saved(t *testing.T, h Header, tr *tree.Tree) []byte {
	t.Helper()
	var b bytes.Buffer
	if _, err := Write(&b, h, Walk(tr)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestCompareKeepsAFolderBeforeWhatIsInIt(t *testing.T) {
	paths := []string{"", "a", "a/b", "a/b/c", "a-b", "a.b", "a0", "b", "b/a"}
	shuffled := slices.Clone(paths)
	slices.Reverse(shuffled)
	slices.SortFunc(shuffled, func(a, b string) int { return Compare([]byte(a), []byte(b)) })
	if !slices.Equal(shuffled, paths) {
		t.Errorf("%q", shuffled)
	}
}

func TestASavedScanReadsBackTheSame(t *testing.T) {
	tr := build(t,
		folder{"b", 100, tree.Identity{Ino: 5, Born: 50}, 0},
		folder{"a-b", 30, tree.Identity{}, 0},
		folder{"a", 10, tree.Identity{Ino: 3, Born: 30}, 0},
		folder{"a/line\nbreak", 20, tree.Identity{Ino: 4}, 0},
		folder{"a/\xff\xfe", -1, tree.Identity{Ino: 6, Born: 60}, 0},
	)
	h := Header{Top: "/top", At: time.Unix(0, 1_765_000_000_123_456_789), Complete: false,
		Options: Options{OneFilesystem: true, Exclude: []string{"*.tmp", "cache"}}}
	file := saved(t, h, tr)
	want := all(t, Walk(tr))
	var paths []string
	for _, f := range want {
		paths = append(paths, string(f.Path))
	}
	if wantPaths := []string{"", "a", "a/line\nbreak", "a/\xff\xfe", "a-b", "b"}; !slices.Equal(paths, wantPaths) {
		t.Fatalf("walked %q, want %q", paths, wantPaths)
	}
	r, err := Open(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Header(); got.Top != h.Top || !got.At.Equal(h.At) || got.Complete || !got.Options.Equal(h.Options) {
		t.Errorf("header %+v, want %+v", got, h)
	}
	got := all(t, r)
	if !slices.EqualFunc(got, want, func(a, b Folder) bool { return bytes.Equal(a.Path, b.Path) && a.Sizes == b.Sizes && a.ID == b.ID }) {
		t.Errorf("read back\n%+v\nwant\n%+v", got, want)
	}
	// The folder that was not read, and the ones above it, are ranges.
	if _, exact := got[0].Disk.Exact(); exact || got[0].Disk.Why() != ledger.Unreadable {
		t.Errorf("top %+v", got[0].Disk)
	}
}

func TestADamagedFileIsRefused(t *testing.T) {
	tr := build(t, folder{"a", 10, tree.Identity{}, 0}, folder{"a/b", 20, tree.Identity{}, 0})
	file := saved(t, Header{Top: "/top"}, tr)
	read := func(b []byte) error {
		r, err := Open(bytes.NewReader(b))
		if err != nil {
			return err
		}
		for _, ok := r.Next(); ok; _, ok = r.Next() {
		}
		return r.Err()
	}
	if err := read(file); err != nil {
		t.Fatal(err)
	}
	// Every byte changed and every length cut short is noticed.
	for i := range file {
		b := slices.Clone(file)
		b[i] ^= 0x10
		if err := read(b); err == nil {
			t.Errorf("byte %d changed: no error", i)
		}
		if err := read(file[:i]); err == nil {
			t.Errorf("cut at %d: no error", i)
		}
	}
	b := slices.Clone(file)
	b[len(magic)] = versionAs + 1
	if err := read(b); err == nil || errors.Is(err, ErrDamaged) {
		t.Errorf("a later version: %v", err)
	}
}

// TestTheHeaderKeepsWhatThePatternsSaw writes scans whose patterns were compared with the path that
// was given. Only where that says something does the file have a form of its own.
func TestTheHeaderKeepsWhatThePatternsSaw(t *testing.T) {
	tr := build(t, folder{"a", 1, tree.Identity{}, 0})
	for _, c := range []struct {
		exclude  []string
		as, want string
		form     byte
	}{
		{nil, ".", "", version},
		{[]string{"*.tmp"}, ".", "", version},
		{[]string{"*.tmp", "./cache"}, ".", ".", versionAs},
		{[]string{"/top/cache"}, "/top", "/top", versionAs},
		{[]string{"/link/cache"}, "/link", "/link", versionAs},
		// As programs before 0.3.1 wrote it, where nobody knows.
		{[]string{"./cache"}, "", "", version},
		{[]string{"/top/cache"}, "", "", version},
	} {
		file := saved(t, Header{Top: "/top", Options: Options{Exclude: c.exclude}.With(c.as)}, tr)
		r, err := Open(bytes.NewReader(file))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Header().Options.As; got != c.want || file[len(magic)] != c.form || len(all(t, r)) != 2 {
			t.Errorf("%q with %q: %q in a file of version %d", c.exclude, c.as, got, file[len(magic)])
		}
	}
	one, other := Options{Exclude: []string{"./a"}}.With("."), Options{Exclude: []string{"./a"}}.With("/top")
	if one.Equal(other) || !one.Equal(one) || !one.Equal(Options{Exclude: []string{"./a"}}) {
		t.Error("the same pattern leaves out other files for another path")
	}
}

// listed is a Source with the folders of a list.
type listed []Folder

func (l *listed) Next() (f Folder, ok bool) {
	if len(*l) == 0 {
		return f, false
	}
	f, *l = (*l)[0], (*l)[1:]
	return f, true
}

func (*listed) Err() error { return nil }

// TestAPathOfAnyLengthIsReadBack has folders whose paths take over 1 MiB, and share as much.
func TestAPathOfAnyLengthIsReadBack(t *testing.T) {
	long := strings.Repeat(strings.Repeat("n", 250)+"/", 5000)
	var want []string
	var folders listed
	for _, path := range []string{"", long + "a", long + "a/b", long + "c"} {
		want = append(want, path)
		folders = append(folders, Folder{Path: []byte(path)})
	}
	var b bytes.Buffer
	if _, err := Write(&b, Header{Top: "/top"}, &folders); err != nil {
		t.Fatal(err)
	}
	r, err := Open(&b)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for f, ok := r.Next(); ok; f, ok = r.Next() {
		got = append(got, string(f.Path))
	}
	if r.Err() != nil || !slices.Equal(got, want) {
		t.Errorf("%d folders, %v", len(got), r.Err())
	}
}

// TestTwoThatWriteAtOnceLeaveOneWhole writes two scans into one file again and again, while a third
// program reads it.
func TestTwoThatWriteAtOnceLeaveOneWhole(t *testing.T) {
	name := filepath.Join(t.TempDir(), "one.duxt")
	scans := make([][]byte, 2)
	for i := range scans {
		var folders []folder
		for j := range 3000 * (i + 1) {
			folders = append(folders, folder{fmt.Sprintf("%x", sha256.Sum256([]byte{byte(i), byte(j), byte(j >> 8)})), int64(j), tree.Identity{Ino: uint64(i*j + 1)}, 0})
		}
		scans[i] = saved(t, Header{Top: "/top"}, build(t, folders...))
	}
	write := func(b []byte) error {
		f, err := CreateAt(name)
		if err != nil {
			return err
		}
		f.Write(b)
		_, err = f.Keep()
		return err
	}
	if err := write(scans[0]); err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	for _, b := range scans {
		all.Go(func() {
			for range 30 {
				if err := write(b); err != nil {
					t.Error(err)
				}
			}
		})
	}
	for range 100 {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := files.Lock(f, false); err != nil {
			t.Error(err)
		}
		b, _ := io.ReadAll(f)
		f.Close()
		if !bytes.Equal(b, scans[0]) && !bytes.Equal(b, scans[1]) {
			t.Fatalf("a mix of both, %d bytes", len(b))
		}
	}
	all.Wait()
}

// changes lists the changes for reading.
func changes(cs []Change) []string {
	var lines []string
	for _, c := range cs {
		before, _ := c.Before.Disk.Exact()
		after, _ := c.After.Disk.Exact()
		line := fmt.Sprintf("%s %v>%v %d>%d", c.Path, c.Was, c.Is, before, after)
		if c.From != nil {
			line += " from " + string(c.From)
		}
		lines = append(lines, line)
	}
	return lines
}

func TestDiffFindsWhatChangedAndWhatMoved(t *testing.T) {
	before := build(t,
		folder{"same", 10, tree.Identity{Ino: 2, Born: 2}, 1},
		folder{"grew", 10, tree.Identity{Ino: 3, Born: 3}, 0},
		folder{"more", 10, tree.Identity{Ino: 8, Born: 8}, 0},
		folder{"gone", 10, tree.Identity{Ino: 4, Born: 4}, 0},
		folder{"old", 10, tree.Identity{Ino: 5, Born: 5}, 0},
		folder{"old/in", 5, tree.Identity{Ino: 6, Born: 6}, 0},
		folder{"old/up", 5, tree.Identity{Ino: 10, Born: 10}, 0},
		// Without a time of birth, an inode number may have been given again.
		folder{"undated", 10, tree.Identity{Ino: 7}, 0},
	)
	after := build(t,
		folder{"same", 10, tree.Identity{Ino: 2, Born: 2}, 1},
		folder{"grew", 30, tree.Identity{Ino: 3, Born: 3}, 0},
		// One more file that takes no room is a change too.
		folder{"more", 10, tree.Identity{Ino: 8, Born: 8}, 1},
		folder{"new", 40, tree.Identity{Ino: 9, Born: 9}, 0},
		folder{"moved", 10, tree.Identity{Ino: 5, Born: 5}, 0},
		// This one went along, and the other grew as well.
		folder{"moved/in", 5, tree.Identity{Ino: 6, Born: 6}, 0},
		folder{"moved/up", 8, tree.Identity{Ino: 10, Born: 10}, 0},
		folder{"elsewhere", 10, tree.Identity{Ino: 7}, 0},
	)
	got, err := Diff(Walk(before), Walk(after))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		" true>true 70>123",
		"elsewhere false>true 0>10",
		"gone true>false 10>0",
		"grew true>true 10>30",
		"more true>true 10>10",
		"moved true>true 20>23 from old",
		"moved/up true>true 5>8 from old/up",
		"new false>true 0>40",
		"undated true>false 10>0",
	}
	if g := changes(got); !slices.Equal(g, want) {
		t.Errorf("got\n%q\nwant\n%q", g, want)
	}
	if g := got[3].Grew(); g != ledger.Exactly(20) {
		t.Errorf("grew by %v", g)
	}
	// A scan read from a file compares the same as one walked.
	r, err := Open(bytes.NewReader(saved(t, Header{}, before)))
	if err != nil {
		t.Fatal(err)
	}
	again, err := Diff(r, Walk(after))
	if err != nil || !slices.Equal(changes(again), want) {
		t.Errorf("from a file: %q, %v", changes(again), err)
	}
}

func TestTheStoreFindsTheScanForATime(t *testing.T) {
	s := Store{t.TempDir()}
	day := 24 * time.Hour
	now := time.Date(2026, 12, 15, 10, 0, 0, 123, time.Local)
	for _, back := range []time.Duration{9 * day, 2 * day, time.Hour} {
		f, err := s.Create("/data/a b", now.Add(-back))
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("x")
		if _, err := f.Keep(); err != nil {
			t.Fatal(err)
		}
	}
	// A scan that was never finished, and another folder's, are not listed.
	if f, err := s.Create("/data/a b", now); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	if f, err := s.Create("/data", now); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	saved, err := s.List("/data/a b")
	if err != nil || len(saved) != 3 {
		t.Fatalf("%+v, %v", saved, err)
	}
	if !saved[0].At.Equal(now.Add(-9*day)) || !saved[2].At.Equal(now.Add(-time.Hour)) {
		t.Errorf("%+v", saved)
	}
	if none, err := s.List("/elsewhere"); err != nil || none != nil {
		t.Errorf("%+v, %v", none, err)
	}
}

func TestDiffKeepsTheOrderOfTheWalk(t *testing.T) {
	// "a-b" sorts before "a/b" byte by byte, and after it in the walk.
	before := build(t,
		folder{"a", 10, tree.Identity{}, 0},
		folder{"a/b", 10, tree.Identity{}, 0},
		folder{"a-b", 10, tree.Identity{}, 0},
	)
	after := build(t,
		folder{"a", 10, tree.Identity{}, 0},
		folder{"a-b", 10, tree.Identity{}, 0},
	)
	got, err := Diff(Walk(before), Walk(after))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{" true>true 30>20", "a true>true 20>10", "a/b true>false 10>0"}
	if g := changes(got); !slices.Equal(g, want) {
		t.Errorf("got\n%q\nwant\n%q", g, want)
	}
}

func TestAFolderIsOneNameInTheStore(t *testing.T) {
	for path, want := range map[string]string{
		"/":           "%2F",
		"/srv":        "%2Fsrv",
		"/data/a b%":  "%2Fdata%2Fa%20b%25",
		"/x/\xff\n":   "%2Fx%2F%FF%0A",
		"rel/v-1.2_x": "rel%2Fv-1.2_x",
		".":           "%2E",
		"..":          "%2E.",
	} {
		if got := escape(path); got != want {
			t.Errorf("%q is %q, want %q", path, got, want)
		}
	}
	long := "/" + strings.Repeat("folder/", 60)
	a, b := escape(long), escape(long+"x")
	if len(a) != longest || len(b) != longest || a == b || a[:100] != b[:100] {
		t.Errorf("%q\n%q", a, b)
	}
	// It is a folder the filesystem takes.
	s := Store{t.TempDir()}
	if f, err := s.Create(long, time.Now()); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
}

// TestAStoppedScanDoesNotHideAWholeOne chooses among scans that ended, that could
// not read a folder, and that were stopped.
func TestAStoppedScanDoesNotHideAWholeOne(t *testing.T) {
	s := Store{t.TempDir()}
	day := 24 * time.Hour
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	// save keeps a scan with a folder that was not read for a reason, or was.
	save := func(back time.Duration, why ledger.Reason) {
		t.Helper()
		tr := tree.New(tree.Entry{Name: []byte("/data"), Folder: true}, tree.Options{})
		c := tr.Contents()
		c.Add(tree.Entry{Name: []byte("in"), Folder: true, Disk: 10}, false)
		first, _ := tr.Fill(tree.Top, &c)
		c.Reset()
		if why == 0 {
			tr.Fill(first, &c)
		}
		tr.Finish(why | ledger.Unreadable)
		f, err := s.Create("/data", now.Add(-back))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Write(f, Header{Top: "/data"}, Walk(tr)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Keep(); err != nil {
			t.Fatal(err)
		}
	}
	save(9*day, ledger.Interrupted)
	save(8*day, ledger.Unreadable)
	save(5*day, 0)
	save(2*day, ledger.Interrupted)
	save(day, ledger.Interrupted)
	saved, err := s.List("/data")
	if err != nil || len(saved) != 5 {
		t.Fatalf("%+v, %v", saved, err)
	}
	for _, c := range []struct {
		back time.Duration
		// want is the scan taken and passed the one passed over, as places in
		// the list, or -1.
		want, passed int
	}{
		{0, 2, 4},
		{2 * day, 2, 3},
		{5 * day, 2, -1},
		// One that could not read a folder ran to its end.
		{6 * day, 1, -1},
		// Nothing older ended, so the stopped one is all there is.
		{9 * day, 0, -1},
		{10 * day, -1, -1},
	} {
		got, passed, ok := Choose(saved, now.Add(-c.back))
		if ok != (c.want >= 0) || ok && got != saved[c.want] {
			t.Errorf("%v back: took %+v %v", c.back, got, ok)
		}
		if (passed != Saved{}) != (c.passed >= 0) || c.passed >= 0 && passed != saved[c.passed] {
			t.Errorf("%v back: passed over %+v", c.back, passed)
		}
	}
	// One that ended and was damaged later, past its top, is passed over as well, and said
	// to be damaged.
	save(day/2, 0)
	if saved, err = s.List("/data"); err != nil || len(saved) != 6 {
		t.Fatalf("%+v, %v", saved, err)
	}
	last := saved[5].Path
	info, err := os.Stat(last)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(last, info.Size()-8); err != nil {
		t.Fatal(err)
	}
	if got, passed, ok := Choose(saved, now); !ok || got != saved[2] || passed.Path != last || !passed.Damaged {
		t.Errorf("took %+v, passed over %+v", got, passed)
	}
}

// TestAFolderNotReadSaysNothingOfWhatIsInIt compares scans in which one or the
// other could not read a folder. What is in that folder is neither new nor gone,
// and the folders beside it still are.
func TestAFolderNotReadSaysNothingOfWhatIsInIt(t *testing.T) {
	id := func(n int64) tree.Identity { return tree.Identity{Ino: uint64(n), Born: n} }
	read := build(t,
		folder{"app", 10, id(2), 0},
		folder{"app/private", 10, id(3), 0},
		folder{"app/private/one", 50, id(4), 0},
		folder{"app/private/one/deep", 50, id(5), 0},
		folder{"app/private/two", 70, id(6), 0},
		folder{"app/tmp", 20, id(7), 0},
		folder{"cache", 30, id(8), 0},
		folder{"private", 5, id(9), 0},
	)
	// private is refused here. The folders above it are open as well, but were
	// read: what they lack is gone, and what they have more is new.
	refused := build(t,
		folder{"app", 10, id(2), 0},
		folder{"app/private", -1, id(3), 0},
		folder{"app/zlib", 40, id(10), 0},
		folder{"fresh", 60, id(11), 0},
		// Moved out of the folder that could not be read: its identity tells.
		folder{"moved", 70, id(6), 0},
		folder{"private", 5, id(9), 0},
	)
	for _, c := range []struct {
		name          string
		before, after *tree.Tree
		want          []string
	}{
		{"the later scan was refused", read, refused, []string{
			"app/tmp true>false 20>0",
			"app/zlib false>true 0>40",
			"cache true>false 30>0",
			"fresh false>true 0>60",
			"moved true>true 70>70 from app/private/two",
		}},
		{"the earlier scan was refused", refused, read, []string{
			"app/private/two true>true 70>70 from moved",
			"app/tmp false>true 0>20",
			"app/zlib true>false 40>0",
			"cache false>true 0>30",
			"fresh true>false 60>0",
		}},
	} {
		got, err := Diff(Walk(c.before), Walk(c.after))
		if err != nil {
			t.Fatal(err)
		}
		// The folders above the one not read changed too, with an open end.
		var rest []Change
		for _, g := range got {
			if g.Before.Disk.Why()|g.After.Disk.Why() == 0 {
				rest = append(rest, g)
			}
		}
		if g := changes(rest); !slices.Equal(g, c.want) {
			t.Errorf("%s: got\n%q\nwant\n%q", c.name, g, c.want)
		}
	}
}

// TestAListCutShortSaysNothingOfTheRest stops a scan in the middle of a folder: some of its
// folders are known and the rest were never seen. That they are missing says nothing, also
// when the scan was saved, and of a file from version 0.1.0 that cannot tell.
func TestAListCutShortSaysNothingOfTheRest(t *testing.T) {
	// cut has folders in "many", and in "many/a", and was stopped in the list of
	// many when cut is set.
	scan := func(cut bool, names ...string) *tree.Tree {
		tr := tree.New(tree.Entry{Name: []byte("/top"), Folder: true}, tree.Options{Identity: true})
		c := tr.Contents()
		c.Add(tree.Entry{Name: []byte("beside"), Folder: true, Disk: 5}, false)
		c.Add(tree.Entry{Name: []byte("many"), Folder: true, Disk: 5}, false)
		beside, _ := tr.Fill(tree.Top, &c)
		c.Reset()
		tr.Fill(beside, &c)
		for _, n := range names {
			c.Add(tree.Entry{Name: []byte(n), Folder: true, Disk: 10}, false)
		}
		if cut {
			c.Miss(ledger.Interrupted)
		}
		first, _ := tr.Fill(beside+1, &c)
		c.Reset()
		c.Add(tree.Entry{Name: []byte("in"), Folder: true, Disk: 1}, false)
		in, _ := tr.Fill(first, &c)
		c.Reset()
		tr.Fill(in, &c)
		if !cut {
			for i := range names[1:] {
				tr.Fill(first+1+tree.ID(i), &c)
			}
		}
		tr.Finish(ledger.Interrupted)
		return tr
	}
	whole, part := scan(false, "a", "b", "c", "d"), scan(true, "a", "b")
	file := saved(t, Header{}, part)
	for name, stopped := range map[string]func() Source{
		"walked": func() Source { return Walk(part) },
		"saved": func() Source {
			r, err := Open(bytes.NewReader(file))
			if err != nil {
				t.Fatal(err)
			}
			return r
		},
		"of 0.1.0": func() Source { return unmarked{Walk(part)} },
	} {
		for _, stoppedFirst := range []bool{true, false} {
			a, b := Walk(whole), stopped()
			if stoppedFirst {
				a, b = b, a
			}
			got, err := Diff(a, b)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range got {
				if !c.Was || !c.Is {
					t.Errorf("%s, stopped first %v: %s was %v, is %v", name, stoppedFirst, c.Path, c.Was, c.Is)
				}
			}
		}
	}
}

// unmarked gives every folder with an open size as one that was not read, as the reader
// does for a file without marks.
type unmarked struct{ Source }

func (u unmarked) Next() (Folder, bool) {
	f, ok := u.Source.Next()
	f.Unread = f.Disk.Why() != 0
	return f, ok
}

// TestTheChangeMeasuredIsANumberWithAnyPartUnread takes the change of a folder
// whose earlier size is open: its range has no lowest value.
func TestTheChangeMeasuredIsANumberWithAnyPartUnread(t *testing.T) {
	c := Change{Was: true, Is: true}
	c.Before.Disk, c.After.Disk = ledger.AtLeast(100, ledger.Interrupted), ledger.Exactly(130)
	if _, ok := c.Grew().Min(); ok || c.Measured() != 30 {
		t.Errorf("%v, measured %d", c.Grew(), c.Measured())
	}
}

// TestAFailedSaveHarmsNothing drops drafts as a full disk makes save do: the older
// file stays as it was, and nothing else is left.
func TestAFailedSaveHarmsNothing(t *testing.T) {
	dir := t.TempDir()
	left := func(dir string) (names []string) {
		list, _ := os.ReadDir(dir)
		for _, n := range list {
			names = append(names, n.Name())
		}
		return names
	}
	name := filepath.Join(dir, "root.duxt")
	if err := os.WriteFile(name, []byte("the older scan"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.duxt")
	if err := os.Symlink("root.duxt", link); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{name, link} {
		f, err := CreateAt(at)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("half of")
		f.Drop()
		if b, _ := os.ReadFile(name); string(b) != "the older scan" || !slices.Equal(left(dir), []string{"link.duxt", "root.duxt"}) {
			t.Errorf("%s dropped: %q in %q", at, b, left(dir))
		}
	}
	// One that is kept takes the place of the file, with its rights, and the
	// link still leads to it. With no other names the file is replaced whole, so
	// that a program that is killed meanwhile leaves the older scan.
	was, _ := os.Stat(name)
	f, err := CreateAt(link)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("the newer scan")
	if _, err := f.Keep(); err != nil {
		t.Fatal(err)
	}
	i, err := os.Lstat(name)
	if b, _ := os.ReadFile(link); err != nil || string(b) != "the newer scan" || i.Mode() != 0o640 || !slices.Equal(left(dir), []string{"link.duxt", "root.duxt"}) {
		t.Errorf("kept: %q, %v, %v, %q", b, i.Mode(), err, left(dir))
	}
	if os.SameFile(was, i) {
		t.Error("written into the file, not in its place")
	}
	// It is the same file as before, also for the other names it has, when the
	// new scan is shorter and when it is longer.
	other := filepath.Join(dir, "other.duxt")
	if err := os.Link(name, other); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"short", strings.Repeat("a longer one than that ", 5000)} {
		f, err := CreateAt(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(text))
		if _, err := f.Keep(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(other); string(b) != text {
			t.Errorf("%d bytes under the other name, want %d", len(b), len(text))
		}
	}
	os.Remove(other)
	// A link that leads to nothing yet gets its file.
	if err := os.Symlink("later.duxt", filepath.Join(dir, "next.duxt")); err != nil {
		t.Fatal(err)
	}
	if f, err = CreateAt(filepath.Join(dir, "next.duxt")); err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("later"))
	if _, err := f.Keep(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "later.duxt")); string(b) != "later" {
		t.Errorf("behind the link: %q", b)
	}
	// One that may not be written to stays. Root may write to every file.
	if os.Geteuid() != 0 {
		if err := os.Chmod(name, 0o400); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateAt(name); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("a file that may not be written to: %v", err)
		}
	}
	// In the store, a first scan that fails leaves not even its folder, and a
	// draft of a killed program goes after a day.
	s := Store{filepath.Join(dir, "saved")}
	if f, err = s.Create("/data", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.Drop()
	if got := left(s.Dir); got != nil {
		t.Errorf("left in the store: %q", got)
	}
	// Those of a filesystem where every file has a name.
	if err := os.MkdirAll(s.folder("/data"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, age := range map[string]time.Duration{".saving-new": time.Hour, ".saving-old": 25 * time.Hour} {
		at := filepath.Join(s.folder("/data"), name)
		if err := errors.Join(os.WriteFile(at, nil, 0o600), os.Chtimes(at, time.Time{}, time.Now().Add(-age))); err != nil {
			t.Fatal(err)
		}
	}
	if f, err = s.Create("/data", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.Drop()
	if got := left(s.folder("/data")); !slices.Equal(got, []string{".saving-new"}) {
		t.Errorf("left of the drafts: %q", got)
	}
}

// TestADraftHasNoNameUntilItIsKept writes a new scan and one over a file: nobody can see
// either before it is whole, so a program that is killed leaves nothing.
func TestADraftHasNoNameUntilItIsKept(t *testing.T) {
	dir := t.TempDir()
	older := filepath.Join(dir, "older.duxt")
	if err := os.WriteFile(older, []byte("older"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{older, filepath.Join(dir, "new.duxt")} {
		before, _ := os.ReadDir(dir)
		f, err := CreateAt(name)
		if err != nil {
			t.Fatal(err)
		}
		if f.temp {
			t.Skip("every file has a name on this filesystem")
		}
		f.Write([]byte("newer"))
		if now, _ := os.ReadDir(dir); len(now) != len(before) {
			t.Errorf("%d names while it is written, and %d before", len(now), len(before))
		}
		// Somebody else is quicker.
		if name != older {
			if err := os.WriteFile(name, []byte("a longer one from another program"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if at, err := f.Keep(); err != nil || at != name {
			t.Errorf("%q, %v", at, err)
		}
		if b, _ := os.ReadFile(name); string(b) != "newer" {
			t.Errorf("%s has %q", name, b)
		}
	}
}

// TestCompressionBesideTellsItsErrors writes many parts to a writer that fails at one of them,
// and to one that does not.
func TestCompressionBesideTellsItsErrors(t *testing.T) {
	for _, after := range []int{1000, 40, 0} {
		w := &failingAfter{left: after}
		b := newBeside(w)
		part, sent := make([]byte, 100), 0
		for i := range 100 {
			for j := range part {
				part[j] = byte(i)
			}
			if _, err := b.Write(part); err != nil {
				break
			}
			sent++
		}
		err := b.end()
		if (err != nil) != (after < 100) || b.end() != err {
			t.Errorf("after %d: %v", after, err)
		}
		// What was handed over is not changed by the next part.
		for i, p := range w.got {
			if p[0] != byte(i) || p[99] != byte(i) {
				t.Errorf("part %d has %d and %d", i, p[0], p[99])
			}
		}
		if err == nil && len(w.got) != 100 {
			t.Errorf("%d parts of %d", len(w.got), sent)
		}
	}
}

// failingAfter takes so many parts and then fails.
type failingAfter struct {
	left int
	got  [][]byte
}

func (f *failingAfter) Write(p []byte) (int, error) {
	if f.left--; f.left < 0 {
		return 0, errors.New("no more")
	}
	f.got = append(f.got, bytes.Clone(p))
	return len(p), nil
}

// TestAFailedSaveLeavesAnotherAlone has two programs that save the first scan of one folder at
// the same time. The one that fails takes the empty folder away.
func TestAFailedSaveLeavesAnotherAlone(t *testing.T) {
	s := Store{t.TempDir()}
	start := time.Now()
	whole, err := s.Create("/data", start)
	if err != nil {
		t.Fatal(err)
	}
	whole.Write([]byte("whole"))
	failed, err := s.Create("/data", start.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	failed.Drop()
	at, err := whole.Keep()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(at); string(b) != "whole" {
		t.Errorf("%q %v", b, err)
	}
}

// TestAFirstSaveBesideFailingOnesIsMade saves scans of one folder while others of it fail again and
// again, each of which takes the empty folder in the store away.
func TestAFirstSaveBesideFailingOnesIsMade(t *testing.T) {
	s := Store{t.TempDir()}
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			for j := range 500 {
				f, err := s.Create("/data", time.Unix(int64(i), int64(j)))
				if err != nil {
					t.Error(err)
					return
				}
				// One in ten is whole. Gone again, it leaves the next ones a first scan.
				if j%10 != 0 {
					f.Drop()
					continue
				}
				name, err := f.Keep()
				if err != nil {
					t.Error(err)
					return
				}
				os.Remove(name)
				os.Remove(filepath.Dir(name))
			}
		})
	}
	all.Wait()
}

// TestADraftWithANameWhereThereHasToBeOne saves on a filesystem that has no files without one.
// Only the owner reads what is in the store, and nothing stays of a draft that is dropped.
func TestADraftWithANameWhereThereHasToBeOne(t *testing.T) {
	defer func(f func(string, uint32, string) (*os.File, error)) { unnamed = f }(unnamed)
	unnamed = func(string, uint32, string) (*os.File, error) { return nil, errors.ErrUnsupported }
	dir := t.TempDir()
	s := Store{filepath.Join(dir, "store")}
	for name, create := range map[string]func() (*Draft, error){
		"in the store": func() (*Draft, error) { return s.Create("/data", time.Now()) },
		"by a name":    func() (*Draft, error) { return CreateAt(filepath.Join(dir, "new.duxt")) },
	} {
		for _, keep := range []bool{false, true} {
			f, err := create()
			if err != nil {
				t.Fatal(err)
			}
			f.Write([]byte("scan"))
			if !keep {
				f.Drop()
				if _, err := os.Stat(f.Name()); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s: %s is left: %v", name, f.Name(), err)
				}
				continue
			}
			at, err := f.Keep()
			if err != nil {
				t.Fatal(err)
			}
			i, err := os.Stat(at)
			if err != nil {
				t.Fatal(err)
			}
			if i.Size() != 4 || name == "in the store" && i.Mode().Perm() != 0o600 {
				t.Errorf("%s: %d bytes, %v", name, i.Size(), i.Mode())
			}
			if list, _ := filepath.Glob(filepath.Join(filepath.Dir(at), drafting+"*")); len(list) > 0 {
				t.Errorf("%s: %q are left", name, list)
			}
		}
	}
}
