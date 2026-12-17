package tui

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/version"
)

// Sizes of the screen.
const (
	// smallest is the least screen anything but a line about its size fits on.
	smallestW, smallestH = 40, 12
	// wide is the least width with room for the details beside the table.
	wide = 100
	// headerGap is the least room between the header's two sides: more than
	// the five cells between two of its pieces, so the sides read as two.
	headerGap = 6
)

// View draws the screen.
func (m model) View() tea.View {
	var body string
	switch {
	case m.tooSmall():
		body = m.frame([]string{m.small()})
	case m.mode == modeScan:
		body = m.scanView()
	case m.mode == modeNow:
		body = m.nowView()
	case m.mode == modeHelp:
		body = m.helpView()
	case m.mode == modeReview:
		body = m.reviewView()
	case m.mode == modeDelete:
		body = m.deleteView()
	case m.mode == modeDeleted:
		body = m.deletedView()
	default:
		body = m.mainView()
	}
	v := tea.NewView(body)
	v.AltScreen = true
	v.WindowTitle = "duxt " + visible.Text(m.shown)
	return v
}

// tooSmall reports whether nothing but a line about its size fits on the screen.
func (m model) tooSmall() bool { return m.width < smallestW || m.height < smallestH }

// frame pads or cuts every line to the screen's width and the lines to its
// height, so that nothing wraps and nothing is left from before.
func (m model) frame(lines []string) string {
	out := make([]string, m.height)
	for i := range out {
		if i < len(lines) {
			out[i] = fit(lines[i], m.width)
		} else {
			out[i] = strings.Repeat(" ", m.width)
		}
	}
	return strings.Join(out, "\n")
}

// page lays out a screen: the header and the rule under it, the body, then the
// status line and the keys.
func (m model) page(body []string, status, keys string) string {
	first := ""
	if len(body) > 0 {
		first = body[0]
	}
	// The body keeps a cell at the right edge, as the header and its rule:
	// a long line is cut there.
	cut := make([]string, len(body))
	for i, l := range body {
		cut[i] = fit(l, m.width-1)
	}
	lines := append([]string{m.header(), m.headerRule(first)}, cut...)
	for len(lines) < m.height-2 {
		lines = append(lines, "")
	}
	lines = append(lines[:m.height-2], status, keys)
	return m.frame(lines)
}

// bodyHeight is the rows between the rule under the header and the status
// line.
func (m model) bodyHeight() int { return m.height - 4 }

// paneRule is the line between the two panes. Every pane draws it from here, so
// that the header's rule finds it.
func (m model) paneRule() string { return Fg(m.th.Rule).Render("│") }

// headerRule is the row under the header: a quiet rule from margin to margin,
// with a ┬ where the line between the panes starts in the row under it, first,
// so that the panes hang from the header.
func (m model) headerRule(first string) string {
	w := m.width - 2
	if w < 1 {
		return ""
	}
	cells := []rune(strings.Repeat("─", w))
	if i := strings.Index(first, m.paneRule()); i >= 0 {
		if col := ansi.StringWidth(first[:i]) - 1; col >= 0 && col < w {
			cells[col] = '┬'
		}
	}
	return " " + Fg(m.th.Rule).Render(string(cells))
}

// where names the open screen in the header, in the words of the key that
// opens it. The main screen names the folder open instead.
func (m model) where() string {
	switch m.mode {
	case modeNow:
		return i18n.T("tui.key.now")
	case modeHelp:
		return i18n.T("tui.key.help")
	case modeReview, modeDelete, modeDeleted:
		return i18n.T("tui.delete")
	}
	return ""
}

// header is the top line: the chip, the name and the version, then where the
// screen is; on the right how full the disk is and how fast it fills.
func (m model) header() string {
	t := m.th
	sep := Fg(t.Faint).Render("  ·  ")
	name := t.Chip("duxt") + " " + Fg(t.Ink).Render(version.Short())
	spin := ""
	if m.spinning() {
		// Braille dots turn: a turning circle would echo the chip.
		spin = " " + Fg(t.Muted).Render(string(spinner[m.ticks%len(spinner)]))
	}
	// place is where the screen is, cut to n cells.
	bold := lipgloss.NewStyle().Bold(true).Foreground(t.Ink)
	path := m.where()
	place := func(n int) string { return bold.Render(fit(path, min(ansi.StringWidth(path), n))) }
	if path == "" {
		path = visible.Text(m.openPath())
		place = func(n int) string {
			// The folder itself in bold, and the way to it quiet.
			cut := report.Middle(path, n)
			at := strings.LastIndexByte(strings.TrimSuffix(cut, "/"), '/') + 1
			return Fg(t.Muted).Render(cut[:at]) + bold.Render(cut[at:])
		}
	}
	right, urgent := m.status()
	// room is what the place has beside some of the right side.
	room := func(pieces []string) int {
		n := m.width - 2 - ansi.StringWidth(name) - ansi.StringWidth(sep) - ansi.StringWidth(spin)
		if len(pieces) > 0 {
			n -= headerGap + ansi.StringWidth(strings.Join(pieces, sep))
		}
		return n
	}
	line := func(n int, pieces []string) string {
		left := name + sep + place(n) + spin
		r := strings.Join(pieces, sep)
		gap := m.width - 2 - ansi.StringWidth(left) - ansi.StringWidth(r)
		return " " + left + strings.Repeat(" ", max(gap, 0)) + r + " "
	}
	// Where the screen is stays, and the pieces of the right leave, the first
	// of them first. Only for how soon the disk is full does a long path lose its
	// middle.
	whole := ansi.StringWidth(path)
	for len(right) > 1 && room(right) < whole {
		right = right[1:]
	}
	if n := room(right); len(right) > 0 && (n >= whole || urgent && n >= leastPlace) {
		return line(n, right)
	}
	return line(max(room(nil), 1), nil)
}

