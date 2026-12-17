package now

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/machine/fanwatch"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
)

// space is the space an open file takes now.
func space(t *testing.T, f *os.File) int64 {
	t.Helper()
	var st syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &st); err != nil {
		t.Fatal(err)
	}
	return st.Blocks * 512
}

// write adds n bytes to a file.
func write(t *testing.T, f *os.File, n int) {
	t.Helper()
	if _, err := f.Write(make([]byte, n)); err != nil {
		t.Fatal(err)
	}
	// The space of a file written but not yet flushed can lag behind.
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
}

// scene is what the test does to a folder while it is watched.
type scene struct {
	dir string
	// idle is open for writing and not written to.
	log, held, idle *os.File
	// The space of the two open files when the watch starts.
	logFrom, heldFrom int64
}

// prepare makes what is there before the watch: a log being written, a file
// deleted and still written, and an older file that is not open.
func prepare(t *testing.T, dir string) *scene {
	s := &scene{dir: dir}
	open := func(name string) *os.File {
		f, err := os.OpenFile(filepath.Join(s.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	s.log = open("log")
	write(t, s.log, 40_000)
	s.idle = open("idle")
	write(t, s.idle, 4_000)
	// Another program only reads the log.
	r, err := os.Open(s.log.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	reader := exec.Command("sleep", "60")
	reader.Stdin = r
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Process.Kill(); reader.Wait() })
	s.held = open("held")
	write(t, s.held, 20_000)
	if err := os.Remove(s.held.Name()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "older"), make([]byte, 10_000), 0o600); err != nil {
		t.Fatal(err)
	}
	s.logFrom, s.heldFrom = space(t, s.log), space(t, s.held)
	return s
}

// act writes while the watch runs, then ends it.
func (s *scene) act(t *testing.T, p *Progress, end func()) {
	for !p.Watching.Load() {
		time.Sleep(time.Millisecond)
	}
	write(t, s.log, 3*65536)
	write(t, s.held, 2*65536)
	if err := os.WriteFile(filepath.Join(s.dir, "made"), make([]byte, 128<<10), 0o600); err != nil {
		t.Error(err)
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "older"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Error(err)
		end()
		return
	}
	write(t, f, 64<<10)
	f.Close()
	end()
}

// watch runs a watch of the scene.
func watch(t *testing.T, s *scene, o Options) *Result {
	ctx, end := context.WithCancel(context.Background())
	defer end()
	var p Progress
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.act(t, &p, end)
	}()
	// The test ends it long before this.
	o.For = time.Minute
	r, err := Run(ctx, s.dir, o, &p)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// find is the file at a path, from a list.
func find(files []File, path string) (File, bool) {
	for _, f := range files {
		if f.Path == path {
			return f, true
		}
	}
	return File{}, false
}

// checkOpen checks what is seen of files held open, with fanotify or without.
func checkOpen(t *testing.T, s *scene, r *Result) {
	t.Helper()
	log, ok := find(r.Files, s.log.Name())
	if want := ledger.Exactly(space(t, s.log) - s.logFrom); !ok || log.Grew != want || log.New || log.Deleted {
		t.Errorf("log: %+v, want growth %v", log, want)
	}
	// The program that only reads it is not named.
	if len(log.By) != 1 || log.By[0].PID != os.Getpid() {
		t.Errorf("log: by %v", log.By)
	}
	if idle, ok := find(r.Files, s.idle.Name()); ok {
		t.Errorf("idle did not grow: %+v", idle)
	}
	held, ok := find(r.Files, s.held.Name())
	if want := ledger.Exactly(space(t, s.held) - s.heldFrom); !ok || held.Grew != want || !held.Deleted {
		t.Errorf("held: %+v, want growth %v", held, want)
	}
	if h, ok := find(r.Held, s.held.Name()); !ok || h.Disk != space(t, s.held) {
		t.Errorf("held is not among the deleted files held open: %+v", r.Held)
	}
	if r.Before.Used <= 0 || r.After.Used <= 0 || r.Took <= 0 {
		t.Errorf("disk %+v %+v, took %v", r.Before, r.After, r.Took)
	}
}

func TestOpenFilesAreSeenWithoutEvents(t *testing.T) {
	s := prepare(t, t.TempDir())
	r := watch(t, s, Options{OpenOnly: true, Every: 50 * time.Millisecond})
	if r.NoEvents != errOpenOnly {
		t.Errorf("events: %v", r.NoEvents)
	}
	checkOpen(t, s, r)
}

func TestEventsFindWhatWasNotHeldOpen(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	s := prepare(t, apart.Disk(t))
	r := watch(t, s, Options{})
	if r.NoEvents != nil {
		t.Skipf("no fanotify: %v", r.NoEvents)
	}
	checkOpen(t, s, r)
	made, ok := find(r.Files, filepath.Join(s.dir, "made"))
	var st syscall.Stat_t
	if err := syscall.Stat(filepath.Join(s.dir, "made"), &st); err != nil {
		t.Fatal(err)
	}
	if !ok || !made.New || made.Grew != ledger.Exactly(st.Blocks*512) || len(made.By) == 0 {
		t.Errorf("made: %+v", made)
	}
	// It was there before, so how much of it came in the watch is a range
	// that holds the 64K written.
	older, ok := find(r.Files, filepath.Join(s.dir, "older"))
	low, _ := older.Grew.Min()
	high, _ := older.Grew.Max()
	if !ok || older.New || low > 64<<10 || high < 64<<10 {
		t.Errorf("older: %+v", older)
	}
}

// TestWhatTheLooksKnowIsKept puts looks and events together for files that are not where
// their path says at the end: one that is open on a mount of its own, one that was
// renamed, and one that was closed and is gone. A file that was only read did not grow.
func TestWhatTheLooksKnowIsKept(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(at("app.log.1"), make([]byte, 80_000), 0o600); err != nil {
		t.Fatal(err)
	}
	// Another file has the name by now.
	if err := os.WriteFile(at("app.log"), make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	rotated, _ := stat(at("app.log.1"))
	writer, reader := []Proc{{PID: 1, Name: "app"}}, []Proc{{PID: 2, Name: "true"}}
	files := map[key]*seen{
		{1, 10, 0}:  {path: at("private"), atStart: true, first: 100, last: 900, links: 1, present: true, placed: true, writers: writer},
		rotated.key: {path: at("app.log"), atStart: true, first: 4096, last: 50_000, links: 1, placed: true, writers: writer},
		{1, 11, 0}:  {path: at("gone"), atStart: true, first: 100, last: 900, links: 1, placed: true, writers: writer},
		{1, 12, 0}:  {path: at("libc.so.6"), first: 2_000_000, last: 2_000_000, born: 5, links: 1, present: true, placed: true, readers: reader},
	}
	var r Result
	r.add(files, map[string]*fanwatch.Change{at("app.log.1"): {Moved: true, PID: 3, Name: "mv"}}, time.Now().Add(time.Hour).UnixNano())
	if len(r.Files) != 2 {
		t.Errorf("%d files grew: %+v", len(r.Files), r.Files)
	}
	if f, ok := find(r.Files, at("private")); !ok || f.Grew != ledger.Exactly(800) {
		t.Errorf("a file open on a mount of its own: %+v", f)
	}
	// It is measured once more where it is, and the one that renamed it did not
	// write it.
	f, ok := find(r.Files, at("app.log.1"))
	if !ok || f.Grew != ledger.Exactly(rotated.disk-4096) || len(f.By) != 1 || f.By[0].Name != "app" {
		t.Errorf("a file that was renamed: %+v", f)
	}
}

// TestALinkToAnOlderFileIsNotNew has the events of cp -al and of a program that puts a file in
// place by a link: one more name of a file that was there takes no space, and neither do the new
// names of files that are only read.
func TestALinkToAnOlderFileIsNotNew(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := os.WriteFile(at("older"), make([]byte, 80_000), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(at("older"), at("link")); err != nil {
		t.Fatal(err)
	}
	st, _ := stat(at("older"))
	if st.born == 0 {
		t.Skip("this filesystem does not tell when a file was made")
	}
	hour := int64(time.Hour)
	for _, c := range []struct {
		about  string
		files  map[key]*seen
		change fanwatch.Change
		start  int64
		want   ledger.Bytes
	}{
		{"linked", nil, fanwatch.Change{Made: true}, st.born + hour, ledger.Exactly(0)},
		{"linked, and a program reads it", map[key]*seen{st.key: {path: at("older"), first: st.disk, last: st.disk, born: st.born, links: 2, placed: true, readers: []Proc{{PID: 2, Name: "tar"}}}},
			fanwatch.Change{Made: true}, st.born + hour, ledger.Exactly(0)},
		{"renamed, and a program reads it", map[key]*seen{st.key: {path: at("older"), first: st.disk, last: st.disk, born: st.born, links: 2, placed: true, readers: []Proc{{PID: 2, Name: "tar"}}}},
			fanwatch.Change{Moved: true}, st.born + hour, ledger.Exactly(0)},
		// All that is known is that something was written.
		{"linked and written", nil, fanwatch.Change{Made: true, Written: true}, st.born + hour, ledger.Between(0, st.disk, ledger.Rewritten)},
		{"made", nil, fanwatch.Change{Made: true, Written: true}, st.born - hour, ledger.Exactly(st.disk)},
		// The kernel's clock goes in steps.
		{"made right after the start", nil, fanwatch.Change{Made: true, Written: true}, st.born + int64(5*time.Millisecond), ledger.Exactly(st.disk)},
	} {
		if c.files == nil {
			c.files = map[key]*seen{}
		}
		c.change.PID, c.change.Name = 3, "cp"
		var r Result
		r.add(c.files, map[string]*fanwatch.Change{at("link"): &c.change}, c.start)
		f, ok := find(r.Files, at("link"))
		if !ok {
			f.Grew = ledger.Exactly(0)
		}
		if len(r.Files) > 1 || f.Grew != c.want || ok && f.New != (c.want == ledger.Exactly(st.disk)) {
			t.Errorf("%s: %+v, want %v", c.about, r.Files, c.want)
		}
	}
}

// TestAWatchEndsWhenItIsToldTo ends a watch of an hour at once, with a last look.
// TestAClockThatIsSetBackMakesNothingOlder has a watch of ten seconds, by the clock on the wall and
// by the one that nobody sets.
func TestAClockThatIsSetBackMakesNothingOlder(t *testing.T) {
	const s = int64(time.Second)
	for end, want := range map[int64]int64{
		110 * s:  100 * s,
		111 * s:  100 * s,
		50 * s:   40 * s,
		3710 * s: 100 * s,
	} {
		if got := behind(100*s, end, 10*time.Second); got != want {
			t.Errorf("from 100 to %d: %d, want %d", end/s, got/s, want/s)
		}
	}
}

func TestAWatchEndsWhenItIsToldTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, end := context.WithCancel(t.Context())
		looks := 0
		start := time.Now()
		time.AfterFunc(2500*time.Millisecond, end)
		if err := watchFor(ctx, Options{For: time.Hour}, func() error { looks++; return nil }); err != nil {
			t.Error(err)
		}
		// One each second, and one at the end.
		if took := time.Since(start); took != 2500*time.Millisecond || looks != 3 {
			t.Errorf("ended after %v with %d looks", took, looks)
		}
	})
}

