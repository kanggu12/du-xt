// Package scan measures a folder with everything below it.
package scan

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	pathpkg "path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/pattern"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Options say what to measure and how.
type Options struct {
	files.Options
	// Exclude leaves out what matches, with everything below it.
	Exclude pattern.Set
	// As is the path of the top that Exclude sees, or empty for the one given. Patterns are
	// written for one path, and a later scan can be given another one to the same folder.
	As string
	// Readers is how many folders are read at once. 0 is the default, and a scan of a
	// slow disk then tries whether one is faster.
	Readers int
	paced   bool
	// FilesTo keeps the files down to this depth on their own, for showing them:
	// 1 for the files directly in the top. Others only count in their folder.
	FilesTo int
	// FilesMost limits that to the files of a folder that Rank puts first. The
	// others count in their folder, and in Result.Dropped when their rank is above
	// 0. A folder can have a million files, and a table shows a few. 0 is no limit.
	FilesMost int
	Rank      func(tree.Entry) int64
	// Others are the other folders given, when they are to be added up. The
	// result then says which of them are inside this one. It may have this one
	// as well.
	Others map[tree.File]bool
	// Since are moments, oldest first, in nanoseconds since 1970, for
	// tree.Grew. Setting them sets Times.
	Since []int64
	// Identity keeps tree.Identity for each folder, for comparing scans. It
	// sets Times, for when a folder was made.
	Identity bool
	// Owners adds up what each owner or group has, for tree.Owners.
	Owners tree.Owners
	// Files keeps what tree.Files needs, for the files right in each folder.
	Files bool
	// Linked keeps the files with several names for tree.Linked, as Others does.
	Linked bool
	// Tape is set for a filesystem that keeps files on tape as well, as GPFS does with
	// Storage Archive. Such a file takes less space on the disk than its length. The tree
	// counts how much less, file by file, and nothing else changes.
	Tape bool
	// TapeOn are the filesystems, by number, whose files Tape counts. None is all.
	TapeOn []uint64
}

// Result is a measured folder.
type Result struct {
	// Path is the folder as it was given.
	Path string
	// Tree has the sizes. It is finished.
	Tree *tree.Tree
	// File says which folder it is.
	File tree.File
	// Met are the folders of Options.Others that are inside this one.
	Met []tree.File
	// Problems are what could not be measured, sorted by path, and at most
	// maxProblems of them. More counts the rest.
	Problems []Problem
	More     int
	// Elsewhere is how many names in a folder are left out with OneFilesystem, as
	// another filesystem is mounted there. Folders with none are not in it. ElsewhereAt is the
	// path of the first.
	Elsewhere   map[tree.ID]int
	ElsewhereAt string
	// Fixed is how many files and folders this user cannot delete, with Options.Rights: they
	// are locked, in a folder that is closed to changes, or somebody else's in one such as /tmp.
	// FixedAt is the path of the first.
	Fixed   int
	FixedAt string
	// Dropped is how many files Options.FilesMost left out.
	Dropped int
	// Left is how many known folders were not read because the scan was
	// stopped.
	Left int
	// Tape is Options.Tape.
	Tape bool
}

// Problem is a folder that could not be measured whole.
type Problem struct {
	// Path includes the path of the top.
	Path string
	// Names is how many names in the folder could not be measured. It is 0 when
	// the folder itself could not be read, and for a file whose size cannot be.
	Names int
	Err   error
}

// maxProblems limits the memory for problems: a disk can hold millions of folders
// that another user closed.
const maxProblems = 10_000

// grace is how long a stopped scan waits for its readers. A server that does not
// answer can hold one forever.
const grace = 500 * time.Millisecond

// Progress is how far a scan is, for showing while it runs.
type Progress struct {
	// Inodes and Disk count the files so far and their space.
	Inodes, Disk atomic.Int64
	// where is a folder that was just read.
	where atomic.Pointer[string]
}

// Where is the path of a folder that was read a moment ago.
func (p *Progress) Where() string {
	if w := p.where.Load(); w != nil {
		return *w
	}
	return ""
}

// DefaultReaders is how many folders are read at once when nothing else is asked
// for. With nothing in the cache a scan waits for the disk, and a disk answers many
// questions at once, so a computer with few CPUs has as many readers as a larger one:
// with 4 CPUs an SSD took 2.3 s for what 4 readers took 5.2 s for, and a disk over a
// network with answers after 1 ms took 0.5 s in place of 1.7 s.
func DefaultReaders() int { return min(max(runtime.GOMAXPROCS(0), 16), 32) }

