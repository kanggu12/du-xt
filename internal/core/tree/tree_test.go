package tree

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"unsafe"

	"github.com/kanggu12/du-xt/internal/core/ledger"
)

// model is a made-up folder with everything below it.
type model struct {
	disk int64
	// born and written are the folder's own times.
	born, written int64
	folders       []*model
	files         []Entry
	// id is its place in the tree under test.
	id ID
}

// random builds a model with n folders, and files of which about a third have
// several names, some of them outside the model.
func random(r *rand.Rand, n int) *model {
	top := &model{disk: 4096}
	top.born, top.written = times(r)
	all := []*model{top}
	for range n - 1 {
		m := &model{disk: 4096 * r.Int64N(4)}
		m.born, m.written = times(r)
		// Mostly near the last one, so the tree is deep as well as wide.
		in := all[len(all)-1-r.IntN(min(len(all), 5))]
		in.folders = append(in.folders, m)
		all = append(all, m)
	}
	for ino := range uint64(n * 3) {
		e := Entry{Dev: 1 + ino%2, Ino: 1000 + ino/2, Links: 1, Disk: r.Int64N(100) * 512, Length: r.Int64N(50_000)}
		e.Born, e.Written = times(r)
		names := 1
		if r.IntN(3) == 0 {
			names += r.IntN(6)
		}
		// Now and then a link that is not in the model.
		e.Links = uint64(names + r.IntN(4)/3)
		for k := range names {
			e.Name = fmt.Appendf(nil, "file %d.%d", ino, k)
			m := all[r.IntN(len(all))]
			m.files = append(m.files, e)
		}
	}
	return top
}

// since are the moments of the trees in the tests. times picks around them.
var since = []int64{100, 200, 300}

// times are a birth and a last write, mostly around the moments. A birth of 0 is
// unknown, and an old file can have been written lately.
func times(r *rand.Rand) (born, written int64) {
	pick := func() int64 { return []int64{50, 100, 150, 200, 250, 300, 350}[r.IntN(7)] }
	born, written = pick(), pick()
	switch r.IntN(6) {
	case 0:
		born = 0
	case 1:
		// Unpacked from an archive: written long before it was made.
		written = 1
	}
	return born, written
}

// fill puts the model into a tree with several readers at once, so the folders
// get their IDs in a different order every time.
func fill(top *model, readers int, keep bool) *Tree {
	// Files is asked for every tree, so every test also shows it changes
	// nothing of the sums.
	t := New(Entry{Name: []byte("top"), Folder: true, Disk: top.disk, Born: top.born, Written: top.written}, Options{Since: since, Files: true})
	queue := make(chan *model, 10_000)
	var left sync.WaitGroup
	left.Add(1)
	queue <- top
	for range readers {
		go func() {
			c := t.Contents()
			for m := range queue {
				c.Reset()
				for _, f := range m.files {
					c.Add(f, keep)
				}
				before := c.Len()
				for i, f := range m.folders {
					c.Add(Entry{Name: fmt.Appendf(nil, "folder %d", i), Folder: true, Links: 2, Disk: f.disk, Born: f.born, Written: f.written}, false)
				}
				first, _ := t.Fill(m.id, &c)
				left.Add(len(m.folders))
				for i, f := range m.folders {
					f.id = first + ID(before+i)
					queue <- f
				}
				left.Done()
			}
		}()
	}
	left.Wait()
	close(queue)
	t.Finish(ledger.Interrupted)
	return t
}

// plain is what a folder measures, worked out from a list of everything in it.
func (m *model) plain() amount {
	type file struct {
		e     Entry
		names uint64
	}
	files := map[[2]uint64]file{}
	var sum amount
	var visit func(m *model)
	visit = func(m *model) {
		sum.disk += m.disk
		sum.freed += m.disk
		sum.inodes++
		for _, e := range m.files {
			key := [2]uint64{e.Dev, e.Ino}
			files[key] = file{e, files[key].names + 1}
		}
		for _, f := range m.folders {
			visit(f)
		}
	}
	visit(m)
	for _, f := range files {
		sum.disk += f.e.Disk
		sum.apparent += f.e.Length
		sum.inodes++
		if f.names == f.e.Links {
			sum.freed += f.e.Disk
		}
	}
	return sum
}

// grew is how much of a folder is newer than since[i], worked out from a list of
// everything in it: the space made after it, the space of older files written
// after it, and whether a birth of one of those is unknown.
func (m *model) grew(i int) (made, written int64, undated bool) {
	add := func(born, last, disk int64) {
		switch {
		case max(born, last) < since[i]:
		case born >= since[i]:
			made += disk
		default:
			written += disk
			undated = undated || born == 0
		}
	}
	seen := map[[2]uint64]bool{}
	var visit func(m *model)
	visit = func(m *model) {
		add(m.born, m.written, m.disk)
		for _, e := range m.files {
			if key := [2]uint64{e.Dev, e.Ino}; !seen[key] {
				seen[key] = true
				add(e.Born, e.Written, e.Disk)
			}
		}
		for _, f := range m.folders {
			visit(f)
		}
	}
	visit(m)
	return made, written, undated
}

