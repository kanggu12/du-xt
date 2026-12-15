package now

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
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
func prepare(t *testing.T) *scene {
	s := &scene{dir: t.TempDir()}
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
	s := prepare(t)
	r := watch(t, s, Options{OpenOnly: true, Every: 50 * time.Millisecond})
	if r.NoEvents != errOpenOnly {
		t.Errorf("events: %v", r.NoEvents)
	}
	checkOpen(t, s, r)
}

func TestEventsFindWhatWasNotHeldOpen(t *testing.T) {
	s := prepare(t)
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
