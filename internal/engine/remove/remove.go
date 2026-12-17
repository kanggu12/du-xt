// Package remove deletes folders and files in two steps, as a database does with a change.
// Look measures afresh what was asked for, finds out what has to stay, and touches nothing.
// Plan.Delete then deletes exactly that, and there is no other way to it.
package remove

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/machine/procs"
)

// Kind is what an Item is.
type Kind int

const (
	// Folder is deleted with everything in it.
	Folder Kind = iota
	// File is deleted by this name. One that has others keeps its space.
	File
	// Link is a symbolic link. What it leads to stays.
	Link
)

// Item is one folder or file that was asked for.
type Item struct {
	// Given is the path as it was given, and Path the one from the root and without links,
	// for one that is there.
	Given, Path string
	Kind        Kind
	// Sizes are measured for this deletion. Of a Link they are its own.
	Sizes tree.Sizes
	// Written is when anything in it was last written to.
	Written time.Time
	// Unread is how many folders in it could not be read, or not whole. They stay, as far as
	// they have something in them.
	Unread int
	// Fixed is how many files and folders in it this user cannot delete, and FixedAt where the
	// first of them is, or the folder that has it. They stay, and the folders they are in.
	Fixed   int
	FixedAt string
	// Programs have files in it open, or run from it, the most first. With ErrInUse they are
	// those that have it mounted.
	Programs []Program
	// Err is why it stays, and Where the place that is the reason, if that is in it. Err is
	// nil for one that will be deleted.
	Err   error
	Where string
	// In is the other one of the plan that it is in, and is deleted with. It is empty for
	// all others.
	In string

	target *files.Target
	place  mounts.Place
	linked []tree.Linked
	disk   *Disk
}

// Goes reports whether Delete deletes it by itself.
func (i *Item) Goes() bool { return i.Err == nil && i.In == "" }

// Part reports whether something in it is known to stay when it is deleted.
func (i *Item) Part() bool { return i.Goes() && i.Unread+i.Fixed > 0 }

// Disk is a filesystem that something is deleted from.
type Disk struct {
	mounts.Disk
	// Before is how full it is, and After how full it was when the deletion ended.
	Before, After mounts.Usage
	// Freed is what comes back, all that goes taken together: a file with two names in two
	// folders gives its space back when both go.
	Freed ledger.Bytes
	// part is set when something in what goes is known to stay.
	part bool
}

// Back is what comes back on the disk, as far as that is known. most is set when it can be less:
// something in a folder stays, or files share their space with a copy or a snapshot.
func (d *Disk) Back() (size ledger.Bytes, most bool) {
	if d.part {
		// What was not read stays, and does not come back.
		n, _ := d.Freed.Min()
		return ledger.Exactly(max(n, 0)), n > 0
	}
	n, exact := d.Freed.Exact()
	return d.Freed, exact && n > 0 && d.Shares()
}

// Plan is what will be deleted.
type Plan struct {
	// Items are in the order they were asked for.
	Items []*Item
	Disks []*Disk
	// Unseen is how many programs could not be asked for their open files: those of other
	// users.
	Unseen int
	// At is when it was measured.
	At time.Time

	// gone are the files in it that were deleted before, and are held open.
	gone map[openFile]bool
}

// Options say how to look.
type Options struct {
	// Top is a folder that all paths are in, as that of the screen. Below it no link is
	// followed then: a folder on the way to a path can have been replaced by one since the path
	// was found.
	Top string
	// Readers is how many folders are read at once, or 0 for as many as a scan takes.
	Readers int
}