// TestAFolderTakesOneCacheLine holds the size of a node: a disk can have tens of millions
// of folders, and each is one.
func TestAFolderTakesOneCacheLine(t *testing.T) {
	if n := unsafe.Sizeof(node{}); n != 64 {
		t.Errorf("a folder takes %d bytes", n)
	}
}

// TestDeepestLosesATenthAtMost follows a chain of folders that each have a little
// of their own beside the next one. Against the folder right above, every step
// would pass.
func TestDeepestLosesATenthAtMost(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true}, Options{})
	id := Top
	var chain []ID
	// 100 in all: 4 in each folder besides the next.
	for range 12 {
		chain = append(chain, id)
		c := tr.Contents()
		c.Add(Entry{Name: []byte("next"), Folder: true}, false)
		c.Add(Entry{Name: []byte("file"), Links: 1, Disk: 4}, false)
		id, _ = tr.Fill(id, &c)
	}
	c := tr.Contents()
	c.Add(Entry{Name: []byte("rest"), Links: 1, Disk: 52}, false)
	tr.Fill(id, &c)
	tr.Finish(ledger.Interrupted)
	disk := func(id ID) (made, written int64) { n, _ := tr.Sizes(id).Disk.Min(); return n, 0 }
	// 92 is nine tenths of 100, and 88 is not.
	if got := tr.Deepest(Top, disk); !slices.Equal(got, chain[:3]) {
		t.Errorf("way of %d", len(got))
	}
	// Nothing in it grew.
	if got := tr.Deepest(Top, func(ID) (int64, int64) { return 0, 0 }); !slices.Equal(got, chain[:1]) {
		t.Errorf("%v", got)
	}
}

// TestDeepestDoesNotLeaveWhatWasMade looks for the place that grew where older files were
// written to in one folder and new ones made in another.
func TestDeepestDoesNotLeaveWhatWasMade(t *testing.T) {
	tr := New(Entry{Name: []byte("www"), Folder: true}, Options{})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("logs"), Folder: true}, false)
	c.Add(Entry{Name: []byte("uploads"), Folder: true}, false)
	logs, _ := tr.Fill(Top, &c)
	tr.Finish(ledger.Interrupted)
	for _, c := range []struct {
		name                   string
		made, written          int64
		logsMade, logsWritten  int64
		otherMade, otherWriten int64
		want                   []ID
	}{
		{"the logs are most of it", 300, 2900, 0, 2900, 300, 0, []ID{Top}},
		{"all new, and a little written elsewhere", 40_000, 4, 40_000, 0, 0, 4, []ID{Top, logs}},
		{"all written, and a little new elsewhere", 4, 40_000, 0, 40_000, 4, 0, []ID{Top, logs}},
		{"both in one", 300, 2900, 290, 2800, 10, 100, []ID{Top, logs}},
		{"new in two", 300, 0, 200, 0, 100, 0, []ID{Top}},
	} {
		got := tr.Deepest(Top, func(id ID) (int64, int64) {
			switch id {
			case Top:
				return c.made, c.written
			case logs:
				return c.logsMade, c.logsWritten
			}
			return c.otherMade, c.otherWriten
		})
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// own is what the files right in a folder measure, worked out from its list:
// each file once, however many of its names are there, and the folder's own
// blocks, as Files has them.
func (m *model) own() (sum amount, made, written []int64) {
	sum.disk = m.disk
	made, written = make([]int64, len(since)), make([]int64, len(since))
	add := func(born, last, disk int64) {
		for i := range since {
			switch {
			case max(born, last) < since[i]:
			case born >= since[i]:
				made[i] += disk
			default:
				written[i] += disk
			}
		}
	}
	add(m.born, m.written, m.disk)
	seen := map[[2]uint64]bool{}
	names := map[[2]uint64]uint64{}
	for _, e := range m.files {
		names[[2]uint64{e.Dev, e.Ino}]++
	}
	// The folder stays when its files go.
	sum.freed = 0
	for _, e := range m.files {
		if key := [2]uint64{e.Dev, e.Ino}; !seen[key] {
			seen[key] = true
			// It comes back when every name it has anywhere is here.
			if names[key] >= e.Links {
				sum.freed += e.Disk
			}
			sum.disk += e.Disk
			sum.apparent += e.Length
			sum.inodes++
			add(e.Born, e.Written, e.Disk)
		}
	}
	return sum, made, written
}

// TestTheFilesOfEveryFolderAreItsOwn checks Files and FilesGrew of every
// folder of random trees against the list of its files, where files with
// several links are in many folders, and meet at many others.
func TestTheFilesOfEveryFolderAreItsOwn(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 11))
		top := random(r, 1+r.IntN(120))
		tr := fill(top, 1+int(seed%8), false)
		var check func(m *model)
		check = func(m *model) {
			want, made, written := m.own()
			got := tr.Files(m.id)
			if got.Disk != ledger.Exactly(want.disk) || got.Apparent != ledger.Exactly(want.apparent) || got.Freed != ledger.Exactly(want.freed) || got.Inodes != ledger.Exactly(want.inodes) {
				t.Errorf("seed %d, folder %d: %v %v %v %v, want %d %d %d %d", seed, m.id, got.Disk, got.Apparent, got.Freed, got.Inodes, want.disk, want.apparent, want.freed, want.inodes)
			}
			for i := range since {
				g := tr.FilesGrew(m.id, i)
				if g.New != ledger.Exactly(made[i]) || g.Written != ledger.Exactly(written[i]) {
					t.Errorf("seed %d, folder %d, since %d: %v %v, want %d %d", seed, m.id, since[i], g.New, g.Written, made[i], written[i])
				}
			}
			for _, f := range m.folders {
				check(f)
			}
		}
		if check(top); t.Failed() {
			return
		}
	}
}