// TestGrowthWithoutABirthSaysSo takes an older file from a filesystem that records no
// births: it may be a new one.
func TestGrowthWithoutABirthSaysSo(t *testing.T) {
	s := seen{first: 10, last: 30, writers: []Proc{{PID: 1}}}
	if got, want := s.grew(100), ledger.Between(20, 30, ledger.Rewritten|ledger.Undated); got != want {
		t.Errorf("%v, want %v", got, want)
	}
	s.born = 50
	if got, want := s.grew(100), ledger.Between(20, 30, ledger.Rewritten); got != want {
		t.Errorf("born before the watch: %v, want %v", got, want)
	}
}

// TestAnInodeNumberGivenAgainIsAnotherFile puts a file that was made during the watch at the
// path of one that was deleted, with its inode number, as ext4 does at once. On a filesystem
// that records births they differ there, and elsewhere the event says that it was made.
func TestAnInodeNumberGivenAgainIsAnotherFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	if err := os.WriteFile(path, make([]byte, 80_000), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := stat(path)
	for _, born := range []int64{st.key.born, st.key.born - 1} {
		// What the looks saw of the older file: another size, and not open now.
		k := st.key
		k.born = born
		files := map[key]*seen{k: {path: filepath.Join(dir, "elsewhere"), atStart: true, first: 170 << 20, last: 170 << 20, born: 5, links: 1, writers: []Proc{{PID: 1, Name: "app"}}}}
		var r Result
		r.add(files, map[string]*fanwatch.Change{path: {Made: true, Written: true, PID: 2, Name: "app"}}, 1)
		if len(r.Files) != 1 || !r.Files[0].New || r.Files[0].Grew != ledger.Exactly(st.disk) {
			t.Errorf("%+v", r.Files)
		}
	}
}

// TestTheProgramSeenWritingIsNamedFirst has a file that a shell writes to, and that the
// programs it started hold open for writing as well: the shell is the one named first.
func TestTheProgramSeenWritingIsNamedFirst(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	if err := os.WriteFile(path, make([]byte, 80_000), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := stat(path)
	files := map[key]*seen{st.key: {path: path, atStart: true, first: 4096, last: st.disk, born: st.key.born, links: 1, present: true,
		writers: []Proc{{PID: 12, Name: "sleep"}, {PID: 250, Name: "sh"}, {PID: 13, Name: "sleep"}}}}
	var r Result
	r.add(files, map[string]*fanwatch.Change{path: {Written: true, PID: 250, Name: "sh"}}, 1)
	if len(r.Files) != 1 || !slices.Equal(r.Files[0].By, []Proc{{250, "sh"}, {12, "sleep"}, {13, "sleep"}}) {
		t.Errorf("%+v", r.Files)
	}
}