// busy reports whether something runs whose end changes the screen.
func (m model) busy() bool {
	return m.scanning || m.mode == modeDelete || m.mode == modeReview && m.del.plan == nil && m.del.err == nil
}

// spinning reports whether the header turns: while the program is busy, and while the now
// screen looks.
func (m model) spinning() bool { return m.busy() || m.mode == modeNow && m.watchErr == nil }

// leastPlace is the room that a cut path has at least beside the right side.
const leastPlace = 18

// soon is how near the end of the space has to be for the header to say when. A minute of
// writing says nothing about a week.
const soon = 24 * time.Hour

// status is the right side of the header, the least needed piece first. urgent is set
// when the last one says how soon the disk is full.
func (m model) status() (right []string, urgent bool) {
	t := m.th
	if len(m.samples) == 0 {
		return nil, false
	}
	free := m.samples[len(m.samples)-1].free
	right = []string{Fg(t.Muted).Render(i18n.T("tui.free", units.Show(free)))}
	bad := lipgloss.NewStyle().Bold(true).Foreground(t.Bad)
	if free <= 0 {
		// What duxt is opened for. No rate and no time say more.
		return append(right, bad.Render(i18n.T("tui.full"))), true
	}
	r, ok := m.rate()
	// The now screen says both of its look, which is another time than the last
	// ten seconds: two answers to one question help nobody.
	if !ok || r < 1 || m.mode == modeNow {
		return right, false
	}
	right = append(right, Fg(t.Mark).Render(i18n.T("tui.filling", units.Show(int64(r)))))
	// At the lower of the two rates: a program that writes for a moment does not fill
	// the disk, and would make the loudest word of the screen come and go. In the first
	// minute both are of the same time, and the rate has to last for a few seconds. After
	// that it can also come again and again.
	if longer, ok := m.rateOver(time.Minute); ok {
		r = min(r, longer)
	}
	if steady := m.steady(); m.samples[len(m.samples)-1].at.Sub(m.samples[0].at) < 55*time.Second {
		r = min(r, steady)
	} else if steady == 0 && !m.grewBefore() {
		r = 0
	}
	if left, ok := fullIn(free, r); ok {
		return append(right, bad.Render(i18n.T("tui.full-in", report.Ago(max(left, time.Second))))), true
	}
	return right, false
}

// openPath is the open folder's path.
func (m model) openPath() string {
	// A scan again is of the whole folder, wherever one was in it.
	if m.res == nil || m.mode == modeScan {
		return m.shown
	}
	return scan.Join(m.shown, strings.Join(m.openNames(), "/"))
}

// openNames are the names of the folders open, from the top.
func (m model) openNames() (names []string) {
	for _, id := range m.stack[1:] {
		names = append(names, string(m.res.Tree.Name(id)))
	}
	return names
}

// spinner are the frames of the spinner.
var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

// mainView is the folders: the table and the details beside it, or the table
// alone when the screen is narrow.
func (m model) mainView() string {
	t := m.th
	switch {
	case m.err != nil:
		return m.page(m.failed(m.shown, m.err), "", m.keys())
	// Nothing measured yet.
	case m.res == nil:
		return m.scanView()
	}
	h := m.bodyHeight()
	// A folder with nothing in it has nothing to tell beside the table.
	if m.width < wide || len(m.rows()) == 0 {
		left := m.leftPane(m.width-2, h)
		for i := range left {
			left[i] = " " + left[i]
		}
		// The sentence of the details, on the status line. A scan that is not
		// whole comes before it, unless the sentence says so itself.
		status := m.statusLine()
		if r, ok := m.selected(); ok {
			text, style := m.verdict(r)
			status = " " + style.Render(text)
			if note := m.unwhole(); note != "" && r.sizes.Disk.Why() == 0 {
				status = " " + Fg(t.Warn).Render(note) + Fg(t.Faint).Render("  ·  ") + style.Render(text)
			}
		}
		if len(m.marks) > 0 {
			status = m.markedLine()
		}
		return m.page(left, status, m.keys())
	}
	// The right pane keeps a cell at the edge, as the header and its rule.
	lw := m.width * 55 / 100
	rw := m.width - lw - 6
	left, right := m.leftPane(lw, h), m.details(rw, h)
	body := make([]string, h)
	for i := range body {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body[i] = " " + fit(l, lw) + "  " + m.paneRule() + " " + r
	}
	if len(m.marks) > 0 {
		return m.page(body, m.markedLine(), m.keys())
	}
	return m.page(body, m.statusLine(), m.keys())
}

// tableRows is how many rows of folders the table shows.
func (m model) tableRows() int {
	n := len(m.rows())
	// The table takes what it needs, up to two thirds of the pane when the
	// list of growth under it has something to say.
	most := m.bodyHeight() - 1
	if !m.inFiles && len(m.grown(m.dir(), 1)) > 0 && m.bodyHeight() >= 16 {
		most = m.bodyHeight()*2/3 - 1
	}
	// More rows than fit leave a line for "... and N more".
	if n > most {
		most--
	}
	return max(min(n, most), 1)
}