// TestTheFilesOfAFolderLeaveOutWhatIsBelow has a folder with two files of its
// own, a file linked in two subfolders, and a subfolder that could not be
// read: its files are the two, to the byte.
func TestTheFilesOfAFolderLeaveOutWhatIsBelow(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true}, Options{Files: true})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("f1"), Dev: 1, Ino: 2, Links: 1, Disk: 300, Length: 300}, false)
	c.Add(Entry{Name: []byte("f2"), Dev: 1, Ino: 3, Links: 1, Disk: 300, Length: 300}, false)
	for _, name := range []string{"a", "b", "locked"} {
		c.Add(Entry{Name: []byte(name), Folder: true, Links: 2}, false)
	}
	first, _ := tr.Fill(Top, &c)
	for i := range ID(2) {
		c.Reset()
		c.Add(Entry{Name: []byte("x"), Dev: 1, Ino: 9, Links: 2, Disk: 1000, Length: 1000}, false)
		tr.Fill(first+i, &c)
	}
	c.Reset()
	c.Miss(ledger.Unreadable)
	tr.Fill(first+2, &c)
	tr.Finish(ledger.Interrupted)
	got := tr.Files(Top)
	if got.Disk != ledger.Exactly(600) || got.Inodes != ledger.Exactly(2) {
		t.Errorf("the files of top are %v in %v", got.Disk, got.Inodes)
	}
	// Each subfolder has the linked file as its own.
	if a := tr.Files(first); a.Disk != ledger.Exactly(1000) || a.Inodes != ledger.Exactly(1) {
		t.Errorf("the files of a are %v in %v", a.Disk, a.Inodes)
	}
}

func TestEveryFolderGrewAsIfAlone(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 9))
		top := random(r, 1+r.IntN(120))
		for _, keep := range []bool{false, true} {
			tr := fill(top, 1+int(seed%8), keep)
			var check func(m *model)
			check = func(m *model) {
				for i := range since {
					made, written, undated := m.grew(i)
					want := Growth{New: ledger.Exactly(made), Written: ledger.Exactly(written), Undated: undated}
					if got := tr.Grew(m.id, i); got != want {
						t.Errorf("seed %d, keep %v, folder %d, since %d: %+v, want %+v", seed, keep, m.id, since[i], got, want)
					}
				}
				for _, f := range m.folders {
					check(f)
				}
			}
			if check(top); t.Failed() {
				return
			}
		}
	}
}

func TestGrowthRange(t *testing.T) {
	for _, c := range []struct {
		g    Growth
		want ledger.Bytes
	}{
		{Growth{New: ledger.Exactly(5), Written: ledger.Exactly(0)}, ledger.Exactly(5)},
		{Growth{New: ledger.Exactly(5), Written: ledger.Exactly(3)}, ledger.Between(5, 8, ledger.Rewritten)},
		{Growth{New: ledger.Exactly(0), Written: ledger.Exactly(3), Undated: true}, ledger.Between(0, 3, ledger.Rewritten|ledger.Undated)},
		{Growth{New: ledger.AtLeast(5, ledger.Unreadable), Written: ledger.AtLeast(3, ledger.Unreadable)}, ledger.AtLeast(5, ledger.Unreadable|ledger.Rewritten)},
	} {
		if got := c.g.Range(); got != c.want {
			t.Errorf("%+v: %v, want %v", c.g, got, c.want)
		}
	}
}

func TestATreeWithoutMomentsHasNoGrowth(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 1, Born: 500, Written: 500}, Options{})
	tr.Finish(ledger.Interrupted)
	if tr.at(Top).ages != 0 {
		t.Error("a tree without moments keeps ages")
	}
}

