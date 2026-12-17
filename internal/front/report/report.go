// Package report writes measured folders: as a table for people, as du writes
// them, and as JSON, CSV and Prometheus metrics.
package report

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
)

// NoLimit is the depth that shows everything.
const NoLimit = math.MaxInt

// Choice says which folders to write, for every format except the table.
type Choice struct {
	// Depth is how far below the top to go: 0 for the top alone.
	Depth int
	// Show leaves a folder out when it returns false. nil shows all.
	Show func(tree.Sizes) bool
}

// row is one folder to write.
type row struct {
	id tree.ID
	// path is from the top, and empty for the top itself.
	path  string
	file  bool
	sizes tree.Sizes
}

// each calls write for every folder chosen, ordered by name. A folder comes before
// what is in it, or after it with last set, as in du.
func (c Choice) each(t *tree.Tree, last bool, write func(row)) {
	var visit func(id tree.ID, path string, depth int)
	visit = func(id tree.ID, path string, depth int) {
		one := func() {
			if s := t.Sizes(id); c.Show == nil || c.Show(s) {
				write(row{id, path, t.IsFile(id), s})
			}
		}
		if !last {
			one()
		}
		if depth < c.Depth {
			for _, child := range byName(t, id) {
				name := string(t.Name(child))
				if path != "" {
					name = path + "/" + name
				}
				visit(child, name, depth+1)
			}
		}
		if last {
			one()
		}
	}
	visit(tree.Top, "", 0)
}

// byName lists what is in a folder. The scan finds it in any order, and the output
// of two runs has to be the same.
func byName(t *tree.Tree, id tree.ID) []tree.ID {
	first, n := t.Children(id)
	ids := make([]tree.ID, n)
	for i := range ids {
		ids[i] = first + tree.ID(i)
	}
	slices.SortFunc(ids, func(a, b tree.ID) int { return bytes.Compare(t.Name(a), t.Name(b)) })
	return ids
}

// Tape is what of the length of a folder has no space on the disk. On a filesystem that keeps
// files on tape as well, that is what is on tape only: such a file keeps a stub of no
// blocks on the disk. Elsewhere it is the holes of sparse files. It is added up for the
// folder as a whole, so small files that take more space than their length make it less.
func Tape(s tree.Sizes) ledger.Bytes { return s.Apparent.Minus(s.Disk).NotBelow(0) }

// Complete reports whether everything in the folder was measured.
func Complete(r *scan.Result) bool { return Why(r) == 0 }

// Why is everything that keeps the sizes of the folder from being exact.
func Why(r *scan.Result) ledger.Reason {
	s := r.Tree.Sizes(tree.Top)
	return s.Disk.Why() | s.Apparent.Why() | s.Freed.Why() | s.Inodes.Why()
}

// least is the size as a single number, for the formats that have room for one:
// what was measured, when part of the folder could not be.
func least(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}

// text is a name as UTF-8, with U+FFFD for what is not. JSON and CSV carry the
// real bytes next to it.
func text(name string) string { return strings.ToValidUTF8(name, "�") }

// valid reports whether a name is UTF-8 and needs nothing next to it.
func valid(name string) bool { return utf8.ValidString(name) }