// Excluded reports whether the folder given is itself left out. du compares it
// with the patterns as well, so `--exclude='*.log' *` does what it looks like. A
// slash at the end is part of the name there: "logs" leaves out logs, and not logs/.
// "." and ".." are not names, and no pattern leaves them out.
func (o Options) Excluded(path string) bool {
	dir, name := pathpkg.Split(strings.TrimRight(path, "/"))
	return name != "" && name != "." && name != ".." && o.Exclude.Match(dir, []byte(path[len(dir):]))
}

// Run measures the folder or file at path. The error is for a path with nothing to
// measure. When ctx ends, Run returns what was measured until then.
func Run(ctx context.Context, path string, o Options, p *Progress) (*Result, error) {
	// The tree only counts times that the reader asked for.
	o.Times = o.Times || len(o.Since) > 0 || o.Identity
	if o.Readers <= 0 {
		o.Readers, o.paced = DefaultReaders(), true
	}
	o.Options.Readers = o.Readers
	top, twice, loop, err := open(ctx, path, o.Options)
	if err != nil {
		return nil, err
	}
	top.Once = !loop
	res, _ := run(ctx, path, source{
		top:     top.Entry,
		refused: top.Refused,
		twice:   twice,
		reader:  func() reader { return top.Reader() },
		stop:    top.Stop,
		most:    top.Most,
		close:   top.Close,
	}, o, p)
	return res, nil
}

// openTop opens the folder or file that a scan starts from. Tests put another in.
var openTop = files.Open

// ErrUnanswered is for a folder or file that did not answer before ctx ended, so nothing of it
// was read.
var ErrUnanswered = errors.New("it did not answer before the scan was stopped")

// open opens the folder or file at path, and finds whether a folder can be met in it again,
// until ctx ends. A filesystem that a server far away has can leave the calls hanging, and they
// do not look at ctx: they go on by themselves then, and what they open is closed.
func open(ctx context.Context, path string, o files.Options) (top *files.Top, twice, loop bool, err error) {
	type opened struct {
		top         *files.Top
		twice, loop bool
		err         error
	}
	c := make(chan opened, 1)
	opening := openTop
	go func() {
		top, err := opening(path, o)
		var twice, loop bool
		if err == nil && top.Entry.Folder {
			twice, loop = mounts.Repeated(path)
		}
		c <- opened{top, twice, loop, err}
	}()
	var got opened
	select {
	case got = <-c:
	case <-ctx.Done():
		select {
		// One that answers soon after counts: a scan that had no time at all has its top.
		case got = <-c:
		case <-time.After(grace):
			go func() {
				if late := <-c; late.err == nil {
					late.top.Close()
				}
			}()
			return nil, false, false, ErrUnanswered
		}
	}
	return got.top, got.twice, got.loop, got.err
}

// Identify says which folder or file a path leads to, for Options.Others.
func Identify(path string, o Options) (f tree.File, ok bool) {
	top, err := files.Open(path, o.Options)
	if err != nil {
		return tree.File{}, false
	}
	defer top.Close()
	return tree.File{Dev: top.Entry.Dev, Ino: top.Entry.Ino}, true
}

// source is where the folders come from.
type source struct {
	top     tree.Entry
	refused error
	// twice is set when a folder can be found in it more than once.
	twice bool
	// reader makes a reader. Each goroutine has its own.
	reader func() reader
	// stop makes the readers come back soon, and most bounds how many are at work.
	stop func()
	most func(n int)
	// close ends the source. It is called once, when the last reader is done,
	// which can be after the result is out.
	close func()
}

// reader reads one folder at a time, as files.Reader does.
type reader interface {
	Read(at files.Place, skip files.Skip, each files.Each) (*files.Folder, error)
	Close()
}

// Join puts the path of a folder behind the path of the top.
func Join(top, path string) string {
	if path == "" {
		return top
	}
	if strings.HasSuffix(top, "/") {
		return top + path
	}
	return top + "/" + path
}