func TestEveryFolderMeasuresAsIfAlone(t *testing.T) {
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 7))
		top := random(r, 1+r.IntN(120))
		for _, keep := range []bool{false, true} {
			tr := fill(top, 1+int(seed%8), keep)
			var check func(m *model)
			check = func(m *model) {
				s, want := tr.Sizes(m.id), m.plain()
				for _, v := range []struct {
					what string
					got  ledger.Bytes
					want int64
				}{{"disk", s.Disk, want.disk}, {"apparent", s.Apparent, want.apparent}, {"freed", s.Freed, want.freed}, {"inodes", s.Inodes, want.inodes}} {
					if v.got != ledger.Exactly(v.want) {
						t.Errorf("seed %d, keep %v, folder %d: %s is %v, want %d", seed, keep, m.id, v.what, v.got, v.want)
					}
				}
				for _, f := range m.folders {
					check(f)
				}
			}
			check(top)
			if t.Failed() {
				return
			}
		}
	}
}

// TestHolesAreCountedFileByFile gives a folder a file of no blocks, small files that take
// more than their length, and a file of no blocks with a name in each of two folders: that
// one is in both, and once in the folder above them. A folder that was not read makes the
// sums at least what is known.
func TestHolesAreCountedFileByFile(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Holes: true})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("a"), Folder: true, Disk: 4096}, true)
	c.Add(Entry{Name: []byte("b"), Folder: true, Disk: 4096}, true)
	c.Add(Entry{Name: []byte("closed"), Folder: true, Disk: 4096}, true)
	c.Add(Entry{Name: []byte("stub"), Links: 1, Disk: 0, Length: 1000}, false)
	c.Add(Entry{Name: []byte("kept"), Links: 1, Disk: 512, Length: 3000}, true)
	for range 3 {
		c.Add(Entry{Name: []byte("small"), Links: 1, Disk: 4096, Length: 1}, false)
	}
	first, _ := tr.Fill(Top, &c)
	for i := range 2 {
		c.Reset()
		c.Add(Entry{Name: []byte("twice"), Dev: 1, Ino: 9, Links: 2, Disk: 0, Length: 500}, false)
		tr.Fill(first+ID(i), &c)
	}
	c.Reset()
	c.Miss(ledger.Unreadable)
	tr.Fill(first+2, &c)
	tr.Finish(ledger.Interrupted)
	for id, want := range map[ID]ledger.Bytes{
		first:     ledger.Exactly(500),
		first + 1: ledger.Exactly(500),
		first + 2: ledger.AtLeast(0, ledger.Unreadable),
		first + 3: ledger.Exactly(2488),
		Top:       ledger.AtLeast(1000+2488+500, ledger.Unreadable),
	} {
		if got := tr.Sizes(id).Holes; got != want {
			t.Errorf("%s: %v, want %v", tr.Name(id), got, want)
		}
	}
	// Without the option there are none.
	if got := New(Entry{Name: []byte("f"), Length: 10}, Options{}).Sizes(Top).Holes; got != (ledger.Bytes{}) {
		t.Errorf("%v", got)
	}
}

// TestTheFilesRightInAFolderHaveTheirHoles counts the holes of the files right in a folder, a
// file with a name there and one further down among them, once.
func TestTheFilesRightInAFolderHaveTheirHoles(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Holes: true, Files: true})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("a"), Folder: true, Disk: 4096}, true)
	c.Add(Entry{Name: []byte("stub"), Links: 1, Disk: 0, Length: 1000}, false)
	c.Add(Entry{Name: []byte("sparse"), Links: 1, Disk: 512, Length: 3000}, false)
	c.Add(Entry{Name: []byte("twice"), Dev: 1, Ino: 9, Links: 2, Disk: 0, Length: 500}, false)
	first, _ := tr.Fill(Top, &c)
	c.Reset()
	c.Add(Entry{Name: []byte("also"), Dev: 1, Ino: 9, Links: 2, Disk: 0, Length: 500}, false)
	tr.Fill(first, &c)
	tr.Finish(ledger.Interrupted)
	if got := tr.Files(Top).Holes; got != ledger.Exactly(1000+2488+500) {
		t.Errorf("top: %v", got)
	}
	if got := tr.Files(first).Holes; got != ledger.Exactly(500) {
		t.Errorf("a: %v", got)
	}
	if got := tr.Sizes(Top).Holes; got != ledger.Exactly(1000+2488+500) {
		t.Errorf("all: %v", got)
	}
	// Without the option there are none.
	none := New(Entry{Name: []byte("top"), Folder: true}, Options{Files: true})
	c = none.Contents()
	c.Add(Entry{Name: []byte("stub"), Links: 1, Disk: 0, Length: 1000}, false)
	none.Fill(Top, &c)
	none.Finish(ledger.Interrupted)
	if got := none.Files(Top).Holes; got != (ledger.Bytes{}) {
		t.Errorf("%v", got)
	}
}

