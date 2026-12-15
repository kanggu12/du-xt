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

// step is one folder on a trail: the length of its path, and whether some of the names in
// it were not read.
type step struct {
	n      int
	unread bool
}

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
	t.way = append(t.way, step{len(f.Path), f.Unread})
	t.path = append(t.path[:0], f.Path...)
}

// unread reports whether the nearest folder above path that the scan has was not read
// whole. Both scans come in the same order, so that folder is on the trail.
func (t *trail) unread(path []byte) bool {
	for i := len(t.way) - 1; i >= 0; i-- {
		if t.within(t.way[i], path) {
			return t.way[i].unread
		}
	}
	return false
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
	// unsure are the changes that may be none: the other scan did not read the
	// folder that they are in.
	var unsure []bool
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
				unsure = append(unsure, false)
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
			unsure = append(unsure, is.unread(a.Path))
			was.take(a)
			a, okA = before.Next()
		default:
			if known(b.ID) {
				made[b.ID] = len(changes)
			}
			changes = append(changes, Change{Path: bytes.Clone(b.Path), After: b.Sizes, Is: true})
			unsure = append(unsure, was.unread(b.Path))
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
	return moves(changes, unsure, gone, made), nil
}

// known reports whether an identity can tell a folder across scans. Without the
// time it was made, an inode number can have been given to a new folder after the
// old one was deleted.
func known(id tree.Identity) bool { return id.Ino != 0 && id.Born != 0 }

// moves joins each folder that is gone with the new one that has its identity:
// it moved. The new one stays in the list, and tells where it was. A folder that
// one scan did not reach is known by its identity too, and otherwise leaves the
// list here.
func moves(changes []Change, unsure []bool, gone, made map[tree.Identity]int) []Change {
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
	for i, u := range unsure {
		if u && changes[i].From == nil {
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