// run measures what a source has. done is false when a reader did not come back.
func run(ctx context.Context, path string, src source, o Options, p *Progress) (res *Result, done bool) {
	s := &scan{path: path, top: tree.File{Dev: src.top.Dev, Ino: src.top.Ino}, o: o, progress: p, tree: tree.New(src.top, tree.Options{KeepLinked: o.Linked || o.Others != nil, Since: o.Since, Identity: o.Identity, Owners: o.Owners, Files: o.Files, Twice: src.twice, Holes: o.Tape, HolesOn: o.TapeOn})}
	s.ready.L = &s.mu
	res = &Result{Path: path, Tree: s.tree, File: s.top, Tape: o.Tape}
	// A file that a filter leaves out is not counted.
	if !src.top.Out {
		p.count(src.top)
	}
	done = true
	switch {
	case !src.top.Folder:
		src.close()
	case src.refused != nil:
		src.close()
		var c tree.Contents
		c.Miss(ledger.Unreadable)
		s.tree.Fill(tree.Top, &c)
		s.problem(Problem{Path: path, Err: src.refused})
	default:
		done = s.read(ctx, src)
	}
	res.Left = s.tree.Finish(ledger.Interrupted)
	res.Dropped = int(s.dropped.Load())
	s.mu.Lock()
	defer s.mu.Unlock()
	res.Problems, res.More, res.Met = slices.Clone(s.problems), s.more, slices.Clone(s.met)
	res.Elsewhere, res.ElsewhereAt = maps.Clone(s.elsewhere), s.elsewhereAt
	res.Fixed, res.FixedAt = s.fixed, s.fixedAt
	slices.SortFunc(res.Problems, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Names, b.Names))
	})
	return res, done
}

// count adds a file to the progress.
func (p *Progress) count(e tree.Entry) {
	p.Inodes.Add(1)
	p.Disk.Add(share(e))
}

// share is the part of a file's space that one of its names stands for. Over all
// names it adds up to the file.
func share(e tree.Entry) int64 {
	// Not known, and nothing to add.
	if e.Disk < 0 {
		return 0
	}
	if e.Folder || e.Links < 2 {
		return e.Disk
	}
	return e.Disk / int64(e.Links)
}

// scan is one run.
type scan struct {
	path     string
	top      tree.File
	o        Options
	progress *Progress
	tree     *tree.Tree
	// stopped is set when the scan has to end early.
	stopped atomic.Bool
	// dropped counts the files that FilesMost left out.
	dropped atomic.Int64

	// mu guards what follows.
	mu sync.Mutex
	// ready is signalled when there is a folder to read, or nothing more to
	// come.
	ready sync.Cond
	// The folders to read. The first levels come first and in order, so a scan
	// that is stopped early has seen every large folder. Below them the newest
	// comes first, which keeps the list short.
	shallow, deep []job
	// With one reader those below wait in sweep.
	sweep sweep
	// busy is how many readers are reading, and can still find folders.
	// waiting is how many have nothing to do, running how many there are, and
	// unused how many can still be started.
	busy, waiting, running, unused int
	// most is how many may read at once, or 0 for all of them.
	most int
	// start starts one more reader. The caller holds mu.
	start func()

	problems  []Problem
	more      int
	met       []tree.File
	elsewhere map[tree.ID]int
	// elsewhereAt and fixedAt are the paths of the first ones.
	elsewhereAt string
	fixed       int
	fixedAt     string
}

// shallowTo is the depth down to which folders are read level by level. The top is
// at depth 0.
const shallowTo = 2

// job is a folder to read.
type job struct {
	id    tree.ID
	depth int
	// dir is the path of the folder it is in, from the top. All folders found
	// there share the one string.
	dir, name string
	// in is the folder it is in, and file says which folder this one is.
	in   *files.Folder
	file tree.File
}

// path is the folder's path from the top.
func (j job) path() string {
	if j.dir == "" {
		return j.name
	}
	return j.dir + "/" + j.name
}

// read runs the readers until everything is read or ctx ends.
func (s *scan) read(ctx context.Context, src source) (done bool) {
	// Told now and not only by the goroutine below: ctx may have ended already.
	if ctx.Err() != nil {
		src.close()
		return true
	}
	defer context.AfterFunc(ctx, func() { s.stop(); src.stop() })()
	s.shallow = []job{{id: tree.Top, file: s.top}}
	n := s.o.Readers
	if n <= 0 {
		n = DefaultReaders()
	}
	all := make(chan struct{})
	s.start = func() {
		s.unused--
		s.running++
		go func() {
			w := worker{scan: s, src: src.reader(), contents: s.tree.Contents()}
			w.run()
			w.src.Close()
			s.mu.Lock()
			defer s.mu.Unlock()
			// The last one ends the scan. Only a running reader starts another.
			if s.running--; s.running == 0 {
				// A scan that was stopped leaves folders that nobody reads.
				for _, list := range [][]job{s.shallow, s.deep, s.sweep.ahead, s.sweep.behind} {
					for _, j := range list {
						j.in.Leave()
					}
				}
				s.shallow, s.deep, s.sweep = nil, nil, sweep{}
				src.close()
				close(all)
			}
		}()
	}
	// One to begin with. It starts the others when it finds folders for them:
	// many folders given on a command line have none.
	s.unused = n
	s.mu.Lock()
	// The only reader goes over the disk as one that is left alone does.
	if n == 1 {
		s.most = 1
	}
	s.start()
	s.mu.Unlock()
	if n > 1 && s.o.paced {
		go s.pace(all, src.most)
	}
	select {
	case <-all:
		return true
	case <-ctx.Done():
	}
	select {
	case <-all:
		return true
	case <-time.After(grace):
		return false
	}
}

