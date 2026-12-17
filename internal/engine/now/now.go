// Package now finds what fills a disk right now, without reading its folders. It
// looks at the files that programs hold open, again and again, and with root it
// also follows every file made, written and deleted on the disk.
package now

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/machine/fanwatch"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/machine/procs"
)

// Options say how to watch.
type Options struct {
	// For is how long to watch, and Every how often to look at the open files
	// in that time. Every is a second when it is 0.
	For, Every time.Duration
	// OpenOnly leaves fanotify out even for root, to test what is seen
	// without it.
	OpenOnly bool
}

// Progress is how far a watch is, for showing while it runs.
type Progress struct {
	// Grew is how much the disk grew so far, in bytes.
	Grew atomic.Int64
	// Watching is set once the files open at the start are known: what is
	// written after it counts.
	Watching atomic.Bool
}

// Proc is a program.
type Proc struct {
	PID int
	// Name is empty when it ended before it was looked up.
	Name string
}

// File is one file that grew, or that a program holds after it was deleted.
type File struct {
	// Path is the path the program sees. Contained is set when that is inside
	// a container, which sees its own files.
	Path      string
	Contained bool
	// New is set for a file made during the watch, and Deleted for one that
	// was deleted and is still held open.
	New, Deleted bool
	// Grew is how much it grew during the watch, and Disk its space at the end.
	Grew ledger.Bytes
	Disk int64
	// By are the programs that wrote to it or hold it open for that, those seen
	// writing first. For a file in Held they are all that hold it.
	By []Proc
}

// Result is one watch.
type Result struct {
	Disk mounts.Disk
	// Took is how long it watched.
	Took time.Duration
	// Before and After are the filesystem's own numbers at the start and the
	// end.
	Before, After mounts.Usage
	// Files are those that grew or shrank, the most first.
	Files []File
	// Held are the deleted files that programs still hold open at the end, the
	// largest first. Their space comes back when the last one closes them.
	Held []File
	// Refused is how many programs could not be looked at: those of other
	// users, without root.
	Refused int
	// NoEvents is why fanotify did not watch, or nil when it did.
	NoEvents error
	// Lost is set when the kernel dropped events.
	Lost bool
	// Gone is how many files older than the watch were deleted. What they
	// freed is not known.
	Gone int
}

// Account sets the growth of the files against the growth of the disk.
func (r *Result) Account() ledger.Account {
	var visible, deleted ledger.Bytes
	for _, f := range r.Files {
		if f.Deleted {
			deleted = deleted.Plus(f.Grew)
		} else {
			visible = visible.Plus(f.Grew)
		}
	}
	return ledger.Account{
		Reported: r.After.Used - r.Before.Used,
		Found:    []ledger.Line{{Kind: ledger.Visible, Size: visible}, {Kind: ledger.DeletedOpen, Size: deleted}},
	}
}

// slack is how far the times of a filesystem can be behind the clock: the kernel gives them in
// steps of a few milliseconds.
const slack = int64(20 * time.Millisecond)

// isNew reports whether a file that an event says was made is a new one. A hard link to an older
// file tells the same, and takes no space.
func isNew(c *fanwatch.Change, st found, start int64) bool {
	return c.Made && (st.born == 0 || st.born >= start-slack)
}

// key says which file it is. A filesystem gives the inode number of a deleted file to the
// next one that is made, often at once, so when it was made is a part of it. That is 0
// where it is not recorded.
type key struct {
	dev, ino uint64
	born     int64
}

// seen is what is known of one file.
type seen struct {
	// path is where it is, and opened what the program that has it open calls it.
	path, opened string
	contained    bool
	// first is its space when it was first seen, and last when it was last.
	first, last int64
	// atStart is set when the first time was the start of the watch, and made
	// when it was made during the watch.
	atStart, made bool
	// present is set when it was in the last look at the open files.
	present bool
	// born is when it was made, or 0 where that is not recorded.
	born  int64
	links uint64
	// unnamed is set when the name it was opened by is gone.
	unnamed bool
	// placed is set when path is where this program finds the file, and not only
	// where the one that has it open does.
	placed bool
	// event is set when the kernel told of it.
	event bool
	// upper is where a file written through an overlay filesystem is on the
	// disk itself, or "".
	upper string
	// writers wrote to it or hold it open for that, and readers only read. wrote are
	// the numbers of those the kernel told of as they wrote.
	writers, readers []Proc
	wrote            []int
}