// columns are the widths of the table's columns.
type columns struct{ size, bar, name int }

// tableColumns fits the columns to a width: the sizes always, the bar where
// there is room for names beside it.
func tableColumns(w int) columns {
	c := columns{size: 7, bar: 12}
	switch {
	case w < 50:
		c.bar = 0
	case w < 64:
		c.bar = 8
	}
	c.name = max(w-2-2*(c.size+2)-c.bar-1, 4)
	return c
}

// leftPane is the table of the open folder, and under it what grew in it.
func (m model) leftPane(w, h int) []string {
	t := m.th
	c := tableColumns(w)
	head := lipgloss.NewStyle().Foreground(t.Muted).Bold(true)
	rows := m.rows()
	dir := m.dir()
	whole := least(m.res.Tree.Sizes(dir).Disk)
	// The bars are shares of the open folder, which their head says where it fits.
	bar := ""
	if c.bar > 0 {
		bar = strings.Repeat(" ", c.bar+1)
		if of := i18n.T("tui.of", report.Size(m.res.Tree.Sizes(dir).Disk)); len(rows) > 0 && ansi.StringWidth(of) <= c.bar {
			bar = Fg(t.Muted).Render(fit(of, c.bar+1))
		}
	}
	// The column that the rows are sorted by has a mark in the gap behind it.
	title := func(text string, order sortBy) string {
		if m.order != order {
			return head.Render(text) + " "
		}
		return lipgloss.NewStyle().Foreground(t.Ink).Bold(true).Render(text) + Fg(t.Ink).Render("↓")
	}
	name := i18n.T("col.name")
	if m.inFiles {
		name = i18n.T("tui.col.file")
		// Those that were not listed are in no order: the last name is not the last of all.
		if got := m.cache.files[dir]; got != nil && len(got.list) == mostFiles && least(m.res.Tree.Files(dir).Inodes) > mostFiles {
			if most := i18n.T("tui.col.largest", report.Count(mostFiles)); ansi.StringWidth(most) < c.name {
				name = most
			}
		}
	}
	lines := []string{"  " + title(fitRight(i18n.T("col.disk"), c.size), byDisk) + " " + title(fitRight(i18n.T("tui.col.new"), c.size), byNew) + " " + bar + title(name, byName)}
	if len(rows) == 0 && m.inFiles {
		return append(lines, m.noFiles(dir, w)...)
	}
	if len(rows) == 0 {
		return append(lines, m.nothing(dir, w)...)
	}
	shown := m.tableRows()
	off := min(m.off[m.at()], max(len(rows)-shown, 0))
	// A screen made smaller can leave the selection below the rows shown, and a folder
	// that was deleted below the last one.
	sel := min(m.sel[m.at()], len(rows)-1)
	off = max(min(max(off, sel-shown+1), sel), 0)
	for i := off; i < min(off+shown, len(rows)); i++ {
		r := rows[i]
		line := m.tableRow(r, c, whole)
		sign := m.sign(r)
		if i == sel {
			line = highlight(Fg(t.Mark).Render("▌")+sign+line[2:], t.Selected, w)
		} else {
			line = " " + sign + line[2:]
		}
		lines = append(lines, line)
	}
	more := len(rows) - off - shown
	if m.inFiles {
		// Those that were not listed by name are more as well.
		more = max(int(least(m.res.Tree.Files(dir).Inodes))-m.goneFiles(dir)-off-shown, more)
	}
	if more > 0 {
		lines = append(lines, "  "+Fg(t.Muted).Render(i18n.TN("tui.more", more, report.Count(int64(more)))))
	}
	// Under the table, where it grew, to the depth one folder holds it, with the
	// new files in the column of the new ones.
	if room := h - len(lines) - 2; room >= 2 {
		// On a narrow screen the files of their row have this place, as there are no
		// details beside the table.
		if r, ok := m.selected(); ok && r.files && m.width < wide {
			if list := m.largestFiles(r.id, w, room+1); len(list) > 0 {
				return append(append(lines, ""), list...)
			}
		}
		if grown := m.grown(dir, room); len(grown) > 0 && !m.inFiles {
			lines = append(lines, "", "  "+Fg(t.Muted).Render(fitRight(i18n.T("tui.written"), c.size))+"  "+Fg(t.Muted).Render(fitRight(i18n.T("tui.new"), c.size))+"  "+head.Render(i18n.T("tui.new-day")))
			for _, g := range grown {
				lines = append(lines, "  "+m.written(g.written, c.size)+"  "+m.made(g.made, c.size)+"  "+report.Middle(visible.Text(g.path), w-2*c.size-6))
			}
		}
	}
	return lines
}

// made is the space of new files in w cells, or a quiet dash for none. Of a folder that was
// not read whole it is the least it can be.
func (m model) made(b ledger.Bytes, w int) string {
	sign := "+"
	if _, exact := b.Exact(); !exact {
		sign = "≥"
	}
	return m.amount(sign, least(b), m.th.Mark, w)
}

// written is the space of older files that were written to. They grew by that at most, and
// with a part that was not read nobody knows.
func (m model) written(b ledger.Bytes, w int) string {
	sign := "≤"
	if _, exact := b.Exact(); !exact {
		sign = "~"
	}
	return m.amount(sign, least(b), m.th.Written, w)
}