// Look measures what was asked for. The error is for a system that does not tell what is
// mounted, or a ctx that ended: there is no plan then. What cannot be deleted is in the plan,
// with the reason. Close the plan at the end.
func Look(ctx context.Context, paths []string, o Options, p *scan.Progress) (*Plan, error) {
	plan := &Plan{At: time.Now()}
	needed := needed()
	// Each keeps a folder open until the end, and the scans need some as well.
	room := files.Room()
	for _, path := range paths {
		it := &Item{Given: path, Path: path, Err: syscall.EMFILE}
		if room > 0 {
			it = aim(path, o.Top, needed)
		}
		if it.target != nil {
			room--
		}
		plan.Items = append(plan.Items, it)
		if ctx.Err() != nil {
			plan.Close()
			return nil, ctx.Err()
		}
	}
	// After the paths were opened: some filesystems are mounted when somebody goes there.
	table, err := mounted()
	if err != nil {
		plan.Close()
		return nil, err
	}
	apart := others()
	for _, it := range plan.Items {
		if it.Err != nil {
			continue
		}
		var ok bool
		if it.place, ok = mounts.PlaceOf(table, it.target.Mount(), it.Path); !ok {
			it.Err = ErrUnlisted
		}
	}
	// What is above comes first, so that it is known whether it goes when one in it is
	// looked at. That is by their places, as a bind mount gives a folder two paths.
	order := slices.Clone(plan.Items)
	slices.SortStableFunc(order, func(a, b *Item) int { return cmp.Compare(len(a.place.Inside), len(b.place.Inside)) })
	going := map[uint64]map[string]bool{}
	at := map[mounts.Place]string{}
	disks := map[string]*Disk{}
	for _, it := range order {
		if it.Err != nil {
			continue
		}
		if over := within(it.place.Inside, going[it.place.FS]); over != "" {
			it.In = at[mounts.Place{FS: it.place.FS, Inside: over}]
			// It goes with that one. Held here, it would be in use by this program, and
			// its space would come back only after the deletion.
			it.close()
			continue
		}
		if it.measure(ctx, table, apart, needed, o, p); ctx.Err() != nil {
			plan.Close()
			return nil, ctx.Err()
		}
		if it.Err == nil {
			it.disk, it.Err = plan.diskOf(filepath.Dir(it.Path), disks)
		}
		if it.Err == nil {
			if going[it.place.FS] == nil {
				going[it.place.FS] = map[string]bool{}
			}
			going[it.place.FS][it.place.Inside], at[it.place] = true, it.Path
		}
	}
	plan.sum()
	plan.programs()
	return plan, nil
}

// aim finds one that was asked for.
func aim(path, top string, needed map[tree.File]error) *Item {
	it := &Item{Given: path, Path: path}
	// The root has no name at all.
	if path != "" && strings.Trim(path, "/") == "" {
		it.Err = ErrSystem
		return it
	}
	dir, name := split(path)
	names := []string{name}
	if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(top, "/")+"/"); ok && top != "" && rest != "" {
		dir, names = top, strings.Split(rest, "/")
	}
	if it.target, it.Err = files.Aim(dir, names); it.Err != nil {
		// Not even root should delete it, and so this is no matter of rights.
		var closed *fs.PathError
		if errors.As(it.Err, &closed) && closed.Op == "write" {
			if f, ok := scan.Identify(path, scan.Options{}); ok && needed[f] != nil {
				it.Err = needed[f]
			}
		}
		return it
	}
	e := it.target.Entry
	it.Path = it.target.Path()
	switch {
	case e.Folder:
		it.Kind = Folder
	case e.Link:
		it.Kind = Link
	default:
		it.Kind = File
	}
	// The folder that has it was deleted, or its path is too long to be told.
	if !filepath.IsAbs(it.Path) {
		it.Path, it.Err = path, files.ErrMoved
		return it
	}
	if it.Err = needed[e.File()]; it.Err == nil {
		// The list shows the path, and the path has to be that of what goes.
		it.Err = it.target.Seen()
	}
	return it
}

// split takes the last name off a path. The folder is as it was given, so that a link on the
// way is followed as everywhere. The name is empty for the root.
func split(path string) (dir, name string) {
	path = strings.TrimRight(path, "/")
	i := strings.LastIndexByte(path, '/')
	switch {
	case i < 0:
		return ".", path
	case i == 0:
		return "/", path[1:]
	}
	return path[:i], path[i+1:]
}

// within returns the one of some paths that a path is in, or is.
func within(path string, others map[string]bool) string {
	for len(others) > 0 {
		if others[path] {
			return path
		}
		if path == "/" || path == "." {
			break
		}
		path = filepath.Dir(path)
	}
	return ""
}

