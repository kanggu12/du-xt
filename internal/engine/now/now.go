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
	// By are the programs that wrote to it, or when none is known, those that
	// hold it open.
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

// key says which file it is.
type key struct{ dev, ino uint64 }

// seen is what is known of one file.
type seen struct {
	path      string
	contained bool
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
	// upper is where a file written through an overlay filesystem is on the
	// disk itself, or "".
	upper string
	// writers wrote to it or hold it open for that, and readers only read.
	writers, readers []Proc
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

// by are the programs to name for it.
func (s *seen) by() []Proc {
	by := s.writers
	if len(by) == 0 {
		by = s.readers
	}
	by = slices.Clone(by)
	slices.SortFunc(by, func(a, b Proc) int { return cmp.Compare(a.PID, b.PID) })
	return by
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
		watch, r.NoEvents = fanwatch.Start(cmp.Or(disk.Mount, path))
	}
	files := map[key]*seen{}
	names := map[int]string{}
	// uppers are the files of overlay filesystems found in their upper
	// folders, by the key of the overlay. A file is looked up there once: one
	// deleted later is no longer there, and is still the same file.
	uppers := map[key]upper{}
	look := func(first bool) error {
		opens, refused, err := procs.Scan(disk.Holds)
		if err != nil {
			return err
		}
		r.Refused = max(r.Refused, refused)
		for _, s := range files {
			s.present = false
		}
		for _, op := range opens {
			k := key{op.Dev, op.Ino}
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
			s.path, s.contained, s.last, s.links, s.present = op.Path, op.Contained, op.Disk, op.Links, true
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
	r.add(files, changes, start.UnixNano())
	if r.After, err = disk.Usage(); err != nil {
		return nil, err
	}
	r.Took = time.Since(start)
	return r, nil
}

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

// add puts together what the looks and the events found.
func (r *Result) add(files map[key]*seen, changes map[string]*fanwatch.Change, start int64) {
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
		} else {
			// Deleted, or moved where its path does not say: what it freed
			// or where it went is not known.
			delete(files, k)
		}
	}
	for path, c := range changes {
		if c.Deleted {
			r.Gone++
		}
		st, ok := stat(path)
		if !ok || !(c.Made || c.Written || c.Moved) {
			continue
		}
		s := files[st.key]
		if s == nil {
			// An older file that was only moved here did not grow.
			if !c.Made && !c.Written && (st.born == 0 || st.born < start) {
				continue
			}
			// Otherwise it grew by at least what came after the first event,
			// and at most by all of it.
			s = &seen{path: path, first: st.disk, last: st.disk, born: st.born, links: st.links, made: c.Made}
			if c.Measured {
				s.first = c.First
			}
			files[st.key] = s
		}
		if c.PID > 0 {
			s.add(Proc{c.PID, c.Name}, true)
		}
	}
	for _, s := range files {
		f := File{Path: s.path, Contained: s.contained, New: s.made || (s.born != 0 && s.born >= start), Deleted: s.links == 0, Grew: s.grew(start), Disk: s.last, By: s.by()}
		if f.Deleted && s.present {
			r.Held = append(r.Held, f)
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
	o, ok := disk.Overlay(op.Dev)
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
	if !s.contained {
		return stat(s.path)
	}
	// From outside, a container's files are below the root of one of its
	// programs that is still there.
	for _, p := range append(slices.Clone(s.writers), s.readers...) {
		if f, ok := stat(filepath.Join("/proc", strconv.Itoa(p.PID), "root", s.path)); ok {
			return f, true
		}
	}
	return found{}, false
}
