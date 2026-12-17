package report

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// Table writes what is in a folder for people: the folder itself first, then what
// is directly in it, the largest first.
type Table struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many entries to show.
	// 0 is no limit.
	Width, Rows int
}

// entryColumns are the columns of a folder or a file: its space, its length, what
// removing it frees, how many files it is, and its share as a bar and a number. The
// bar goes first where there is no room, and the number says the same.
func entryColumns() []column {
	return []column{{true, 0}, {true, 3}, {true, 4}, {true, 2}, {false, 1}, {true, 5}}
}

// freedColumn is the place of what removing a folder frees among them.
const freedColumn = 2

// Add writes the table of one folder.
func (t Table) Add(r *scan.Result) {
	tr := r.Tree
	top := tr.Sizes(tree.Top)
	first, n := tr.Children(tree.Top)
	ids := make([]tree.ID, n)
	for i := range ids {
		ids[i] = first + tree.ID(i)
	}
	slices.SortFunc(ids, func(a, b tree.ID) int {
		return cmp.Or(
			cmp.Compare(least(tr.Sizes(b).Disk), least(tr.Sizes(a).Disk)),
			slices.Compare(tr.Name(a), tr.Name(b)),
		)
	})
	shown := ids
	// A single entry is not worth a line that says it was left out.
	if t.Rows > 0 && len(ids) > t.Rows+1 {
		shown = ids[:t.Rows]
	}

	whole := least(top.Disk)
	sizes := []tree.Sizes{top}
	lines := []line{
		{[]string{i18n.T("col.disk"), i18n.T("col.apparent"), i18n.T("col.freed"), i18n.T("col.inodes"), "", ""}, i18n.T("col.name"), ""},
		entry(top, 0, 0, visible.Text(r.Path)),
	}
	// A column for what removing a folder frees only says something when that
	// is another number than its size, as people see it.
	freed := Size(top.Freed) != Size(top.Disk)
	for _, id := range shown {
		name := visible.Text(string(tr.Name(id)))
		if !tr.IsFile(id) {
			name += "/"
		}
		s := tr.Sizes(id)
		freed = freed || Size(s.Freed) != Size(s.Disk)
		lines = append(lines, entry(s, least(s.Disk), whole, name))
		sizes = append(sizes, s)
	}
	columns := entryColumns()
	if !freed {
		columns = without(freedColumn, columns, lines)
	}
	if r.Tape {
		columns = withTape(columns, lines, sizes)
	}
	lay(t.W, t.Width, columns, lines)
	if rest := ids[len(shown):]; len(rest)+r.Dropped > 0 {
		// Added up from the entries: two that share a file are counted as they
		// are shown. The files that the scan did not keep are what is left of the
		// folder besides them.
		var sum ledger.Bytes
		for _, id := range rest {
			sum = sum.Plus(tr.Sizes(id).Disk)
		}
		if r.Dropped > 0 {
			sum = sum.Plus(tr.Files(tree.Top).Disk.Minus(tr.Own()))
		}
		fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest)+r.Dropped)), Size(sum)))
	}
	if length := least(top.Apparent); r.Tape && length > 0 {
		tape := Tape(top)
		_, percent := share(least(tape), length)
		fmt.Fprintln(t.W, i18n.T("table.tape", Size(tape), percent))
	}
	leastNotes(t.W, r)
}

// withTape puts a column behind the length with what of it is on tape only. It stays in a
// narrow terminal after all others but the space, as it is what such a disk is about.
func withTape(columns []column, lines []line, sizes []tree.Sizes) []column {
	lines[0].cells = slices.Insert(lines[0].cells, tapeColumn, i18n.T("col.tape"))
	for i, s := range sizes {
		lines[i+1].cells = slices.Insert(lines[i+1].cells, tapeColumn, Size(Tape(s)))
	}
	return slices.Insert(columns, tapeColumn, column{true, 6})
}

// tapeColumn is the place of that column: behind the space and the length.
const tapeColumn = 2

// leastNotes explains the ≥ in a table, with a line for each thing it can mean there.
func leastNotes(w io.Writer, r *scan.Result) {
	why := Why(r)
	if why&ledger.Unread != 0 {
		fmt.Fprintln(w, i18n.T("table.at-least"))
	}
	if why&ledger.Impossible != 0 {
		fmt.Fprintln(w, i18n.T("table.impossible"))
	}
	if why&ledger.TooLarge != 0 {
		fmt.Fprintln(w, i18n.T("table.too-large"))
	}
}

// entry is the line of one folder or file. part of whole is its share.
func entry(s tree.Sizes, part, whole int64, name string) line {
	inodes := Count(least(s.Inodes))
	if _, exact := s.Inodes.Exact(); !exact {
		inodes = "≥" + inodes
	}
	bar, percent := share(part, whole)
	return line{[]string{Size(s.Disk), Size(s.Apparent), Size(s.Freed), inodes, bar, percent}, name, ""}
}

// Size writes a size for people, with "≥" in front when it is only the least the
// size can be.
func Size(b ledger.Bytes) string {
	if _, exact := b.Exact(); !exact {
		return "≥" + units.Show(least(b))
	}
	return units.Show(least(b))
}

// Count writes a number with a comma after each three digits.
func Count(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