// seen is whether a mount shows it somewhere else, or one in it, or a program with mounts of its
// own has it or one in it at a place of its own, or mounted something on one. What is deleted
// here is gone there, and a mount on a folder that is deleted is gone for that program.
func (it *Item) seen(table []mounts.Mount, apart []procs.Apart) *SeenError {
	if points := mounts.Shown(table, it.target.Mount(), it.Path); len(points) > 0 {
		return &SeenError{Err: ErrShown, Where: points[0]}
	}
	// A program with a copy of this program's mounts has those that are on a folder in it here
	// as well: the same folder of a filesystem on the same folder. This program does not
	// delete through them, and tells them as its own.
	type copied struct {
		fs   uint64
		root string
		on   mounts.Place
	}
	own := map[copied]bool{}
	for _, m := range table {
		if on, ok := mounts.On(table, m); ok {
			own[copied{m.FS, m.Root, on}] = true
		}
	}
	var seen *SeenError
	for _, other := range apart {
		uses := func(m mounts.Mount) bool {
			on, ok := mounts.On(other.Mounts, m)
			return it.place.ShownBy(m) || ok && it.place.Holds(on) && !own[copied{m.FS, m.Root, on}]
		}
		if i := slices.IndexFunc(other.Mounts, uses); i >= 0 {
			// The place of the first one, and all the programs.
			if seen == nil {
				seen = &SeenError{Err: ErrInUse, Where: other.Mounts[i].Point}
			}
			seen.Programs = append(seen.Programs, Program{PID: other.PID, Name: procs.Name(other.PID)})
		}
	}
	return seen
}

// measure finds out what is in it, and whether it can go as a whole.
func (it *Item) measure(ctx context.Context, table []mounts.Mount, apart []procs.Apart, needed map[tree.File]error, o Options, p *scan.Progress) {
	e := it.target.Entry
	if seen := it.seen(table, apart); seen != nil {
		it.Err, it.Where, it.Programs = seen.Err, seen.Where, seen.Programs
		return
	}
	if it.Kind != Folder {
		p.Inodes.Add(1)
		it.Sizes = tree.Sizes{Disk: ledger.Exactly(max(e.Disk, 0)), Apparent: ledger.Exactly(max(e.Length, 0)), Freed: ledger.Exactly(max(e.Disk, 0)), Inodes: ledger.Exactly(1)}
		if e.Links > 1 {
			it.Sizes.Freed = ledger.Exactly(0)
			it.linked = []tree.Linked{{File: e.File(), Disk: max(e.Disk, 0), Length: max(e.Length, 0), Names: 1, Links: e.Links}}
		}
		it.Written = moment(e.Written)
		return
	}
	// Before it is read: what is mounted can be a server far away.
	if points := mounts.Below(table, it.Path); len(points) > 0 {
		it.Err, it.Where = files.ErrMounted, points[0]
		return
	}
	// Everything counts, whatever the screen or a command leaves out.
	r, err := scan.Run(ctx, it.Path, scan.Options{Options: files.Options{OneFilesystem: true, Times: true, Rights: true}, Readers: o.Readers, Linked: true, Others: met(needed)}, p)
	switch {
	case err != nil:
		it.Err = err
		return
	// The path leads to another one by now.
	case r.File != e.File():
		it.Err = files.ErrAnother
		return
	}
	for _, at := range r.Problems {
		// The folder itself: nothing in it would go, and so it would not either.
		if at.Path == it.Path && at.Names == 0 {
			it.Err = at.Err
			return
		}
	}
	// A subvolume is in no table of mounts.
	if len(r.Elsewhere) > 0 {
		it.Err, it.Where = files.ErrMounted, r.ElsewhereAt
		return
	}
	// The table of mounts told of those that are shown elsewhere. This is by what they are,
	// whatever the table says.
	if len(r.Met) > 0 {
		it.Err = needed[r.Met[0]]
		return
	}
	it.Fixed, it.FixedAt = r.Fixed, r.FixedAt
	it.Sizes, it.linked, it.Written = r.Tree.Sizes(tree.Top), r.Tree.Linked(), moment(r.Tree.Newest())
	it.Unread = r.More
	for _, at := range r.Problems {
		// One whose size cannot be can be deleted all the same.
		if !errors.Is(at.Err, files.ErrImpossible) {
			it.Unread++
		}
	}
}