// amount is a size that grew, with a sign and in its color.
func (m model) amount(sign string, n int64, c color.Color, w int) string {
	if n <= 0 {
		return Fg(m.th.Faint).Render(fitRight("-", w))
	}
	return Fg(c).Render(fitRight(sign+units.Show(n), w))
}

// nothing is what stands in the place of the rows of a folder that has none: it is
// empty, or could not be read.
func (m model) nothing(dir tree.ID, w int) []string {
	t := m.th
	if why, ok := m.refused(dir); ok {
		return []string{"", "  " + Fg(t.Warn).Render(report.Middle(i18n.T("tui.refused", why), w-2))}
	}
	if m.res.Tree.Missing(dir)&ledger.Interrupted != 0 {
		return []string{"", "  " + Fg(t.Warn).Render(fit(i18n.T("tui.not-reached"), w-2))}
	}
	if n := m.res.Elsewhere[dir]; n > 0 {
		return []string{"", "  " + Fg(t.Ink).Render(fit(i18n.TN("tui.mounted", n, report.Count(int64(n))), w-2))}
	}
	return []string{"", "  " + Fg(t.Muted).Render(fit(i18n.T("tui.empty"), w-2))}
}

// noFiles is what stands in the place of the files of a folder that were not read yet, or
// could not be.
func (m model) noFiles(dir tree.ID, w int) []string {
	t := m.th
	switch got := m.cache.files[dir]; {
	case got == nil:
		return []string{"", "  " + Fg(t.Muted).Render(fit("...", w-2))}
	case got.err != nil:
		return []string{"", "  " + Fg(t.Warn).Render(fit(i18n.T("tui.refused", visible.Text(reason(got.err))), w-2))}
	}
	return []string{"", "  " + Fg(t.Muted).Render(fit(i18n.T("tui.empty"), w-2))}
}

// goneFiles is how many of the listed files of a folder were deleted since the scan.
func (m model) goneFiles(dir tree.ID) (n int) {
	if len(m.gone) == 0 || m.cache.files[dir] == nil {
		return 0
	}
	at := m.folderPath(dir)
	for _, f := range m.cache.files[dir].list {
		if m.isGone(scan.Join(at, f.Name)) {
			n++
		}
	}
	return n
}

// refused is why a folder could not be read at all. ok is false when it was.
func (m model) refused(dir tree.ID) (why string, ok bool) {
	if m.res == nil || m.res.Tree.Why(dir)&ledger.Unreadable == 0 {
		return "", false
	}
	// The scan knows its problems by path.
	var names []string
	for id := dir; id != tree.Top; id = m.res.Tree.Parent(id) {
		names = append(names, string(m.res.Tree.Name(id)))
	}
	slices.Reverse(names)
	path := scan.Join(m.res.Path, strings.Join(names, "/"))
	i, found := slices.BinarySearchFunc(m.res.Problems, path, func(p scan.Problem, path string) int { return strings.Compare(p.Path, path) })
	if !found || m.res.Problems[i].Names > 0 {
		return "", false
	}
	return visible.Text(m.res.Problems[i].Err.Error()), true
}

// failed is the body of a screen that has nothing to show: which folder it is about, and
// what is the matter with it.
func (m model) failed(path string, err error) []string {
	t := m.th
	return []string{"",
		" " + lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(report.Middle(visible.Text(path), m.width-3)),
		" " + Fg(t.Bad).Render(i18n.T("tui.refused", visible.Text(reason(err)))),
	}
}

// tableRow is one row of the table.
func (m model) tableRow(r row, c columns, whole int64) string {
	t := m.th
	size := report.Size(r.sizes.Disk)
	sizeStyle := Fg(t.Ink)
	if _, exact := r.sizes.Disk.Exact(); !exact {
		sizeStyle = Fg(t.Warn)
	}
	made := least(r.grew[day].New)
	fresh := m.made(r.grew[day].New, c.size)
	bar := ""
	if c.bar > 0 {
		bar = t.Bar(c.bar, whole, Part{least(r.sizes.Disk) - min(made, least(r.sizes.Disk)), t.Muted}, Part{min(made, least(r.sizes.Disk)), t.Mark}) + " "
	}
	shown := visible.Text(r.name)
	if !r.file {
		shown += "/"
	}
	name := Fg(t.Ink).Render(fit(report.Middle(shown, c.name), c.name))
	if r.files {
		n := least(r.sizes.Inodes)
		name = Fg(t.Muted).Render(fit(i18n.TN("tui.files", int(n), report.Count(n)), c.name))
	}
	return "  " + sizeStyle.Render(fitRight(size, c.size)) + "  " + fresh + "  " + bar + name
}

// grownRow is a folder that grew in the last day, as a path from the open one.
type grownRow struct {
	path          string
	made, written ledger.Bytes
}