// TestALinkedFileBelowIsNoFileOfTheFolder has a file with its two names in two subfolders:
// its holes are in each of them and once in the folder, and in none of its own files.
func TestALinkedFileBelowIsNoFileOfTheFolder(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Holes: true, Files: true})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("a"), Folder: true, Disk: 4096}, true)
	c.Add(Entry{Name: []byte("b"), Folder: true, Disk: 4096}, true)
	first, _ := tr.Fill(Top, &c)
	for i, name := range []string{"x", "y"} {
		c.Reset()
		c.Add(Entry{Name: []byte(name), Dev: 1, Ino: 9, Links: 2, Disk: 0, Length: 500}, false)
		tr.Fill(first+ID(i), &c)
	}
	tr.Finish(ledger.Interrupted)
	for name, got := range map[string]ledger.Bytes{"files of top": tr.Files(Top).Holes, "top": tr.Sizes(Top).Holes, "a": tr.Sizes(first).Holes, "b": tr.Sizes(first + 1).Holes, "files of a": tr.Files(first).Holes} {
		want := ledger.Exactly(500)
		if name == "files of top" {
			want = ledger.Exactly(0)
		}
		if got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// TestHolesAreCountedOnTheFilesystemsAsked counts the holes of the files on one filesystem,
// with one name or two, and not those of another one, nor of a file whose space is not known.
func TestHolesAreCountedOnTheFilesystemsAsked(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Holes: true, HolesOn: []uint64{7}})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("stub"), Dev: 7, Ino: 1, Links: 1, Disk: 0, Length: 1000}, false)
	c.Add(Entry{Name: []byte("sparse"), Dev: 8, Ino: 2, Links: 1, Disk: 0, Length: 1000}, false)
	c.Add(Entry{Name: []byte("one"), Dev: 7, Ino: 3, Links: 2, Disk: 0, Length: 300}, false)
	c.Add(Entry{Name: []byte("two"), Dev: 7, Ino: 3, Links: 2, Disk: 0, Length: 300}, false)
	c.Add(Entry{Name: []byte("other"), Dev: 8, Ino: 4, Links: 2, Disk: 0, Length: 500}, false)
	c.Add(Entry{Name: []byte("again"), Dev: 8, Ino: 4, Links: 2, Disk: 0, Length: 500}, false)
	tr.Fill(Top, &c)
	tr.Finish(ledger.Interrupted)
	if got := tr.Sizes(Top).Holes; got != ledger.Exactly(1000+300) {
		t.Errorf("%v", got)
	}
	odd := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Holes: true})
	c = odd.Contents()
	c.Add(Entry{Name: []byte("stub"), Links: 1, Disk: 0, Length: 1000}, false)
	c.Add(Entry{Name: []byte("odd"), Links: 1, Disk: -1, Length: 5000}, false)
	c.Add(Entry{Name: []byte("odd2"), Dev: 1, Ino: 5, Links: 2, Disk: -1, Length: 7000}, false)
	c.Add(Entry{Name: []byte("odd3"), Dev: 1, Ino: 5, Links: 2, Disk: -1, Length: 7000}, false)
	odd.Fill(Top, &c)
	odd.Finish(ledger.Interrupted)
	if got := odd.Sizes(Top).Holes; got != ledger.AtLeast(1000, ledger.Impossible) {
		t.Errorf("not known: %v", got)
	}
}

func TestAKeptFileMeasuresAsItself(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 1}, Options{KeepLinked: true})
	var c Contents
	c.Add(Entry{Name: []byte("linked"), Dev: 1, Ino: 5, Links: 2, Disk: 10, Length: 7}, true)
	c.Add(Entry{Name: []byte("also"), Dev: 1, Ino: 5, Links: 2, Disk: 10, Length: 7}, true)
	first, _ := tr.Fill(Top, &c)
	tr.Finish(ledger.Interrupted)
	for i, name := range []string{"linked", "also"} {
		id := first + ID(i)
		if got := string(tr.Name(id)); got != name || !tr.IsFile(id) {
			t.Errorf("child %d is %q, file %v", i, got, tr.IsFile(id))
		}
		// Removing one of the two names frees nothing.
		if got, want := tr.Sizes(id), (Sizes{ledger.Exactly(10), ledger.Exactly(7), ledger.Exactly(0), ledger.Exactly(1), ledger.Bytes{}}); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if got, want := tr.Sizes(Top), (Sizes{ledger.Exactly(11), ledger.Exactly(7), ledger.Exactly(11), ledger.Exactly(2), ledger.Bytes{}}); got != want {
		t.Errorf("the folder with both: %v, want %v", got, want)
	}
	if got, want := tr.Linked(), []Linked{{File{1, 5}, 10, 7, 2, 2}}; !slices.Equal(got, want) {
		t.Errorf("linked files %v, want %v", got, want)
	}
}