// grew is how much the file grew since start.
func (s *seen) grew(start int64) ledger.Bytes {
	switch {
	case s.atStart:
		return ledger.Exactly(s.last - s.first)
	case s.made || (s.born != 0 && s.born >= start):
		return ledger.Exactly(s.last)
	}
	// An older file first seen later grew by at least what came after that,
	// and at most by all of it.
	//
	// One that only readers had open did not grow at all. Every program starts
	// with reading its libraries.
	if len(s.writers) == 0 && !s.event && s.last == s.first {
		return ledger.Exactly(0)
	}
	why := ledger.Rewritten
	if s.born == 0 {
		why |= ledger.Undated
	}
	return ledger.Between(s.last-s.first, s.last, why)
}

// add counts a program once.
func (s *seen) add(p Proc, writing bool) {
	list := &s.readers
	if writing {
		list = &s.writers
	}
	if !slices.ContainsFunc(*list, func(q Proc) bool { return q.PID == p.PID }) {
		*list = append(*list, p)
	}
}

// writing are the programs that wrote to it or hold it open for that: first those the kernel
// told of as they wrote, as a program can hold a file only because the one that started it
// did.
func (s *seen) writing() []Proc {
	by := sorted(s.writers)
	slices.SortStableFunc(by, func(a, b Proc) int {
		return cmp.Compare(b2i(!slices.Contains(s.wrote, a.PID)), b2i(!slices.Contains(s.wrote, b.PID)))
	})
	return by
}

// b2i is 1 for true.
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sorted are programs in the order of their numbers.
func sorted(by []Proc) []Proc {
	by = slices.Clone(by)
	slices.SortFunc(by, func(a, b Proc) int { return cmp.Compare(a.PID, b.PID) })
	return by
}

// holders are all programs that have it open.
func (s *seen) holders() []Proc {
	by := slices.Clone(s.writers)
	for _, p := range s.readers {
		if !slices.ContainsFunc(by, func(q Proc) bool { return q.PID == p.PID }) {
			by = append(by, p)
		}
	}
	return sorted(by)
}

// Run watches the disk that holds path.
func Run(ctx context.Context, path string, o Options, p *Progress) (*Result, error) {
	disk, err := mounts.Find(path)
	if err != nil {
		return nil, err
	}
	// A file made after this is new. The disk is measured before the files at
	// the start and after them at the end, so what is written in between can
	// only go unexplained, and nothing counts twice.
	start := time.Now()
	before, err := disk.Usage()
	if err != nil {
		return nil, err
	}
	r := &Result{Disk: disk, Before: before}
	var watch *fanwatch.Watch
	if o.OpenOnly {
		r.NoEvents = errOpenOnly
	} else {
		watch, r.NoEvents = fanwatch.Start(cmp.Or(disk.Whole, path))
	}
	files := map[key]*seen{}
	names := map[int]string{}
	// uppers are the files of overlay filesystems found in their upper
	// folders, by the key of the overlay. A file is looked up there once: one
	// deleted later is no longer there, and is still the same file.
	uppers := map[key]upper{}
	programs := procs.NewScanner(disk.Holds)
	look := func(first bool) error {
		opens, refused, err := programs.Scan()
		if err != nil {
			return err
		}
		r.Refused = max(r.Refused, refused)
		for _, s := range files {
			s.present = false
		}
		for _, op := range opens {
			k := key{op.Dev, op.Ino, op.Born}
			// The events name a file written through an overlay by its
			// place on the disk, so it is counted as that file.
			up, ok := uppers[k]
			if !ok {
				up = inUpper(disk, op)
				uppers[k] = up
			}
			if up.path != "" {
				k = up.key
			}
			s := files[k]
			if s == nil {
				s = &seen{first: op.Disk, atStart: first, born: op.Born, upper: up.path}
				files[k] = s
			}
			s.last, s.links, s.present = op.Disk, op.Links, true
			s.place(disk, k, op)
			// A program's name is read once: it can change, and end.
			name, ok := names[op.PID]
			if !ok {
				name = procs.Name(op.PID)
				names[op.PID] = name
			}
			s.add(Proc{op.PID, name}, op.Writing)
		}
		return nil
	}
	err = look(true)
	if err == nil {
		p.Watching.Store(true)
		err = watchFor(ctx, o, func() error {
			if u, err := disk.Usage(); err == nil {
				p.Grew.Store(u.Used - before.Used)
			}
			return look(false)
		})
	}
	var changes map[string]*fanwatch.Change
	if watch != nil {
		changes, r.Lost = watch.Stop()
	}
	if err != nil {
		return nil, err
	}
	end := time.Now()
	// Sub goes by a clock that nobody sets, and UnixNano by the other one.
	r.add(files, changes, behind(start.UnixNano(), end.UnixNano(), end.Sub(start)))
	if r.After, err = disk.Usage(); err != nil {
		return nil, err
	}
	r.Took = time.Since(start)
	return r, nil
}

