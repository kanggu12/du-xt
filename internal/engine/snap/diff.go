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

// Diff compares two scans, the earlier first. It returns the folders that differ
// in a size or are in only one of them, sorted as Compare sorts them. Only those
// are held in memory, so two large scans that differ little take little.
func Diff(before, after Source) ([]Change, error) {
	var changes []Change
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
			}
			a, okA = before.Next()
			b, okB = after.Next()
		case order < 0:
			if known(a.ID) {
				gone[a.ID] = len(changes)
			}
			changes = append(changes, Change{Path: bytes.Clone(a.Path), Before: a.Sizes, Was: true})
			a, okA = before.Next()
		default:
			if known(b.ID) {
				made[b.ID] = len(changes)
			}
			changes = append(changes, Change{Path: bytes.Clone(b.Path), After: b.Sizes, Is: true})
			b, okB = after.Next()
		}
	}
	if err := before.Err(); err != nil {
		return nil, err
	}
	if err := after.Err(); err != nil {
		return nil, err
	}
	return moves(changes, gone, made), nil
}

// known reports whether an identity can tell a folder across scans. Without the
// time it was made, an inode number can have been given to a new folder after the
// old one was deleted.
func known(id tree.Identity) bool { return id.Ino != 0 && id.Born != 0 }

// moves joins each folder that is gone with the new one that has its identity:
// it moved. The new one stays in the list, and tells where it was.
func moves(changes []Change, gone, made map[tree.Identity]int) []Change {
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