// TestTheNewestOfAllIsKnown writes to one folder or file after the other, the top too.
func TestTheNewestOfAllIsKnown(t *testing.T) {
	for late := range 5 {
		at := func(i int) int64 {
			if i == late {
				return 900
			}
			return int64(100 + i)
		}
		tr := New(Entry{Name: []byte("top"), Folder: true, Written: at(0)}, Options{})
		c := tr.Contents()
		c.Add(Entry{Name: []byte("in"), Folder: true, Written: at(1)}, false)
		c.Add(Entry{Name: []byte("file"), Written: at(2)}, false)
		first, _ := tr.Fill(Top, &c)
		c.Reset()
		c.Add(Entry{Name: []byte("linked"), Links: 2, Written: at(3)}, true)
		tr.Fill(first, &c)
		tr.Finish(ledger.Interrupted)
		want := int64(900)
		if late == 4 {
			want = 103
		}
		if got := tr.Newest(); got != want {
			t.Errorf("number %d is the last: %d, want %d", late, got, want)
		}
	}
}

func TestAFileInPlaceOfAFolder(t *testing.T) {
	for _, c := range []struct{ links, freed uint64 }{{1, 8}, {2, 0}} {
		tr := New(Entry{Name: []byte("file"), Links: c.links, Disk: 8, Length: 3}, Options{})
		tr.Finish(ledger.Interrupted)
		if got, want := tr.Sizes(Top), (Sizes{ledger.Exactly(8), ledger.Exactly(3), ledger.Exactly(int64(c.freed)), ledger.Exactly(1), ledger.Bytes{}}); got != want {
			t.Errorf("%d links: %v, want %v", c.links, got, want)
		}
	}
}

func TestWhatWasNotReadMakesTheFoldersAboveRanges(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 1}, Options{})
	var c Contents
	c.Add(Entry{Name: []byte("closed"), Folder: true, Disk: 2}, false)
	c.Add(Entry{Name: []byte("not read"), Folder: true, Disk: 4}, false)
	closed, _ := tr.Fill(Top, &c)
	c.Reset()
	c.Miss(ledger.Unreadable)
	tr.Fill(closed, &c)
	// The other one was never read.
	if left := tr.Finish(ledger.Interrupted); left != 1 {
		t.Errorf("%d folders left, want 1", left)
	}
	for id, want := range map[ID]ledger.Bytes{
		Top:        ledger.AtLeast(7, ledger.Unreadable|ledger.Interrupted),
		closed:     ledger.AtLeast(2, ledger.Unreadable),
		closed + 1: ledger.AtLeast(4, ledger.Interrupted),
	} {
		if got := tr.Sizes(id).Disk; got != want {
			t.Errorf("%s: %v, want %v", tr.Name(id), got, want)
		}
	}
	// A reader that was still busy at the end changes nothing.
	if _, ok := tr.Fill(closed+1, &c); ok {
		t.Error("a folder was filled after the end")
	}
}

func TestASumTooLargeForANumberIsOpen(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 1}, Options{})
	var c Contents
	// Sparse files can be as long as a number gets, and a damaged filesystem
	// can report any number.
	c.Add(Entry{Ino: 1, Links: 1, Disk: 2, Length: math.MaxInt64 - 1}, false)
	c.Add(Entry{Ino: 2, Links: 1, Disk: 4, Length: math.MaxInt64 - 1}, false)
	c.Add(Entry{Name: []byte("sub"), Folder: true, Disk: -1}, false)
	sub, _ := tr.Fill(Top, &c)
	tr.Fill(sub, &Contents{})
	tr.Finish(ledger.Interrupted)
	if got, want := tr.Sizes(Top).Apparent, ledger.AtLeast(ledger.Limit, ledger.TooLarge); got != want {
		t.Errorf("apparent: %v, want %v", got, want)
	}
	if got, want := tr.Sizes(sub).Disk, ledger.AtLeast(0, ledger.Impossible); got != want {
		t.Errorf("disk below zero: %v, want %v", got, want)
	}
	// The rest is still told, without the one that cannot be.
	if got, want := tr.Sizes(Top).Disk, ledger.AtLeast(7, ledger.Impossible); got != want {
		t.Errorf("disk above it: %v, want %v", got, want)
	}
	// The other sums are not affected.
	if got, want := tr.Sizes(Top).Inodes, ledger.Exactly(4); got != want {
		t.Errorf("inodes: %v, want %v", got, want)
	}
}

// TestALongFileWithManyNamesIsOne has a file of 3 EiB with a name in each of several folders. The
// lengths of all names do not fit into a number, and the file does. With another one beside it
// that does not any more.
func TestALongFileWithManyNamesIsOne(t *testing.T) {
	const long = 3 << 60
	for names := 2; names < 12; names++ {
		for _, beside := range []int64{0, long, 2 * long} {
			tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 1}, Options{Files: true})
			var c Contents
			c.Add(Entry{Ino: 2, Links: 1, Length: beside}, false)
			for range names {
				c.Add(Entry{Name: []byte("sub"), Folder: true}, false)
			}
			sub, _ := tr.Fill(Top, &c)
			for i := range names {
				var c Contents
				c.Add(Entry{Ino: 1, Links: uint64(names), Length: long}, false)
				tr.Fill(sub+ID(i), &c)
			}
			tr.Finish(0)
			want := ledger.Exactly(long + beside)
			if beside == 2*long {
				want = ledger.AtLeast(ledger.Limit, ledger.TooLarge)
			}
			if got := tr.Sizes(Top).Apparent; got != want {
				t.Errorf("%d names beside %d: %v, want %v", names, beside, got, want)
			}
			// None of its names is right in the top.
			right := ledger.Exactly(beside)
			if beside == 2*long {
				right = ledger.AtLeast(0, ledger.TooLarge)
			}
			if got := tr.Files(Top).Apparent; got != right {
				t.Errorf("%d names beside %d: the files right there %v, want %v", names, beside, got, right)
			}
			if got := tr.Sizes(sub).Apparent; got != ledger.Exactly(long) {
				t.Errorf("%d names, in one folder: %v", names, got)
			}
			if got := tr.Sizes(Top).Inodes; got != ledger.Exactly(int64(names)+3) {
				t.Errorf("%d names: %v inodes", names, got)
			}
		}
	}
}