// behind is the start of a watch on the clock of its end, in nanoseconds since 1970. A clock that
// was set back meanwhile gives a new file an earlier time than the start had.
func behind(start, end int64, took time.Duration) int64 { return start + min(end-start-int64(took), 0) }

// errOpenOnly is why fanotify did not watch when it was left out.
var errOpenOnly = errorString("left out")

// errorString is an error that is a constant.
type errorString string

func (e errorString) Error() string { return string(e) }

// watchFor calls look every o.Every until o.For is over or ctx ends, and once at
// the end.
func watchFor(ctx context.Context, o Options, look func() error) error {
	every := time.NewTicker(cmp.Or(o.Every, time.Second))
	defer every.Stop()
	end := time.NewTimer(o.For)
	defer end.Stop()
	for {
		select {
		case <-ctx.Done():
			return look()
		case <-end.C:
			return look()
		case <-every.C:
			if err := look(); err != nil {
				return err
			}
		}
	}
}

// place keeps the path of a file that is open. A program with mounts of its own sees the
// file at a path that is another file here, or none, so the path here is looked for, and
// taken once it leads to the same file.
func (s *seen) place(disk mounts.Disk, k key, op procs.Open) {
	// It has another path once it, or a folder above it, was renamed.
	if s.unnamed = op.Unnamed; s.placed && !op.Unnamed && s.opened == op.Path {
		return
	}
	s.opened = op.Path
	s.path, s.contained, s.placed = op.Path, op.Contained, !op.Apart
	if !op.Apart || op.Unnamed {
		return
	}
	if here, ok := disk.Here(op.Mount, op.Path); ok {
		if st, ok := stat(here); ok && st.key == k {
			s.path, s.contained, s.placed = here, false, true
		}
	}
}