// grown lists where the open folder grew in the last day, up to n folders: the
// folders in it that grew the most, each followed down to where nearly all of its
// growth is, as `duxt grew` shows them.
func (m model) grown(dir tree.ID, n int) []grownRow {
	if m.res == nil || n <= 0 {
		return nil
	}
	if m.cache != nil {
		m.rowsOf(dir)
		if list, ok := m.cache.grown[dir]; ok && (len(list) >= n || len(list) < mostGrown) {
			return list[:min(len(list), n)]
		}
	}
	t := m.res.Tree
	at := sinceAt(day)
	grew := func(id tree.ID) (made, written int64) { g := t.Grew(id, at); return least(g.New), least(g.Written) }
	// The most new first, then the most written, whatever the table's order.
	less := func(a, b row) int {
		ga, gb := a.grew[day], b.grew[day]
		return cmp.Or(cmp.Compare(least(gb.New), least(ga.New)), cmp.Compare(least(gb.Written), least(ga.Written)), cmp.Compare(a.name, b.name))
	}
	rows := largest(m.rowsOf(dir), max(n, mostGrown), less, func(r row) bool {
		return !r.files && least(r.grew[day].New)+least(r.grew[day].Written) > 0
	})
	list := make([]grownRow, 0, len(rows))
	for _, r := range rows {
		var one grownRow
		way := t.Deepest(r.id, grew)
		for _, id := range way {
			one.path += string(t.Name(id)) + "/"
		}
		// Deleted since the scan.
		if len(m.gone) > 0 && m.isGone(m.folderPath(way[len(way)-1])) {
			continue
		}
		g := t.Grew(way[len(way)-1], at)
		one.made, one.written = g.New, g.Written
		list = append(list, one)
	}
	// In the order of the numbers shown: the folder that one was followed down to
	// can have less than the one it began with.
	slices.SortStableFunc(list, func(a, b grownRow) int {
		return cmp.Or(cmp.Compare(least(b.made), least(a.made)), cmp.Compare(least(b.written), least(a.written)))
	})
	if m.cache != nil {
		m.cache.grown[dir] = list
	}
	return list[:min(len(list), n)]
}

// mostGrown is how many of the folders that grew are worked out at once: what most
// screens show.
const mostGrown = 40

// largest are the first n of a list in an order, of those that keep takes. A folder can
// have a hundred thousand in it, and a screen shows a few.
func largest[T any](list []T, n int, order func(a, b T) int, keep func(T) bool) []T {
	var top []T
	for _, v := range list {
		if keep != nil && !keep(v) || len(top) == n && n > 0 && order(v, top[n-1]) >= 0 {
			continue
		}
		at, _ := slices.BinarySearchFunc(top, v, order)
		if top = slices.Insert(top, at, v); len(top) > n {
			top = top[:n]
		}
	}
	return top
}

