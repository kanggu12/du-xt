package snap

import (
	"bytes"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Change is a folder that differs between two scans.
type Change struct {
	// Path is where the folder is in the later scan, or in the earlier one
	// when it is gone.
	Path []byte
	// Before and After are its sizes in the two scans. Was and Is say whether
	// it was in each: a folder that is in only one has zero sizes in the
	// other.
	Before, After tree.Sizes
	Was, Is       bool
	// From is where a folder that moved was in the earlier scan, or nil.
	From []byte
}

// Grew is how much the folder's space on disk changed.
func (c Change) Grew() ledger.Bytes { return c.After.Disk.Minus(c.Before.Disk) }

// Measured is the change between what the two scans measured: the number to show
// and to sort by. Where a scan did not read a part, the true change is another,
// and can have no lowest value at all. Grew has the range it is in.
func (c Change) Measured() int64 {
	// A size always has a lowest value, which is what was measured.
	before, _ := c.Before.Disk.Min()
	after, _ := c.After.Disk.Min()
	return after - before
}

// trail is the folders on the way to the last one taken from a scan. It says of a
// folder that the scan does not have whether the scan would have seen it.
type trail struct {
	path []byte
	way  []step
}

// step is one folder on a trail: the length of its path, and for a folder that was
// not read whole, what is known of that. The other reasons for an open size do not
// matter here: everything in the folder was read.
type step struct {
	n    int
	open *open
}

// open is a folder whose size is only at least what was measured. That is said of
// every folder above the one that was not read. below is set once a folder in it
// is open too: this one was read then, as its folders are known.
type open struct{ below bool }

// within reports whether path is in the folder of a step, or is that folder.
func (t *trail) within(s step, path []byte) bool {
	if !bytes.HasPrefix(path, t.path[:s.n]) {
		return false
	}
	// "a" holds "a/b", and not "a-b". Everything is in the top, which is "".
	return s.n == 0 || len(path) == s.n || path[s.n] == '/'
}

// take moves the trail to the next folder of its scan.
func (t *trail) take(f Folder) {
	for len(t.way) > 0 && !t.within(t.way[len(t.way)-1], f.Path) {
		t.way = t.way[:len(t.way)-1]
	}
	s := step{n: len(f.Path)}
	if f.Disk.Why()&ledger.Unread != 0 {
		s.open = &open{}
		if n := len(t.way); n > 0 && t.way[n-1].open != nil {
			t.way[n-1].open.below = true
		}
	}
	t.way = append(t.way, s)
	t.path = append(t.path[:0], f.Path...)
}

// above is the nearest folder above path that the scan has, when that folder was
// not read whole, and nil otherwise. Both scans come in the same order, so it is
// on the trail.
func (t *trail) above(path []byte) *open {
	for i := len(t.way) - 1; i >= 0; i-- {
		if t.within(t.way[i], path) {
			return t.way[i].open
		}
	}
	return nil
}

// Diff compares two scans, the earlier first. It returns the folders that differ
// in a size or are in only one of them, sorted as Compare sorts them. Only those
// are held in memory, so two large scans that differ little take little.
//
// A folder in only one scan was made or deleted in between, unless the other scan
// did not read the folder it is in. Nothing is known of it then, and it is left
// out: the folder above it says that a part was not read.
func Diff(before, after Source) ([]Change, error) {
	var changes []Change
	// unread has, for each change, the folder that the other scan did not read,
	// if that is why it has no such folder. It is sure only at the end: what is
	// in that folder comes after it.
	var unread []*open
	var was, is trail
	// gone and made are the places in changes of the folders in only one of
	// the scans whose identity is known, to find those that moved.
	gone, made := map[tree.Identity]int{}, map[tree.Identity]int{}
	a, okA := before.Next()
	b, okB := after.Next()
	for okA || okB {
		order := 0
		switch {
		case !okA:
			order = 1
		case !okB:
			order = -1
		default:
			order = Compare(a.Path, b.Path)
		}
		switch {
		case order == 0:
			if a.Sizes != b.Sizes {
				changes = append(changes, Change{Path: bytes.Clone(b.Path), Before: a.Sizes, After: b.Sizes, Was: true, Is: true})
				unread = append(unread, nil)
			}
			was.take(a)
			is.take(b)
			a, okA = before.Next()
			b, okB = after.Next()
		case order < 0:
			if known(a.ID) {
				gone[a.ID] = len(changes)
			}
			changes = append(changes, Change{Path: bytes.Clone(a.Path), Before: a.Sizes, Was: true})
			unread = append(unread, is.above(a.Path))
			was.take(a)
			a, okA = before.Next()
		default:
			if known(b.ID) {
				made[b.ID] = len(changes)
			}
			changes = append(changes, Change{Path: bytes.Clone(b.Path), After: b.Sizes, Is: true})
			unread = append(unread, was.above(b.Path))
			is.take(b)
			b, okB = after.Next()
		}
	}
	if err := before.Err(); err != nil {
		return nil, err
	}
	if err := after.Err(); err != nil {
		return nil, err
	}
	return moves(changes, unread, gone, made), nil
}

// known reports whether an identity can tell a folder across scans. Without the
// time it was made, an inode number can have been given to a new folder after the
// old one was deleted.
func known(id tree.Identity) bool { return id.Ino != 0 && id.Born != 0 }

// moves joins each folder that is gone with the new one that has its identity:
// it moved. The new one stays in the list, and tells where it was. A folder that
// one scan did not reach is known by its identity too, and otherwise leaves the
// list here.
func moves(changes []Change, unread []*open, gone, made map[tree.Identity]int) []Change {
	drop := map[int]bool{}
	for id, i := range made {
		j, ok := gone[id]
		if !ok {
			continue
		}
		c, old := &changes[i], changes[j]
		c.From, c.Before, c.Was = old.Path, old.Before, true
		drop[j] = true
	}
	for i, o := range unread {
		if o != nil && !o.below && changes[i].From == nil {
			drop[i] = true
		}
	}
	// What is in a folder that moved went along with it. Only where it changed on
	// the way is it a change of its own.
	from := map[string][]byte{}
	for i, c := range changes {
		if c.From == nil || drop[i] {
			continue
		}
		from[string(c.Path)] = c.From
		in := bytes.LastIndexByte(c.Path, '/')
		if in < 0 || c.Before != c.After {
			continue
		}
		if old, ok := from[string(c.Path[:in])]; ok && bytes.Equal(c.From, append(bytes.Clone(old), c.Path[in:]...)) {
			drop[i] = true
		}
	}
	if len(drop) == 0 {
		return changes
	}
	kept := changes[:0]
	for i, c := range changes {
		if !drop[i] {
			kept = append(kept, c)
		}
	}
	return kept
}