func TestNamesOfAnyLengthAreKept(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true}, Options{})
	var c Contents
	var want []string
	// Enough to fill several blocks, with one name as long as a name can be.
	for i := range 3000 {
		n := strings.Repeat("x", i%250) + fmt.Sprint(i)
		if i == 1500 {
			n = strings.Repeat("y", math.MaxUint16)
		}
		want = append(want, n)
		c.Add(Entry{Name: []byte(n), Folder: true}, false)
	}
	first, _ := tr.Fill(Top, &c)
	tr.Finish(ledger.Interrupted)
	var got []string
	for i := range want {
		got = append(got, string(tr.Name(first+ID(i))))
	}
	if !slices.Equal(got, want) {
		t.Error("the names came back different")
	}
	if from, n := tr.Children(Top); from != first || n != len(want) {
		t.Errorf("children %d from %d, want %d from %d", n, from, len(want), first)
	}
}

func TestIdentityIsKeptWhenAsked(t *testing.T) {
	for _, keep := range []bool{false, true} {
		tr := New(Entry{Name: []byte("top"), Folder: true, Ino: 2, Born: 20}, Options{Identity: keep})
		var c Contents
		// Enough folders for several pages.
		for i := range 3000 {
			c.Add(Entry{Name: []byte(fmt.Sprint(i)), Folder: true, Ino: uint64(100 + i), Born: int64(i)}, false)
		}
		c.Add(Entry{Name: []byte("file"), Ino: 7, Links: 1}, true)
		first, _ := tr.Fill(Top, &c)
		tr.Finish(0)
		for i, want := range map[ID]Identity{Top: {2, 20}, first: {100, 0}, first + 2999: {3099, 2999}, first + 3000: {7, 0}} {
			if !keep {
				want = Identity{}
			}
			if got := tr.Identity(i); got != want {
				t.Errorf("keep %v, %d: %+v, want %+v", keep, i, got, want)
			}
		}
	}
}

func TestOwnersHaveWhatTheTreeHas(t *testing.T) {
	// One file has a name in the top and one in a, and counts once.
	linked := Entry{Name: []byte("l"), Ino: 9, Links: 2, Disk: 4096, Length: 10, UID: 2, GID: 20}
	build := func(o Owners, unread bool) *Tree {
		tr := New(Entry{Name: []byte("top"), Folder: true, Ino: 1, Disk: 4096, UID: 1, GID: 10}, Options{Owners: o})
		c := tr.Contents()
		c.Add(Entry{Name: []byte("a"), Folder: true, Ino: 2, Disk: 4096, UID: 1, GID: 30}, false)
		c.Add(Entry{Name: []byte("x"), Ino: 3, Links: 1, Disk: 8192, Length: 8000, UID: 2, GID: 20}, false)
		c.Add(linked, false)
		a, _ := tr.Fill(Top, &c)
		if !unread {
			c.Reset()
			c.Add(Entry{Name: []byte("y"), Ino: 4, Links: 1, Disk: 4096, Length: 100, UID: 3, GID: 20}, false)
			c.Add(linked, false)
			tr.Fill(a, &c)
		}
		tr.Finish(ledger.Unreadable)
		return tr
	}
	exactly := func(id uint32, disk, apparent, inodes int64) Owned {
		return Owned{id, ledger.Exactly(disk), ledger.Exactly(apparent), ledger.Exactly(inodes)}
	}
	for _, c := range []struct {
		by   Owners
		want []Owned
	}{
		{NoOwners, []Owned{}},
		{ByUser, []Owned{exactly(2, 12288, 8010, 2), exactly(1, 8192, 0, 2), exactly(3, 4096, 100, 1)}},
		{ByGroup, []Owned{exactly(20, 16384, 8110, 3), exactly(10, 4096, 0, 1), exactly(30, 4096, 0, 1)}},
	} {
		tr := build(c.by, false)
		got := tr.Owners()
		if !slices.Equal(got, c.want) {
			t.Errorf("%d: %+v, want %+v", c.by, got, c.want)
		}
		// Together they have all of it.
		var sum ledger.Bytes
		for _, o := range got {
			sum = sum.Plus(o.Disk)
		}
		if top := tr.Sizes(Top).Disk; c.by != NoOwners && sum != top {
			t.Errorf("%d: %v together, the tree %v", c.by, sum, top)
		}
	}
	// With a folder not read, each has at least what was found.
	got := build(ByUser, true).Owners()
	if len(got) != 2 || got[0].Disk != ledger.AtLeast(12288, ledger.Unreadable) || got[1].Inodes != ledger.AtLeast(2, ledger.Unreadable) {
		t.Errorf("%+v", got)
	}
}