// stop ends the scan early.
func (s *scan) stop() {
	s.stopped.Store(true)
	// With the lock, so that no reader is between looking and waiting.
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready.Broadcast()
}

// next gives a reader its next folder. found are the folders in the one it has
// just read, and first is true when it has read none yet. ok is false when there
// is nothing left to do.
func (s *scan) next(found []job, first bool) (j job, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !first {
		s.busy--
	}
	if len(found) > 0 {
		switch {
		case found[0].depth <= shallowTo:
			s.shallow = append(s.shallow, found...)
		case s.most == 1:
			s.sweep.add(found)
		default:
			s.deep = append(s.deep, found...)
		}
	}
	for !s.stopped.Load() && s.busy > 0 && (s.pending() == 0 || s.most > 0 && s.busy >= s.most) {
		s.waiting++
		s.ready.Wait()
		s.waiting--
	}
	if s.stopped.Load() || s.pending() == 0 {
		// The others can go home as well.
		s.ready.Broadcast()
		return job{}, false
	}
	switch {
	case len(s.shallow) > 0:
		j, s.shallow = s.shallow[0], s.shallow[1:]
	case s.most == 1:
		j = s.sweep.next()
	default:
		last := len(s.deep) - 1
		j, s.deep = s.deep[last], s.deep[:last]
	}
	s.busy++
	// One more folder is for one more reader, which does the same for the next.
	if s.pending() > 0 && (s.most == 0 || s.busy < s.most) {
		if s.waiting > 0 {
			s.ready.Signal()
		} else if s.unused > 0 {
			s.start()
		}
	}
	return j, true
}

// pending is how many folders wait to be read.
func (s *scan) pending() int {
	return len(s.shallow) + len(s.deep) + len(s.sweep.ahead) + len(s.sweep.behind)
}

// problem records what could not be measured.
func (s *scan) problem(p Problem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.problems) < maxProblems {
		s.problems = append(s.problems, p)
	} else {
		s.more++
	}
}

// mounted records that n names in a folder are on other filesystems, the first of them at a path.
func (s *scan) mounted(id tree.ID, n int, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.elsewhere == nil {
		s.elsewhere = map[tree.ID]int{}
	}
	if s.elsewhere[id] = n; s.elsewhereAt == "" || path < s.elsewhereAt {
		s.elsewhereAt = path
	}
}

// stay records that n names cannot be deleted, all of them right in or at a path.
func (s *scan) stay(path string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fixed += n; s.fixedAt == "" || path < s.fixedAt {
		s.fixedAt = path
	}
}

// meet records that another folder given is inside this one.
func (s *scan) meet(f tree.File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.met = append(s.met, f)
}

// worker reads folders one after the other.
type worker struct {
	*scan
	src reader
	// The folder it is at: what is in it, the names of its subfolders one after
	// the other with where each ends, and the first error about a name.
	contents tree.Contents
	names    []byte
	ends     []int
	places   []int
	files    []tree.File
	missed   Problem
	first    []ranked
}

// ranked is a file that is kept so far, as one of the first by its rank.
type ranked struct {
	rank int64
	e    tree.Entry
}

// after reports whether a file comes after another one. Files of one rank go by name, so
// that the same ones are kept whatever order the folder has them in.
func (a ranked) after(b ranked) bool {
	return a.rank < b.rank || a.rank == b.rank && bytes.Compare(a.e.Name, b.e.Name) > 0
}

// keep counts a file, and keeps it on its own when it is one of the first by its rank.
// The one that has to go for it is counted in the folder.
func (w *worker) keep(e tree.Entry) {
	rank := w.o.Rank(e)
	if n := len(w.first); rank <= 0 || n == w.o.FilesMost && !w.first[0].after(ranked{rank, e}) {
		if rank > 0 {
			w.dropped.Add(1)
		}
		w.contents.Add(e, false)
		return
	}
	// The name is good only until the next one is read.
	e.Name = bytes.Clone(e.Name)
	// first is a heap with the last of them on top.
	if len(w.first) < w.o.FilesMost {
		w.first = append(w.first, ranked{rank, e})
		for i := len(w.first) - 1; i > 0 && w.first[i].after(w.first[(i-1)/2]); i = (i - 1) / 2 {
			w.first[i], w.first[(i-1)/2] = w.first[(i-1)/2], w.first[i]
		}
		return
	}
	w.dropped.Add(1)
	w.contents.Add(w.first[0].e, false)
	w.first[0] = ranked{rank, e}
	for i := 0; ; {
		last := i
		for _, kid := range []int{2*i + 1, 2*i + 2} {
			if kid < len(w.first) && w.first[kid].after(w.first[last]) {
				last = kid
			}
		}
		if last == i {
			return
		}
		w.first[i], w.first[last] = w.first[last], w.first[i]
		i = last
	}
}