// details are the selected row: what it is, a sentence on it, its space and its
// growth over time.
func (m model) details(w, h int) []string {
	t := m.th
	r, ok := m.selected()
	if !ok {
		return nil
	}
	title := lipgloss.NewStyle().Bold(true).Foreground(t.Ink)
	head := lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	name := visible.Text(r.name) + "/"
	switch {
	case r.files:
		name = i18n.T("tui.files-in", visible.Text(m.openName()))
	case r.file:
		name = visible.Text(r.name)
	}
	lines := []string{title.Render(fit(name, w))}
	// The sentence: what it grew in the last day, or since when it did not. A long
	// one goes on in the empty line under it, so that nothing else moves.
	verdict, style := m.verdict(r)
	said := strings.Split(ansi.Wordwrap(verdict, w, ""), "\n")
	if len(said) > 2 {
		said = []string{said[0], strings.Join(said[1:], " ")}
	}
	for i := range 2 {
		text := ""
		if i < len(said) {
			text = style.Render(fit(said[i], w))
		}
		lines = append(lines, text)
	}
	// Space.
	dir := m.dir()
	whole := least(m.res.Tree.Sizes(dir).Disk)
	lines = append(lines, head.Render(fit(i18n.T("tui.space", report.Size(m.res.Tree.Sizes(dir).Disk)), w)))
	share := ""
	if whole > 0 {
		share = fmt.Sprintf("%.0f%%", float64(least(r.sizes.Disk))/float64(whole)*100)
	}
	// All bars of the pane start in one column and have one width. The one of the
	// space is the share of the open folder, as the title says, and its number stands
	// beside the label.
	barW := max(min(w-barAt, 30), 4)
	label := func(text string) string { return Fg(t.Muted).Render(fit(text, labelW)) }
	// A number takes what is left before the bars: a million files is nine letters.
	const room = barAt - 2 - labelW - 2
	number := func(text string, known bool, cells int) string {
		c := t.Ink
		if !known {
			c = t.Warn
		}
		return Fg(c).Render(fitRight(text, cells)) + "  "
	}
	size := func(b ledger.Bytes, cells int) string {
		_, exact := b.Exact()
		return number(report.Size(b), exact, cells)
	}
	items := report.Count(least(r.sizes.Inodes))
	_, counted := r.sizes.Inodes.Exact()
	if !counted {
		items = "≥" + items
	}
	lines = append(lines,
		"  "+label(i18n.T("tui.disk"))+Fg(t.Muted).Render(fitRight(share, 4))+size(r.sizes.Disk, room-4)+t.Bar(barW, whole, Part{least(r.sizes.Disk), t.Muted}),
		"  "+label(i18n.T("tui.length"))+size(r.sizes.Apparent, room))
	// What of the length is on tape only, on GPFS or with --tape.
	if m.res.Tree.CountsHoles() {
		lines = append(lines, "  "+label(i18n.T("tui.tape"))+size(r.sizes.Holes, room))
	}
	lines = append(lines,
		"  "+label(i18n.T("tui.freed"))+size(r.sizes.Freed, room),
		"  "+label(i18n.T("tui.items"))+number(items, counted, room),
		"")
	// Growth over time, all against the size now: one scale, as its title says. The
	// heads stand over the numbers, in the line of the title.
	growth := i18n.T("tui.growth", report.Size(r.sizes.Disk))
	lines = append(lines, head.Render(fit(growth, w)),
		"  "+Fg(t.Muted).Render(fit("", periodW)+fitRight(i18n.T("tui.new"), 7)+" "+fitRight(i18n.T("tui.written"), 8)))
	now := least(r.sizes.Disk)
	for i, p := range periods {
		g := r.grew[i]
		made, written := least(g.New), least(g.Written)
		lines = append(lines, "  "+Fg(t.Muted).Render(fit(report.Ago(p), periodW))+
			m.made(g.New, 7)+" "+m.written(g.Written, 8)+"  "+
			t.Bar(barW, now, Part{made, t.Mark}, Part{written, t.Written}))
	}
	lines = append(lines, "")
	// What is in it, the largest first, as far as the pane goes: what
	// opening it would show.
	if r.files {
		lines = append(lines, m.largestFiles(r.id, w, h-1-len(lines)-1)...)
	} else if !r.file {
		lines = append(lines, m.inside(r.id, w, h-1-len(lines)-1)...)
	}
	// Where it is, at the bottom of the pane.
	path := m.openPath()
	if !r.files {
		path = scan.Join(path, r.name)
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	return append(lines[:max(h-1, 0)], Fg(t.Muted).Render(report.Middle(visible.Text(path), w)))
}

// labelW is the width of the labels of the details, periodW of the periods of growth, and
// barAt the column that the bars start in: behind two numbers and what is between them.
const labelW, periodW, barAt = 11, 8, 2 + 8 + 7 + 1 + 8 + 2

// inside lists the largest folders in a folder, in n lines with its title.
func (m model) inside(id tree.ID, w, n int) []string {
	t := m.res.Tree
	_, count := t.Children(id)
	if n < 2 || count == 0 {
		return nil
	}
	kids := m.largestIn(id, n)
	// What was deleted since the scan is not in it any more.
	if len(m.gone) > 0 {
		kids = slices.DeleteFunc(slices.Clone(kids), func(k tree.ID) bool { return m.isGone(m.folderPath(k)) })
		if count <= n {
			count = len(kids)
		}
		if len(kids) == 0 {
			return nil
		}
	}
	lines := []string{lipgloss.NewStyle().Bold(true).Foreground(m.th.Muted).Render(i18n.TN("tui.inside", count, report.Count(int64(count))))}
	for i, k := range kids {
		if len(lines) == n-1 && i < count-1 {
			lines = append(lines, "  "+Fg(m.th.Muted).Render(i18n.TN("tui.more", count-i, report.Count(int64(count-i)))))
			break
		}
		disk := t.Sizes(k).Disk
		c := m.th.Ink
		if _, exact := disk.Exact(); !exact {
			c = m.th.Warn
		}
		lines = append(lines, "  "+Fg(c).Render(fitRight(report.Size(disk), 7))+"  "+m.made(t.Grew(k, sinceAt(day)).New, 7)+"  "+
			Fg(m.th.Ink).Render(report.Middle(visible.Text(string(t.Name(k)))+"/", w-20)))
	}
	return lines
}

// largestFiles lists the largest files right in a folder, in n lines with its title. It is
// empty until they were read.
func (m model) largestFiles(id tree.ID, w, n int) []string {
	t := m.th
	got := m.cache.files[id]
	if n < 2 || got == nil || got.err == nil && len(got.list) == 0 {
		return nil
	}
	lines := []string{lipgloss.NewStyle().Bold(true).Foreground(t.Muted).Render(i18n.T("tui.largest"))}
	if got.err != nil {
		return append(lines, "  "+Fg(t.Warn).Render(fit(i18n.T("tui.refused", visible.Text(reason(got.err))), w-2)))
	}
	since, at := m.started.Add(-periods[day]), m.folderPath(id)
	for _, f := range got.list {
		if len(lines) == n {
			break
		}
		// Deleted since the scan.
		if len(m.gone) > 0 && m.isGone(scan.Join(at, f.Name)) {
			continue
		}
		var made ledger.Bytes
		if f.Born.After(since) {
			made = ledger.Exactly(f.Disk)
		}
		lines = append(lines, "  "+Fg(t.Ink).Render(fitRight(units.Show(f.Disk), 7))+"  "+m.made(made, 7)+"  "+Fg(t.Ink).Render(report.Middle(visible.Text(f.Name), w-20)))
	}
	// All of them were deleted.
	if len(lines) == 1 {
		return nil
	}
	return lines
}

// reason is an error without the path and the name of the system call that Go puts before
// it.
func reason(err error) string {
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		return e.Err.Error()
	}
	return err.Error()
}

// largestIn are the n largest folders in one.
func (m model) largestIn(id tree.ID, n int) []tree.ID {
	t := m.res.Tree
	first, count := t.Children(id)
	if m.cache != nil {
		m.rowsOf(m.dir())
		if kids, ok := m.cache.inside[id]; ok && (len(kids) >= n || len(kids) == count) {
			return kids[:min(len(kids), n)]
		}
	}
	kids := make([]tree.ID, count)
	for i := range kids {
		kids[i] = first + tree.ID(i)
	}
	kids = largest(kids, max(n, mostGrown), func(a, b tree.ID) int {
		return cmp.Or(cmp.Compare(t.Disk(b), t.Disk(a)), bytes.Compare(t.Name(a), t.Name(b)))
	}, nil)
	if m.cache != nil {
		m.cache.inside[id] = kids
	}
	return kids[:min(len(kids), n)]
}

