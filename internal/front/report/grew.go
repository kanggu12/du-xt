package report

import (
	"cmp"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// Period says which moment of a scan `duxt grew` is about.
type Period struct {
	// At is the place of the moment in the tree's Since, and Since the moment.
	At    int
	Since time.Time
	// Now is when the command started, which the moments are counted back from.
	Now time.Time
	// Timeline are the moments shown for the folder as a whole, the latest
	// first.
	Timeline []Moment
}

// Moment is one moment of the timeline.
type Moment struct {
	// At is its place in the tree's Since, and Back how long before Now it is.
	At   int
	Back time.Duration
}

// grew is a folder's growth since the moment asked about.
func (p Period) grew(t *tree.Tree, id tree.ID) tree.Growth { return t.Grew(id, p.At) }

// score orders folders by how much they can have grown.
func score(g tree.Growth) int64 { return least(g.New) + least(g.Written) }

// GrewTable writes what grew for people: the folder as a whole over several
// periods, then what in it grew in the one asked about, the most first.
type GrewTable struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many entries to show.
	// 0 is no limit.
	Width, Rows int
	Period      Period
}

// Add writes the table of one folder.
func (t GrewTable) Add(r *scan.Result) {
	tr, p := r.Tree, t.Period
	t.timeline(r)
	top := p.grew(tr, tree.Top)
	fmt.Fprintln(t.W)
	if score(top) == 0 {
		fmt.Fprintln(t.W, i18n.T("grew.nothing", visible.Text(r.Path), p.Since.Format("2006-01-02 15:04"), Ago(p.Now.Sub(p.Since))))
		t.notes(r, top)
		return
	}
	fmt.Fprintln(t.W, i18n.T("grew.since", p.Since.Format("2006-01-02 15:04"), Ago(p.Now.Sub(p.Since))))

	// What did not grow says nothing here.
	var ids []tree.ID
	first, n := tr.Children(tree.Top)
	for i := range n {
		if id := first + tree.ID(i); score(p.grew(tr, id)) > 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b tree.ID) int {
		ga, gb := p.grew(tr, a), p.grew(tr, b)
		return cmp.Or(
			cmp.Compare(least(gb.New), least(ga.New)),
			cmp.Compare(least(gb.Written), least(ga.Written)),
			slices.Compare(tr.Name(a), tr.Name(b)),
		)
	})
	shown := ids
	if t.Rows > 0 && len(ids) > t.Rows+1 {
		shown = ids[:t.Rows]
	}
	whole := least(top.New)
	if whole == 0 {
		whole = score(top)
	}
	cells := [][]string{
		{i18n.T("col.new"), i18n.T("col.written"), i18n.T("col.now"), "", i18n.T("col.name")},
		{Size(top.New), Size(top.Written), Size(tr.Sizes(tree.Top).Disk), "", visible.Text(r.Path)},
	}
	for _, id := range shown {
		end, name := t.deepest(tr, id)
		g := p.grew(tr, end)
		part := least(g.New)
		if least(top.New) == 0 {
			part = score(g)
		}
		cells = append(cells, []string{Size(g.New), Size(g.Written), Size(tr.Sizes(end).Disk), bar(part, whole), name})
	}
	columns(t.W, t.Width, cells, func(i int) bool { return i < 3 })
	if rest := ids[len(shown):]; len(rest) > 0 {
		var sum ledger.Bytes
		for _, id := range rest {
			sum = sum.Plus(p.grew(tr, id).New)
		}
		fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest))), Size(sum)))
	}
	t.notes(r, top)
}

// deepest follows a folder down while one folder in it holds nearly all of its
// growth, and returns that one with the path to it. A disk fills in one place,
// which is then a single line.
func (t GrewTable) deepest(tr *tree.Tree, id tree.ID) (end tree.ID, name string) {
	name = visible.Text(string(tr.Name(id)))
	for !tr.IsFile(id) {
		name += "/"
		all := score(t.Period.grew(tr, id))
		first, n := tr.Children(id)
		next, most := id, int64(0)
		for i := range n {
			if s := score(t.Period.grew(tr, first+tree.ID(i))); s > most {
				next, most = first+tree.ID(i), s
			}
		}
		// Nine tenths: a little more elsewhere does not hide where it is.
		if most == 0 || most < all-all/10 {
			break
		}
		id = next
		name += visible.Text(string(tr.Name(id)))
	}
	return id, name
}

// timeline writes the growth of the whole folder over every period.
func (t GrewTable) timeline(r *scan.Result) {
	tr := r.Tree
	cells := [][]string{{""}, {i18n.T("col.new")}, {i18n.T("col.written")}}
	for _, m := range t.Period.Timeline {
		g := tr.Grew(tree.Top, m.At)
		cells[0] = append(cells[0], Ago(m.Back))
		cells[1] = append(cells[1], Size(g.New))
		cells[2] = append(cells[2], Size(g.Written))
	}
	// The longest periods go first when the terminal is narrow.
	for len(cells[0]) > 2 && t.Width > 0 && width(cells) > t.Width {
		for i := range cells {
			cells[i] = cells[i][:len(cells[i])-1]
		}
	}
	columns(t.W, 0, cells, func(i int) bool { return i > 0 })
}