// met are the folders a scan has to look out for.
func met(needed map[tree.File]error) map[tree.File]bool {
	others := make(map[tree.File]bool, len(needed))
	for f := range needed {
		others[f] = true
	}
	return others
}

// moment is a time in nanoseconds since 1970, and the zero time for one that is not known.
func moment(n int64) time.Time {
	if n <= 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// diskOf finds the filesystem of a folder, once for each folder and for each disk.
func (p *Plan) diskOf(dir string, known map[string]*Disk) (*Disk, error) {
	if d := known[dir]; d != nil {
		return d, nil
	}
	found, err := mounts.Find(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range p.Disks {
		if d.FS == found.FS {
			known[dir] = d
			return d, nil
		}
	}
	d := &Disk{Disk: found}
	if d.Before, err = found.Usage(); err != nil {
		return nil, err
	}
	p.Disks = append(p.Disks, d)
	known[dir] = d
	return d, nil
}

// Drop takes an item out of the plan, with those that are in it: they were looked at as a
// part of it only. One that is in another takes that one out as well, as it would be deleted with
// it. What is taken out stays where it is, and is returned.
func (p *Plan) Drop(it *Item) (out []*Item) {
	over := it.Path
	if it.In != "" {
		over = it.In
	}
	p.Items = slices.DeleteFunc(p.Items, func(other *Item) bool {
		if other != it && (other.Err != nil || other.Path != over && other.In != over) {
			return false
		}
		other.close()
		out = append(out, other)
		return true
	})
	p.sum()
	return out
}

// MadeUp is a plan to look at, as of a computer that is not there. It has nothing that could
// be deleted.
func MadeUp(items []*Item, d mounts.Disk, before mounts.Usage, at time.Time) *Plan {
	p := &Plan{Items: items, Disks: []*Disk{{Disk: d, Before: before}}, At: at}
	for _, it := range items {
		it.close()
		it.disk = p.Disks[0]
	}
	p.sum()
	return p
}

// sum adds up what comes back on each disk.
func (p *Plan) sum() {
	for _, d := range p.Disks {
		d.Freed, d.part = ledger.Bytes{}, false
	}
	// names counts those that go of each file with several.
	names := map[tree.File]uint64{}
	for _, it := range p.Items {
		if !it.Goes() {
			continue
		}
		it.disk.Freed = it.disk.Freed.Plus(it.Sizes.Freed)
		it.disk.part = it.disk.part || it.Part()
		for _, l := range it.linked {
			// Alone in here with all of its names, it is in the sum already.
			if l.Names >= l.Links {
				continue
			}
			before := names[l.File]
			names[l.File] = before + l.Names
			if before < l.Links && before+l.Names >= l.Links {
				it.disk.Freed = it.disk.Freed.Plus(ledger.Exactly(l.Disk))
			}
		}
	}
}

// Going are the items that Delete deletes.
func (p *Plan) Going() (list []*Item) {
	for _, it := range p.Items {
		if it.Goes() {
			list = append(list, it)
		}
	}
	return list
}

// Staying are the items that cannot be deleted.
func (p *Plan) Staying() (list []*Item) {
	for _, it := range p.Items {
		if it.Err != nil {
			list = append(list, it)
		}
	}
	return list
}

// Back is what comes back on all disks, as Disk.Back has it of one.
func (p *Plan) Back() (sum ledger.Bytes, most bool) {
	for _, d := range p.Disks {
		size, less := d.Back()
		sum, most = sum.Plus(size), most || less
	}
	return sum, most
}

// Freed is what comes back on all disks, if all that goes did.
func (p *Plan) Freed() (sum ledger.Bytes) {
	for _, d := range p.Disks {
		sum = sum.Plus(d.Freed)
	}
	return sum
}

// Inodes is how many files and folders go.
func (p *Plan) Inodes() (sum ledger.Bytes) {
	for _, it := range p.Going() {
		sum = sum.Plus(it.Sizes.Inodes)
	}
	return sum
}

// Close lets go of what was looked at. Nothing can be deleted after it.
func (p *Plan) Close() {
	for _, it := range p.Items {
		it.close()
	}
}

// close lets go of what the item is about.
func (it *Item) close() {
	if it.target != nil {
		it.target.Close()
	}
	it.target = nil
}

// Progress is how far a deletion is.
type Progress struct {
	// Items and Disk count what is gone, and the space that it gave back.
	Items, Disk atomic.Int64
	where       atomic.Pointer[string]
}

// Where is the path of something that was deleted a moment ago.
func (p *Progress) Where() string {
	if w := p.where.Load(); w != nil {
		return *w
	}
	return ""
}

// Left is something that could not be deleted.
type Left struct {
	Path string
	Err  error
}

// Result is how a deletion went.
type Result struct {
	// Gone are the items of which nothing is left.
	Gone []*Item
	// Items and Disk are how many files and folders are gone, and the space they gave back.
	// What a program holds open is in it, and comes back later: see Held.
	Items, Disk int64
	// Left are the files and folders that could not be deleted, at most mostLeft of them, and
	// More counts the rest. A folder that stays as something in it does is not in it.
	Left []Left
	More int
	// Stopped is set when it was told to end before all was done.
	Stopped bool
	// Held are the deleted files that programs hold open, the largest first. Each takes its
	// space until the last of them closes it.
	Held []Held
	Took time.Duration
}

// Whole reports whether everything that was to be deleted is.
func (r *Result) Whole() bool { return len(r.Left) == 0 && !r.Stopped }

// mostLeft is how many of those that stay are told one by one.
const mostLeft = 10_000

// errClosed is for a plan that was closed or carried out before.
var errClosed = errors.New("the plan is closed")

// Delete deletes what the plan has, and closes it: nothing is deleted twice. Each item has to
// be the very folder or file that was looked at, or it stays. When ctx ends, what was deleted
// until then stays deleted.
func (p *Plan) Delete(ctx context.Context, now *Progress) *Result {
	defer p.Close()
	r := &Result{}
	start := time.Now()
	// Something can be mounted since it was looked at, as a container that started while the
	// list was read. A table that cannot be read now leaves all of them.
	table, err := mounted()
	apart := others()
	// What stays is held no more: one in a folder that goes would keep its space.
	for _, it := range p.Items {
		if !it.Goes() {
			it.close()
		}
	}
	for _, it := range p.Going() {
		if ctx.Err() != nil {
			break
		}
		at := it.Path
		left := func(path string, err error) {
			if len(r.Left) < mostLeft {
				r.Left = append(r.Left, Left{scan.Join(at, path), err})
			} else {
				r.More++
			}
		}
		if it.target == nil {
			left("", errClosed)
			continue
		}
		if err != nil {
			left("", err)
			continue
		}
		if seen := it.seen(table, apart); seen != nil {
			left("", seen)
			continue
		}
		whole := it.target.Delete(ctx, files.Watcher{
			Gone: func(path func() string, disk int64) {
				// Made for a few of them: it is only to look at.
				if n := now.Items.Add(1); n%100 == 1 {
					s := scan.Join(at, path())
					now.where.Store(&s)
				}
				now.Disk.Add(disk)
			},
			Left: left,
		})
		if whole {
			r.Gone = append(r.Gone, it)
		}
	}
	r.Items, r.Disk = now.Items.Load(), now.Disk.Load()
	r.Stopped = ctx.Err() != nil && len(r.Gone) < len(p.Going())
	r.Took = time.Since(start)
	for _, d := range p.Disks {
		// What it was before is better than nothing, when the disk does not answer.
		if u, err := d.Usage(); err == nil {
			d.After = u
		} else {
			d.After = d.Before
		}
	}
	r.Held = p.held()
	return r
}