// openName is the open folder's name, without the way to it.
func (m model) openName() string {
	if len(m.stack) <= 1 {
		return cmp.Or(m.shown[strings.LastIndexByte(m.shown, '/')+1:], m.shown)
	}
	return string(m.res.Tree.Name(m.dir()))
}

// verdict is the sentence on a row, and its color.
func (m model) verdict(r row) (string, lipgloss.Style) {
	t := m.th
	if why := r.sizes.Disk.Why(); why != 0 {
		warn := Fg(t.Warn).Bold(true)
		// A scan stopped by Esc or the time limit left it unread, which is
		// another thing than a refusal, and that another than a file whose
		// size cannot be.
		switch refusal, none := m.refused(r.id); {
		case none && !r.files && !r.file:
			return i18n.T("tui.refused", refusal), warn
		case why&ledger.Interrupted != 0:
			return i18n.T("tui.stopped"), warn
		case why&ledger.Unreadable != 0:
			return i18n.T("tui.unread"), warn
		case why&ledger.Impossible != 0:
			return i18n.T("tui.impossible"), warn
		}
		return i18n.T("tui.too-large"), warn
	}
	// The day first, as the table's NEW column: what is under an hour old is
	// in it, and the growth below shows the hour apart.
	for i := day; i < len(periods); i++ {
		made, written := least(r.grew[i].New), least(r.grew[i].Written)
		switch {
		case made <= 0 && written <= 0:
			continue
		// A log or a database grows without a new file, and is the usual reason
		// for a full disk.
		case i == day && made > 0 && written > made:
			return i18n.T("tui.grew-written", units.Show(made), units.Show(written)), Fg(t.Mark).Bold(true)
		case i == day && made > 0:
			return i18n.T("tui.grew", units.Show(made)), Fg(t.Mark).Bold(true)
		case i == day:
			return i18n.T("tui.written-to", units.Show(written)), Fg(t.Written).Bold(true)
		case i == len(periods)-1:
			return i18n.T("tui.quiet-year", units.Show(made+written)), Fg(t.Muted)
		}
		return i18n.T("tui.quiet", units.Show(made+written), report.Ago(periods[i])), Fg(t.Muted)
	}
	return i18n.T("tui.still"), Fg(t.Muted)
}

// unwhole says in a few words why the sizes are only the least they can be, or "" when
// they are exact.
func (m model) unwhole() string {
	if m.res == nil {
		return ""
	}
	switch why := report.Why(m.res); {
	// Folders left when the scan was stopped, or the rest of one: that is why sizes are least.
	case m.res.Left > 0 || why&ledger.Interrupted != 0:
		return i18n.T("tui.cut-short")
	case why&ledger.Unread != 0:
		return i18n.T("tui.incomplete")
	case why != 0:
		return i18n.T("tui.odd")
	}
	return ""
}

// statusLine counts the folders and says what could not be read.
func (m model) statusLine() string {
	t := m.th
	if m.res == nil {
		return ""
	}
	tr := m.res.Tree
	s := i18n.TN("tui.folders", tr.Len(), report.Count(int64(tr.Len()))) + "  ·  " + report.Size(tr.Sizes(tree.Top).Disk)
	elsewhere := 0
	for _, n := range m.res.Elsewhere {
		elsewhere += n
	}
	if elsewhere > 0 {
		s += "  ·  " + i18n.TN("tui.elsewhere", elsewhere, report.Count(int64(elsewhere)))
	}
	s += "  ·  " + i18n.T("tui.at", m.started.Format("15:04:05"))
	if m.scanning {
		// The sizes above what was deleted are those of before.
		s = i18n.T("tui.again", report.Count(m.progress.Inodes.Load()))
	}
	line := " " + Fg(t.Muted).Render(s)
	if note := m.unwhole(); note != "" {
		line += Fg(t.Muted).Render("  ·  ") + Fg(t.Warn).Render(note)
	}
	return line
}