// TestTheNamesRightInAFolderAreLookedAtApart has a folder whose subfolder could not be
// read, one whose own list was cut short, and one that was never read.
func TestTheNamesRightInAFolderAreLookedAtApart(t *testing.T) {
	tr := New(Entry{Name: []byte("top"), Folder: true, Disk: 4096}, Options{Files: true, Since: []int64{100}})
	c := tr.Contents()
	c.Add(Entry{Name: []byte("file"), Links: 1, Disk: 8192, Length: 5000, Born: 200, Written: 200}, false)
	for _, name := range []string{"locked", "cut", "late"} {
		c.Add(Entry{Name: []byte(name), Folder: true, Disk: 4096}, false)
	}
	locked, _ := tr.Fill(Top, &c)
	c.Reset()
	c.Miss(ledger.Unreadable)
	tr.Fill(locked, &c)
	c.Reset()
	c.Add(Entry{Name: []byte("seen"), Links: 1, Disk: 512}, false)
	c.Miss(ledger.Interrupted)
	tr.Fill(locked+1, &c)
	tr.Finish(ledger.Interrupted)
	for id, want := range map[ID]ledger.Reason{Top: 0, locked: ledger.Unreadable, locked + 1: ledger.Interrupted, locked + 2: ledger.Interrupted} {
		if got := tr.Missing(id); got != want {
			t.Errorf("folder %d: missing for %v, want %v", id, got, want)
		}
	}
	if got := tr.Why(Top); got != ledger.Unreadable|ledger.Interrupted {
		t.Errorf("the whole of it: %v", got)
	}
	// The file is all there is right in the top, and is known to the byte. Its
	// deletion leaves the folder's own list.
	own := tr.Files(Top)
	if own.Disk != ledger.Exactly(4096+8192) || own.Freed != ledger.Exactly(8192) || own.Inodes != ledger.Exactly(1) || own.Apparent != ledger.Exactly(5000) {
		t.Errorf("%+v", own)
	}
	if g := tr.FilesGrew(Top, 0); g.New != ledger.Exactly(8192) {
		t.Errorf("%+v", g)
	}
	if got := tr.Files(locked + 1).Disk; got != ledger.AtLeast(4096+512, ledger.Interrupted) {
		t.Errorf("a list that was cut short: %v", got)
	}
}

// TestNamesThatAreShownTwiceCountOnce has a folder at two places, as a bind mount shows it,
// with a file that has another name outside of the tree, and one whose names are all in it.
func TestNamesThatAreShownTwiceCountOnce(t *testing.T) {
	real := File{1, 50}
	for _, twice := range []bool{true, false} {
		tr := New(Entry{Name: []byte("top"), Folder: true, Dev: 1, Ino: 1}, Options{Twice: twice, KeepLinked: true})
		c := tr.Contents()
		c.In(File{1, 1})
		for _, name := range []string{"v1", "v2"} {
			c.Add(Entry{Name: []byte(name), Folder: true, Dev: 1, Ino: 50}, false)
		}
		first, _ := tr.Fill(Top, &c)
		for i := range ID(2) {
			c.Reset()
			c.In(real)
			// f has a name outside, and both names of g are here.
			c.Add(Entry{Name: []byte("f"), Dev: 1, Ino: 9, Links: 2, Disk: 1000}, false)
			c.Add(Entry{Name: []byte("g"), Dev: 1, Ino: 10, Links: 2, Disk: 30}, false)
			c.Add(Entry{Name: []byte("g2"), Dev: 1, Ino: 10, Links: 2, Disk: 30}, false)
			tr.Fill(first+i, &c)
		}
		tr.Finish(ledger.Interrupted)
		want := int64(30)
		if !twice {
			// Not told, the two places of f look like its two names.
			want = 1030
		}
		if got := tr.Sizes(Top); got.Freed != ledger.Exactly(want) || got.Disk != ledger.Exactly(1030) {
			t.Errorf("twice %v: freed %v of %v", twice, got.Freed, got.Disk)
		}
		if got := tr.Sizes(first).Freed; got != ledger.Exactly(30) {
			t.Errorf("twice %v: one of the places frees %v", twice, got)
		}
		names := map[File]uint64{{1, 9}: 1, {1, 10}: 2}
		for _, l := range tr.Linked() {
			if twice && l.Names != names[l.File] || l.Links != 2 {
				t.Errorf("%v has %d of %d names", l.File, l.Names, l.Links)
			}
		}
	}
}