// run reads until there is nothing left.
func (w *worker) run() {
	var found []job
	for first := true; ; first = false {
		j, ok := w.next(found, first)
		if !ok {
			return
		}
		found = w.folder(j, found[:0])
	}
}

// folder reads one folder into the tree and returns the folders in it.
func (w *worker) folder(j job, found []job) []job {
	path := j.path()
	w.contents.Reset()
	w.contents.In(j.file)
	w.names, w.ends, w.places, w.files, w.missed = w.names[:0], w.ends[:0], w.places[:0], w.files[:0], Problem{}
	keep := j.depth < w.o.FilesTo
	var inodes, disk int64
	// How many names there are, how many of them are locked, and the first of those.
	listed, locked, lockedAt := 0, 0, ""
	var skip files.Skip
	if !w.o.Exclude.Empty() {
		dir := strings.TrimRight(Join(cmp.Or(w.o.As, w.path), path), "/") + "/"
		skip = func(name []byte) bool { return w.o.Exclude.Match(dir, name) }
	}
	here, err := w.src.Read(files.Place{Path: path, Name: j.name, File: j.file, In: j.in}, skip, func(e tree.Entry, err error) bool {
		if err != nil {
			w.contents.Miss(ledger.Unreadable)
			if w.missed.Names++; w.missed.Err == nil {
				w.missed.Err = err
			}
			return true
		}
		if e.Folder {
			w.places = append(w.places, w.contents.Len())
			w.names = append(w.names, e.Name...)
			w.ends = append(w.ends, len(w.names))
			w.files = append(w.files, e.File())
		}
		// The sizes lack it, and this says which it is.
		if e.Disk < 0 {
			w.problem(Problem{Path: Join(Join(w.path, path), string(e.Name)), Err: files.ErrImpossible})
		}
		if f := e.File(); w.o.Others != nil && w.o.Others[f] {
			w.meet(f)
		}
		if keep && !e.Folder && w.o.FilesMost > 0 {
			w.keep(e)
		} else {
			w.contents.Add(e, keep)
		}
		if listed++; e.Fixed {
			if at := string(e.Name); locked == 0 || at < lockedAt {
				lockedAt = at
			}
			locked++
		}
		inodes++
		disk += share(e)
		// A large folder takes its time, and people and pace look at the numbers.
		if inodes == 100 {
			w.progress.Inodes.Add(inodes)
			w.progress.Disk.Add(disk)
			inodes, disk = 0, 0
		}
		if w.stopped.Load() {
			w.contents.Miss(ledger.Interrupted)
			return false
		}
		return true
	})
	switch {
	case err == files.ErrStopped:
		w.contents.Miss(ledger.Interrupted)
	case err != nil:
		w.contents.Miss(ledger.Unreadable)
		w.problem(Problem{Path: Join(w.path, path), Err: err})
	}
	if here.Fixed() && listed > 0 {
		w.stay(Join(w.path, path), listed)
	} else if w.o.Rights && locked > 0 {
		w.stay(Join(Join(w.path, path), lockedAt), locked)
	}
	for _, f := range w.first {
		w.contents.Add(f.e, true)
	}
	w.first = w.first[:0]
	if w.missed.Names > 0 {
		w.missed.Path = Join(w.path, path)
		w.problem(w.missed)
	}
	first, ok := w.tree.Fill(j.id, &w.contents)
	if !ok {
		here.Keep(0)
		return found
	}
	here.Keep(len(w.ends))
	if n, first := here.Elsewhere(); n > 0 {
		w.mounted(j.id, n, Join(Join(w.path, path), first))
	}
	w.progress.Inodes.Add(inodes)
	w.progress.Disk.Add(disk)
	w.progress.where.Store(&path)
	// One string for all names, which the jobs take their parts of.
	names, from := string(w.names), 0
	for i, end := range w.ends {
		found = append(found, job{id: first + tree.ID(w.places[i]), depth: j.depth + 1, dir: path, name: names[from:end], in: here, file: w.files[i]})
		from = end
	}
	return found
}
