package report

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// barWidth is the width of the bar that shows a folder's share.
const barWidth = 16

// Table writes what is in a folder for people: the folder itself first, then what
// is directly in it, the largest first.
type Table struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many entries to show.
	// 0 is no limit.
	Width, Rows int
}

// cell is one entry as text.
type cell struct{ disk, apparent, freed, inodes, bar, name string }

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

	// A column for what removing a folder frees only says something when that is
	// not its size.
	freed := top.Freed != top.Disk
	for _, id := range shown {
		s := tr.Sizes(id)
		freed = freed || s.Freed != s.Disk
	}
	whole := least(top.Disk)
	cells := []cell{
		{i18n.T("col.disk"), i18n.T("col.apparent"), i18n.T("col.freed"), i18n.T("col.inodes"), "", i18n.T("col.name")},
		entry(top, "", visible.Text(r.Path)),
	}
	for _, id := range shown {
		name := visible.Text(string(tr.Name(id)))
		if !tr.IsFile(id) {
			name += "/"
		}
		s := tr.Sizes(id)
		cells = append(cells, entry(s, bar(least(s.Disk), whole), name))
	}
	t.write(cells, freed)
	if rest := ids[len(shown):]; len(rest) > 0 {
		// Added up from the entries: two that share a file are counted as they
		// are shown.
		var sum ledger.Bytes
		for _, id := range rest {
			sum = sum.Plus(tr.Sizes(id).Disk)
		}
		fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest))), Size(sum)))
	}
	leastNotes(t.W, r)
}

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

// entry is the cells of one folder or file.
func entry(s tree.Sizes, bar, name string) cell {
	inodes := Count(least(s.Inodes))
	if _, exact := s.Inodes.Exact(); !exact {
		inodes = "≥" + inodes
	}
	return cell{Size(s.Disk), Size(s.Apparent), Size(s.Freed), inodes, bar, name}
}

// write lines the cells up and cuts names that do not fit.
func (t Table) write(cells []cell, freed bool) {
	columns := []func(cell) string{
		func(c cell) string { return c.disk },
		func(c cell) string { return c.apparent },
		func(c cell) string { return c.freed },
		func(c cell) string { return c.inodes },
	}
	if !freed {
		columns = slices.Delete(columns, 2, 3)
	}
	widths := make([]int, len(columns))
	for i, text := range columns {
		for _, c := range cells {
			widths[i] = max(widths[i], ansi.StringWidth(text(c)))
		}
	}
	for _, c := range cells {
		var b strings.Builder
		for i, text := range columns {
			s := text(c)
			// Numbers end in line. A Korean letter takes two columns, which
			// Printf does not know.
			b.WriteString(strings.Repeat(" ", widths[i]-ansi.StringWidth(s)) + s + "  ")
		}
		b.WriteString(c.bar + strings.Repeat(" ", barWidth+5-ansi.StringWidth(c.bar)) + "  ")
		line := b.String() + c.name
		if t.Width > 0 {
			line = ansi.Truncate(line, t.Width, "…")
		}
		fmt.Fprintln(t.W, line)
	}
}

// bar shows part of whole as a bar and a percentage.
func bar(part, whole int64) string {
	if whole <= 0 {
		return ""
	}
	share := float64(part) / float64(whole)
	full := min(int(share*barWidth+0.5), barWidth)
	return strings.Repeat("█", full) + strings.Repeat("░", barWidth-full) + fmt.Sprintf("%4.0f%%", share*100)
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