// notes explains the table below it.
func (t GrewTable) notes(r *scan.Result, top tree.Growth) {
	written := least(top.Written) > 0
	undated := false
	for _, m := range t.Period.Timeline {
		g := r.Tree.Grew(tree.Top, m.At)
		written = written || least(g.Written) > 0
		undated = undated || g.Undated
	}
	if written {
		fmt.Fprintln(t.W, i18n.T("grew.written"))
	}
	if undated || top.Undated {
		fmt.Fprintln(t.W, i18n.T("grew.undated"))
	}
	if !Complete(r) {
		fmt.Fprintln(t.W, i18n.T("table.at-least"))
	}
}

// width is the width of cells written by columns.
func width(cells [][]string) int {
	total := 0
	for i := range cells[0] {
		w := 0
		for _, row := range cells {
			w = max(w, ansi.StringWidth(row[i]))
		}
		total += w + 2
	}
	return total
}

// columns writes rows of cells, each column as wide as its widest cell. Numbers
// are aligned on the right, and the rest on the left. A line is cut at width.
func columns(w io.Writer, width int, cells [][]string, number func(column int) bool) {
	widths := make([]int, len(cells[0]))
	for _, row := range cells {
		for i, c := range row {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	for _, row := range cells {
		var b strings.Builder
		for i, c := range row {
			pad := strings.Repeat(" ", widths[i]-ansi.StringWidth(c))
			if number(i) {
				b.WriteString(pad + c + "  ")
			} else {
				b.WriteString(c + pad + "  ")
			}
		}
		line := strings.TrimRight(b.String(), " ")
		if width > 0 {
			line = ansi.Truncate(line, width, "…")
		}
		fmt.Fprintln(w, line)
	}
}

// Ago writes a length of time the way people say it: 90 minutes, 36 hours, 7 days.
func Ago(d time.Duration) string {
	day := 24 * time.Hour
	// How many whole units it has.
	n := func(unit time.Duration) int { return int(d / unit) }
	switch {
	case d < time.Minute:
		return i18n.TN("time.seconds", n(time.Second), n(time.Second))
	case d >= 365*day && d%(365*day) == 0:
		return i18n.TN("time.years", n(365*day), n(365*day))
	case d >= 2*day || d == day:
		return i18n.TN("time.days", n(day), n(day))
	case d >= 2*time.Hour || d == time.Hour:
		return i18n.TN("time.hours", n(time.Hour), n(time.Hour))
	}
	return i18n.TN("time.minutes", n(time.Minute), n(time.Minute))
}

// growthOf is what `duxt grew` writes about one folder in JSON and CSV.
func growthOf(t *tree.Tree, id tree.ID, p Period) (g tree.Growth, ok bool) {
	g = p.grew(t, id)
	// Only the folder given and what grew: most of a disk did not.
	return g, id == tree.Top || score(g) > 0
}

// GrewJSON writes one folder given as one object on one line.
func GrewJSON(w io.Writer, r *scan.Result, c Choice, p Period) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", r.Path)
	fmt.Fprintf(w, `,"complete":%v,"since":%q,"periods":[`, Complete(r), p.Since.Format(time.RFC3339))
	var line []byte
	for i, m := range p.Timeline {
		line = line[:0]
		if i > 0 {
			line = append(line, ',')
		}
		line = append(line, `{"since":`...)
		line = strconv.AppendQuote(line, p.Now.Add(-m.Back).Format(time.RFC3339))
		line = appendGrowth(line, r.Tree.Grew(tree.Top, m.At))
		w.Write(append(line, '}'))
	}
	io.WriteString(w, `],"folders":[`)
	comma := ""
	c.each(r.Tree, false, func(f row) {
		g, ok := growthOf(r.Tree, f.id, p)
		if !ok {
			return
		}
		io.WriteString(w, comma)
		comma = ","
		path := f.path
		if path == "" {
			path = "."
		}
		io.WriteString(w, "{")
		named(w, "path", path)
		if f.file {
			io.WriteString(w, `,"file":true`)
		}
		line = appendGrowth(line[:0], g)
		line = appendRange(append(line, `,"disk":`...), f.sizes.Disk)
		w.Write(append(line, '}'))
	})
	io.WriteString(w, "]}\n")
}

// appendGrowth adds what was made, what was written, and the growth they allow.
func appendGrowth(to []byte, g tree.Growth) []byte {
	to = appendRange(append(to, `,"new":`...), g.New)
	to = appendRange(append(to, `,"written":`...), g.Written)
	return appendRange(append(to, `,"grew":`...), g.Range())
}

// GrewCSV writes the folders that grew as rows. The header comes first, once for
// all folders given.
type GrewCSV struct{ w *csv.Writer }

// NewGrewCSV writes the header.
func NewGrewCSV(w io.Writer) GrewCSV {
	c := GrewCSV{csv.NewWriter(w)}
	c.w.Write([]string{"path", "path_base64", "new", "written", "disk", "at_least_because"})
	c.w.Flush()
	return c
}

// Add writes one folder given and what grew in it.
func (c GrewCSV) Add(r *scan.Result, choice Choice, p Period) {
	choice.each(r.Tree, false, func(f row) {
		g, ok := growthOf(r.Tree, f.id, p)
		if !ok {
			return
		}
		path, raw := scan.Join(r.Path, f.path), ""
		if !valid(path) {
			raw = base64.StdEncoding.EncodeToString([]byte(path))
		}
		num := func(b ledger.Bytes) string { return strconv.FormatInt(least(b), 10) }
		why := g.Range().Why() | f.sizes.Disk.Why()
		c.w.Write([]string{text(path), raw, num(g.New), num(g.Written), num(f.sizes.Disk), strings.Join(why.Names(), " ")})
	})
	c.w.Flush()
}