// add puts together what the looks and the events found.
func (r *Result) add(files map[key]*seen, changes map[string]*fanwatch.Change, start int64) {
	// Where each file that the events tell of is now.
	at := make(map[string]found, len(changes))
	path := map[key]string{}
	for p := range changes {
		if st, ok := stat(p); ok {
			at[p] = st
			// A file that was made there is a new one, also when nothing but the
			// inode number says which it is.
			if !isNew(changes[p], st, start) {
				path[st.key] = p
			}
		}
	}
	// Every file is looked at by its path once more. One that was closed in
	// the meantime was not in the last look, and one that a program saves by
	// writing a new file over it has passed its path on.
	for k, s := range files {
		if s.present && s.links == 0 {
			// Deleted and still held: there is no path to look at.
			continue
		}
		if st, ok := statPath(s); ok && st.key == k {
			s.last, s.links = st.disk, st.links
		} else if p, ok := path[k]; ok {
			// It was renamed, as a log is when it is full, and is the same
			// file, with what is known of it.
			s.path, s.contained, s.unnamed, s.last, s.links = p, false, false, at[p].disk, at[p].links
		} else if !s.present {
			// Deleted, or moved where its path does not say: what it freed
			// or where it went is not known. One that is still open was
			// measured by the last look, wherever it is.
			delete(files, k)
		}
	}
	for path, c := range changes {
		if c.Deleted {
			r.Gone++
		}
		st, ok := at[path]
		if !ok || !(c.Made || c.Written || c.Moved) {
			continue
		}
		s, made := files[st.key], isNew(c, st, start)
		if s == nil {
			// An older file that was only moved or linked here did not grow.
			if !made && !c.Written && (st.born == 0 || st.born < start) {
				continue
			}
			// Otherwise it grew by at least what came after the first event,
			// and at most by all of it.
			s = &seen{path: path, first: st.disk, last: st.disk, born: st.born, links: st.links, made: made}
			if c.Measured {
				s.first = c.First
			}
			files[st.key] = s
		}
		// A rename or a link writes nothing. For a file that grew and that nobody is
		// known to have written, as one that was made under another name, it was most
		// likely the same program.
		if s.event = s.event || made || c.Written; c.PID > 0 && (made || c.Written || len(s.writers) == 0 && s.grew(start) != ledger.Exactly(0)) {
			s.add(Proc{c.PID, c.Name}, true)
			if made || c.Written {
				s.wrote = append(s.wrote, c.PID)
			}
		}
	}
	for _, s := range files {
		f := File{Path: s.path, Contained: s.contained, New: s.made || (s.born != 0 && s.born >= start), Deleted: s.links == 0, Grew: s.grew(start), Disk: s.last, By: s.writing()}
		if f.Deleted && s.present {
			held := f
			held.By = s.holders()
			r.Held = append(r.Held, held)
		}
		// Open and not written to says nothing.
		if f.Grew != ledger.Exactly(0) {
			r.Files = append(r.Files, f)
		}
	}
	slices.SortFunc(r.Files, func(a, b File) int {
		lowA, _ := a.Grew.Min()
		lowB, _ := b.Grew.Min()
		highA, _ := a.Grew.Max()
		highB, _ := b.Grew.Max()
		return cmp.Or(cmp.Compare(lowB, lowA), cmp.Compare(highB, highA), cmp.Compare(a.Path, b.Path))
	})
	slices.SortFunc(r.Held, func(a, b File) int { return cmp.Or(cmp.Compare(b.Disk, a.Disk), cmp.Compare(a.Path, b.Path)) })
}

// upper is a file of an overlay filesystem in its upper folder.
type upper struct {
	path string
	key  key
}

// inUpper finds a file of an overlay filesystem in its upper folder. The path is
// empty for a file of the disk itself, and for one that the upper folder does not
// have, which was only read.
func inUpper(disk mounts.Disk, op procs.Open) upper {
	o, ok := disk.Overlay(op.Mount)
	if !ok {
		return upper{}
	}
	var rel string
	switch {
	// Docker's containers have the overlay as their root.
	case op.Contained:
		rel = op.Path
	case strings.HasPrefix(op.Path, o.Merged+"/"):
		rel = strings.TrimPrefix(op.Path, o.Merged)
	default:
		return upper{}
	}
	f, ok := stat(o.Upper + rel)
	if !ok {
		return upper{}
	}
	return upper{o.Upper + rel, f.key}
}

// statPath looks a file up by the path its program sees, or the one in the upper
// folder of its overlay.
func statPath(s *seen) (found, bool) {
	if s.upper != "" {
		return stat(s.upper)
	}
	if s.placed {
		return stat(s.path)
	}
	// From outside, the files that a program sees on mounts of its own are below
	// its root in /proc, while one of those that had it open is still there.
	for _, p := range append(slices.Clone(s.writers), s.readers...) {
		if f, ok := stat(filepath.Join("/proc", strconv.Itoa(p.PID), "root", s.path)); ok {
			return f, true
		}
	}
	return found{}, false
}