// keys is the key line of the screen open.
func (m model) keys() string {
	var keys [][2]string
	switch m.mode {
	case modeReview:
		keys = [][2]string{{"esc", i18n.T("tui.key.back")}, {"q", i18n.T("tui.key.quit")}}
		if m.del.plan == nil {
			break
		}
		keys = slices.Insert(keys, 0, [2]string{"↑↓", i18n.T("tui.key.select")}, [2]string{"d", i18n.T("tui.key.unmark")})
		// The key that deletes is named when it does.
		if m.del.typed == word {
			keys = slices.Insert(keys, 0, [2]string{"⏎", i18n.T("tui.key.delete")})
		}
	case modeDelete:
		keys = [][2]string{{"esc", i18n.T("tui.key.stop")}}
	case modeDeleted:
		keys = [][2]string{{"esc", i18n.T("tui.key.back")}, {"q", i18n.T("tui.key.quit")}}
		if len(m.resultLines()) > m.bodyHeight() {
			keys = slices.Insert(keys, 0, [2]string{"↑↓", i18n.T("tui.key.scroll")})
		}
	case modeScan:
		esc := i18n.T("tui.key.so-far")
		// A scan again can be given up, and the one before it is there.
		if m.res != nil {
			esc = i18n.T("tui.key.back")
		}
		keys = [][2]string{{"esc", esc}, {"q", i18n.T("tui.key.quit")}}
	case modeHelp:
		keys = [][2]string{{"↑↓", i18n.T("tui.key.scroll")}, {"esc", i18n.T("tui.key.back")}, {"q", i18n.T("tui.key.quit")}}
	case modeNow:
		keys = [][2]string{{"esc", i18n.T("tui.key.back")}, {"?", i18n.T("tui.key.help")}, {"q", i18n.T("tui.key.quit")}}
		if m.watchErr != nil {
			keys = slices.Insert(keys, 1, [2]string{"r", i18n.T("tui.key.look")})
		}
	default:
		// With nothing to move about in, only these do something.
		if m.err != nil {
			keys = [][2]string{{"r", i18n.T("tui.key.again")}, {"?", i18n.T("tui.key.help")}, {"q", i18n.T("tui.key.quit")}}
			break
		}
		if m.res != nil && len(m.rows()) == 0 {
			keys = [][2]string{{"n", i18n.T("tui.key.now")}, {"r", i18n.T("tui.key.again")}, {"?", i18n.T("tui.key.help")}, {"q", i18n.T("tui.key.quit")}}
			if len(m.stack) > 1 || m.inFiles {
				keys = slices.Insert(keys, 0, [2]string{"←", i18n.T("tui.key.back")})
			}
			if len(m.marks) > 0 {
				keys = slices.Insert(keys, 0, [2]string{"c", i18n.T("tui.key.review")})
			}
			break
		}
		keys = [][2]string{{"↑↓", i18n.T("tui.key.select")}, {"→", i18n.T("tui.key.open")}, {"←", i18n.T("tui.key.back")},
			{"s", i18n.T("tui.key.sort")}, {"n", i18n.T("tui.key.now")}, {"r", i18n.T("tui.key.again")},
			{"?", i18n.T("tui.key.help")}, {"q", i18n.T("tui.key.quit")}}
		// Files are marked one by one, in their list, and there is nothing in one to open.
		// Before anything is measured there is nothing to mark.
		if r, ok := m.selected(); ok && !m.readOnly && !r.files {
			at := m.rowPath(r)
			switch one, marked := m.markOf(at); {
			case !marked:
				keys = slices.Insert(keys, 3, [2]string{"d", i18n.T("tui.key.mark")})
			// What is in a marked folder has no mark of its own to take off.
			case one.path == at:
				keys = slices.Insert(keys, 3, [2]string{"d", i18n.T("tui.key.no-mark")})
			}
		}
		if m.inFiles {
			keys = slices.Delete(keys, 1, 2)
		}
		if len(m.marks) > 0 {
			keys = slices.Insert(keys, 0, [2]string{"c", i18n.T("tui.key.review")})
		}
	}
	return m.keyBar(keys)
}

// dropOrder is which keys leave the key line first when it does not fit. The
// help screen lists them all.
var dropOrder = []string{"↑↓", "r", "s", "←", "→", "n", "d"}

// keyBar joins keycaps to fit the width, dropping the least needed first.
func (m model) keyBar(keys [][2]string) string {
	render := func(keys [][2]string) string {
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = m.th.KeyCap(k[0], k[1])
		}
		return " " + strings.Join(parts, "  ")
	}
	for _, drop := range dropOrder {
		if ansi.StringWidth(render(keys)) <= m.width {
			break
		}
		for i, k := range keys {
			if k[0] == drop {
				keys = append(keys[:i:i], keys[i+1:]...)
				break
			}
		}
	}
	return render(keys)
}

// highlight puts a background behind a styled line, w cells wide: after each
// reset inside, the background comes back.
func highlight(s string, bg color.Color, w int) string {
	on := strings.TrimSuffix(lipgloss.NewStyle().Background(bg).Render(" "), " \x1b[m")
	on = strings.TrimSuffix(on, " \x1b[0m")
	s = fit(s, w)
	s = strings.ReplaceAll(s, "\x1b[m", "\x1b[m"+on)
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on)
	return on + s + "\x1b[m"
}

// scanView is the screen while a folder is measured.
func (m model) scanView() string {
	t := m.th
	// The first frame comes before the scan starts: nothing is counted yet.
	p, took := m.progress, time.Duration(0)
	if p == nil {
		p = &scan.Progress{}
	} else {
		took = m.b.Now().Sub(m.began).Round(time.Second)
	}
	so := report.Count(p.Inodes.Load()) + "  ·  " + units.Show(p.Disk.Load())
	if took >= time.Second {
		so += "  ·  " + report.Ago(took)
	}
	w := min(m.width-8, 72)
	return m.middle([]string{
		lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(report.Middle(i18n.T("tui.measuring", visible.Text(m.shown)), w)),
		Fg(t.Muted).Render(fit(i18n.T("tui.so-far", so), w)),
		"",
		Fg(t.Muted).Render(report.Middle(visible.Text(p.Where()), w)),
	}, w)
}

// fullIn is the time until free bytes are gone at r bytes a second, when it is soon. Ten
// seconds of writing say nothing of the weeks after, and a time past 292 years does not
// fit in a Duration at all.
func fullIn(free int64, r float64) (time.Duration, bool) {
	// Worked out in seconds of a float, which hold any free space and rate.
	secs := float64(free) / r
	if r <= 0 || secs > soon.Seconds() {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}
