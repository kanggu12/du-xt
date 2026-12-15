package tui

import (
	"cmp"
	"fmt"
	"image/color"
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
	case m.width < smallestW || m.height < smallestH:
		body = m.frame([]string{m.small()})
	case m.mode == modeScan:
		body = m.scanView()
	case m.mode == modeNow:
		body = m.nowView()
	case m.mode == modeHelp:
		body = m.helpView()
	default:
		body = m.mainView()
	}
	v := tea.NewView(body)
	v.AltScreen = true
	v.WindowTitle = "duxt " + visible.Text(m.top)
	return v
}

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
	if m.scanning || m.mode == modeNow {
		// Braille dots turn: a turning circle would echo the chip.
		spin = " " + Fg(t.Muted).Render(string(spinner[m.ticks%len(spinner)]))
	}
	place := ""
	switch w := m.where(); {
	case w != "":
		place = sep + lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(w)
	default:
		place = sep + Fg(t.Muted).Render(visible.Text(m.openPath()))
	}
	var right []string
	if len(m.samples) > 0 {
		last := m.samples[len(m.samples)-1]
		free := last.free
		right = append(right, Fg(t.Muted).Render(i18n.T("tui.free", units.Show(free))))
		if r, ok := m.rate(); ok && r >= 1 {
			right = append(right, Fg(t.Mark).Render(i18n.T("tui.filling", units.Show(int64(r)))))
			if left, ok := fullIn(free, r); ok {
				c := t.Warn
				if left < 24*time.Hour {
					c = t.Bad
				}
				right = append(right, Fg(c).Render(i18n.T("tui.full-in", report.Ago(left))))
			}
		}
	}
	// fit lays out the left side and pieces of the right, if they fit with
	// least cells between them.
	fit := func(left string, right []string, least int) (string, bool) {
		r := strings.Join(right, sep)
		gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(r) - 2
		switch {
		case len(right) == 0 && gap >= 0:
			return " " + left, true
		case len(right) == 0 || gap < least:
			return "", false
		}
		return " " + left + strings.Repeat(" ", gap) + r + " ", true
	}
	// What leaves first when it does not fit: the free space, then the
	// rate, then the place. How soon the disk is full stays longest, beside
	// the name.
	for _, keep := range [][]int{{0, 1, 2}, {1, 2}, {2}} {
		var pieces []string
		for _, i := range keep {
			if i < len(right) {
				pieces = append(pieces, right[i])
			}
		}
		if len(pieces) == 0 {
			continue
		}
		if line, ok := fit(name+place+spin, pieces, headerGap); ok {
			return line
		}
		if line, ok := fit(name+spin, pieces, headerGap); ok {
			return line
		}
	}
	if line, ok := fit(name+place+spin, nil, 0); ok {
		return line
	}
	return " " + name + spin
}

// openPath is the open folder's path.
func (m model) openPath() string {
	if m.res == nil {
		return m.top
	}
	var names []string
	for _, id := range m.stack[1:] {
		names = append(names, string(m.res.Tree.Name(id)))
	}
	return scan.Join(m.top, strings.Join(names, "/"))
}

// spinner are the frames of the spinner.
var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

// mainView is the folders: the table and the details beside it, or the table
// alone when the screen is narrow.
func (m model) mainView() string {
	t := m.th
	switch {
	case m.err != nil:
		return m.page([]string{" " + Fg(t.Bad).Render(visible.Text(m.err.Error()))}, "", m.keys())
	// Nothing measured yet.
	case m.res == nil:
		return m.scanView()
	}
	h := m.bodyHeight()
	if m.width < wide {
		left := m.leftPane(m.width-2, h)
		for i := range left {
			left[i] = " " + left[i]
		}
		// The sentence of the details, on the status line.
		status := m.statusLine()
		if r, ok := m.selected(); ok {
			text, style := m.verdict(r)
			status = " " + style.Render(text)
		}
		return m.page(left, status, m.keys())
	}
	// The right pane keeps a cell at the edge, as the header and its rule.
	lw := m.width * 56 / 100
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
	return m.page(body, m.statusLine(), m.keys())
}

// tableRows is how many rows of folders the table shows.
func (m model) tableRows() int {
	n := len(m.rows())
	// The table takes what it needs, up to two thirds of the pane when the
	// list of growth under it has something to say.
	most := m.bodyHeight() - 1
	if len(m.grown(m.dir(), 1)) > 0 && m.bodyHeight() >= 16 {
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
		c.bar = 6
	}
	c.name = max(w-2-2*(c.size+2)-c.bar-1, 4)
	return c
}

// leftPane is the table of the open folder, and under it what grew in it.
func (m model) leftPane(w, h int) []string {
	t := m.th
	c := tableColumns(w)
	head := lipgloss.NewStyle().Foreground(t.Muted).Bold(true)
	bar := ""
	if c.bar > 0 {
		bar = strings.Repeat(" ", c.bar+1)
	}
	lines := []string{"  " + head.Render(fitRight(i18n.T("col.disk"), c.size)) + "  " + head.Render(fitRight(i18n.T("tui.col.new"), c.size)) + "  " + bar + head.Render(i18n.T("col.name"))}
	rows := m.rows()
	dir := m.dir()
	whole := least(m.res.Tree.Sizes(dir).Disk)
	shown := m.tableRows()
	off := min(m.off[dir], max(len(rows)-shown, 0))
	// A screen made smaller can leave the selection below the rows shown.
	sel := m.sel[dir]
	off = max(min(max(off, sel-shown+1), sel), 0)
	for i := off; i < min(off+shown, len(rows)); i++ {
		r := rows[i]
		line := m.tableRow(r, c, whole)
		if i == m.sel[dir] {
			line = highlight(Fg(t.Mark).Render("▌")+line[1:], t.Selected, w)
		}
		lines = append(lines, line)
	}
	if more := len(rows) - off - shown; more > 0 {
		lines = append(lines, "  "+Fg(t.Muted).Render(i18n.TN("tui.more", more, report.Count(int64(more)))))
	}
	// Under the table, where it grew, to the depth one folder holds it.
	if room := h - len(lines) - 2; room >= 2 {
		if grown := m.grown(dir, room); len(grown) > 0 {
			lines = append(lines, "", head.Render(i18n.T("tui.new-day")))
			for _, g := range grown {
				lines = append(lines, "  "+Fg(t.Mark).Render(fitRight("+"+units.Show(least(g.grew)), c.size))+"  "+middle(visible.Text(g.path), w-c.size-4))
			}
		}
	}
	return lines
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
	fresh := Fg(t.Faint).Render(fitRight("-", c.size))
	if made > 0 {
		fresh = Fg(t.Mark).Render(fitRight("+"+units.Show(made), c.size))
	}
	bar := ""
	if c.bar > 0 {
		bar = t.Bar(c.bar, whole, Part{least(r.sizes.Disk) - min(made, least(r.sizes.Disk)), t.Muted}, Part{min(made, least(r.sizes.Disk)), t.Mark}) + " "
	}
	name := Fg(t.Ink).Render(fit(visible.Text(r.name)+"/", c.name))
	if r.files {
		n := least(r.sizes.Inodes)
		name = Fg(t.Muted).Render(fit(i18n.TN("tui.files", int(n), report.Count(n)), c.name))
	}
	return "  " + sizeStyle.Render(fitRight(size, c.size)) + "  " + fresh + "  " + bar + name
}

// grownRow is a folder that grew in the last day, as a path from the open one.
type grownRow struct {
	path string
	grew ledger.Bytes
}

// grown lists where the open folder grew in the last day, up to n folders: the
// folders in it that grew the most, each followed down while one folder in it
// holds nearly all of what it grew, as `duxt grew` shows them.
func (m model) grown(dir tree.ID, n int) []grownRow {
	if m.res == nil || n <= 0 {
		return nil
	}
	t := m.res.Tree
	at := sinceAt(day)
	var list []grownRow
	for _, r := range m.rows() {
		g := least(r.grew[day].New)
		if r.files || g <= 0 {
			continue
		}
		path, id := r.name, r.id
		for {
			first, count := t.Children(id)
			best, most := tree.ID(0), int64(0)
			for i := range count {
				if v := least(t.Grew(first+tree.ID(i), at).New); v > most {
					best, most = first+tree.ID(i), v
				}
			}
			if most < g-g/10 {
				break
			}
			id, path = best, path+"/"+string(t.Name(best))
		}
		list = append(list, grownRow{path + "/", r.grew[day].New})
	}
	// The most first, whatever the table's order.
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && least(list[j].grew) > least(list[j-1].grew); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	return list[:min(len(list), n)]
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
	if r.files {
		name = i18n.T("tui.files-in", visible.Text(m.openName()))
	}
	lines := []string{title.Render(fit(name, w))}
	// The sentence: what it grew in the last day, or since when it did not.
	verdict, style := m.verdict(r)
	lines = append(lines, style.Render(fit(verdict, w)), "")
	// Space.
	dir := m.dir()
	whole := least(m.res.Tree.Sizes(dir).Disk)
	lines = append(lines, head.Render(i18n.T("tui.space")))
	share := ""
	if whole > 0 {
		share = fmt.Sprintf(" %3.0f%%", float64(least(r.sizes.Disk))/float64(whole)*100)
	}
	// The bar of the space is the share of the open folder, after the label
	// and the size.
	barW := max(min(w-2-labelW-7-2-5, 30), 4)
	label := func(text string) string { return Fg(t.Muted).Render(fit(text, labelW)) }
	lines = append(lines,
		"  "+label(i18n.T("tui.disk"))+Fg(t.Ink).Render(fitRight(report.Size(r.sizes.Disk), 7))+"  "+t.Bar(barW, whole, Part{least(r.sizes.Disk), t.Muted})+Fg(t.Muted).Render(share),
		"  "+label(i18n.T("tui.length"))+Fg(t.Ink).Render(fitRight(report.Size(r.sizes.Apparent), 7)),
		"  "+label(i18n.T("tui.freed"))+Fg(t.Ink).Render(fitRight(report.Size(r.sizes.Freed), 7)),
		"  "+label(i18n.T("tui.items"))+Fg(t.Ink).Render(fitRight(report.Count(least(r.sizes.Inodes)), 7)),
		"")
	// Growth over time, all against the size now: one scale, and a column
	// of its own, apart from the space's bar on another scale.
	lines = append(lines, head.Render(i18n.T("tui.growth", report.Size(r.sizes.Disk))))
	now := least(r.sizes.Disk)
	for i, p := range periods {
		g := r.grew[i]
		made, written := least(g.New), least(g.Written)
		lines = append(lines, "  "+Fg(t.Muted).Render(fit(report.Ago(p), periodW))+
			Fg(t.Mark).Render(fitRight(sign(made), 7))+" "+Fg(t.Written).Render(fitRight(sign(written), 8))+"  "+
			t.Bar(max(min(w-2-periodW-7-1-8-2, 30), 4), now, Part{made, t.Mark}, Part{written, t.Written}))
	}
	lines = append(lines, "  "+Fg(t.Muted).Render(fit("", periodW)+fitRight(i18n.T("tui.new"), 7)+" "+fitRight(i18n.T("tui.written"), 8)), "")
	// What is in it, the largest first, as far as the pane goes: what
	// opening it would show.
	if !r.files {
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
	return append(lines[:max(h-1, 0)], Fg(t.Muted).Render(middle(visible.Text(path), w)))
}

// labelW is the width of the labels of the details, and periodW of the
// periods of growth.
const labelW, periodW = 11, 8

// inside lists the largest folders in a folder, in n lines with its title.
func (m model) inside(id tree.ID, w, n int) []string {
	t := m.res.Tree
	first, count := t.Children(id)
	if n < 2 || count == 0 {
		return nil
	}
	kids := make([]tree.ID, count)
	for i := range kids {
		kids[i] = first + tree.ID(i)
	}
	slices.SortFunc(kids, func(a, b tree.ID) int {
		return cmp.Compare(least(t.Sizes(b).Disk), least(t.Sizes(a).Disk))
	})
	lines := []string{lipgloss.NewStyle().Bold(true).Foreground(m.th.Muted).Render(i18n.TN("tui.inside", count, report.Count(int64(count))))}
	for i, k := range kids {
		if len(lines) == n-1 && i < len(kids)-1 {
			lines = append(lines, "  "+Fg(m.th.Muted).Render(i18n.TN("tui.more", len(kids)-i, report.Count(int64(len(kids)-i)))))
			break
		}
		made := least(t.Grew(k, sinceAt(day)).New)
		fresh := Fg(m.th.Faint).Render(fitRight("-", 7))
		if made > 0 {
			fresh = Fg(m.th.Mark).Render(fitRight("+"+units.Show(made), 7))
		}
		lines = append(lines, "  "+Fg(m.th.Ink).Render(fitRight(report.Size(t.Sizes(k).Disk), 7))+"  "+fresh+"  "+
			Fg(m.th.Ink).Render(fit(visible.Text(string(t.Name(k)))+"/", w-20)))
	}
	return lines
}

// sign is a size that grew, or a dash for none.
func sign(n int64) string {
	if n <= 0 {
		return "-"
	}
	return "+" + units.Show(n)
}

// openName is the open folder's name.
func (m model) openName() string {
	if len(m.stack) <= 1 {
		return m.top
	}
	return string(m.res.Tree.Name(m.dir()))
}

// verdict is the sentence on a row, and its color.
func (m model) verdict(r row) (string, lipgloss.Style) {
	t := m.th
	if _, exact := r.sizes.Disk.Exact(); !exact {
		// A scan stopped by Esc or the time limit left it unread, which is
		// another thing than a refusal.
		if r.sizes.Disk.Why()&ledger.Interrupted != 0 {
			return i18n.T("tui.stopped"), Fg(t.Warn).Bold(true)
		}
		return i18n.T("tui.unread"), Fg(t.Warn).Bold(true)
	}
	// The day first, as the table's NEW column: what is under an hour old is
	// in it, and the growth below shows the hour apart.
	for i := day; i < len(periods); i++ {
		made, written := least(r.grew[i].New), least(r.grew[i].Written)
		switch {
		case made <= 0 && written <= 0:
			continue
		case i == day && made > 0:
			return i18n.T("tui.grew", units.Show(made)), Fg(t.Mark).Bold(true)
		case i == day:
			return i18n.T("tui.written-to", units.Show(written)), Fg(t.Written).Bold(true)
		}
		return i18n.T("tui.quiet", units.Show(made+written), report.Ago(periods[i])), Fg(t.Muted)
	}
	return i18n.T("tui.still", report.Ago(periods[len(periods)-1])), Fg(t.Muted)
}

// statusLine counts the folders and says what could not be read.
func (m model) statusLine() string {
	t := m.th
	if m.res == nil {
		return ""
	}
	tr := m.res.Tree
	s := i18n.TN("tui.folders", tr.Len(), report.Count(int64(tr.Len()))) + "  ·  " + report.Size(tr.Sizes(tree.Top).Disk)
	switch m.order {
	case byNew:
		s += "  ·  " + i18n.T("tui.by-new")
	case byName:
		s += "  ·  " + i18n.T("tui.by-name")
	}
	line := " " + Fg(t.Muted).Render(s)
	switch {
	// Folders left when the scan was stopped: that is why sizes are least.
	case m.res.Left > 0:
		line += Fg(t.Muted).Render("  ·  ") + Fg(t.Warn).Render(i18n.T("tui.cut-short"))
	case !report.Complete(m.res):
		line += Fg(t.Muted).Render("  ·  ") + Fg(t.Warn).Render(i18n.T("tui.incomplete"))
	}
	return line
}

// keys is the key line of the screen open.
func (m model) keys() string {
	var keys [][2]string
	switch m.mode {
	case modeScan:
		keys = [][2]string{{"esc", i18n.T("tui.key.so-far")}, {"q", i18n.T("tui.key.quit")}}
	case modeHelp:
		keys = [][2]string{{"↑↓", i18n.T("tui.key.scroll")}, {"esc", i18n.T("tui.key.back")}, {"q", i18n.T("tui.key.quit")}}
	case modeNow:
		keys = [][2]string{{"esc", i18n.T("tui.key.back")}, {"q", i18n.T("tui.key.quit")}}
	default:
		keys = [][2]string{{"↑↓", i18n.T("tui.key.select")}, {"→", i18n.T("tui.key.open")}, {"←", i18n.T("tui.key.back")},
			{"s", i18n.T("tui.key.sort")}, {"n", i18n.T("tui.key.now")}, {"r", i18n.T("tui.key.again")},
			{"?", i18n.T("tui.key.help")}, {"q", i18n.T("tui.key.quit")}}
	}
	return m.keyBar(keys)
}

// dropOrder is which keys leave the key line first when it does not fit. The
// help screen lists them all.
var dropOrder = []string{"↑↓", "r", "s", "←", "?", "→"}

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
		took = m.b.Now().Sub(m.started).Round(time.Second)
	}
	lines := []string{
		lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(i18n.T("tui.measuring", visible.Text(m.top))),
		Fg(t.Muted).Render(i18n.T("tui.so-far", report.Count(p.Inodes.Load()), units.Show(p.Disk.Load()), report.Ago(took))),
		"",
		Fg(t.Faint).Render(middle(visible.Text(p.Where()), m.width-8)),
	}
	body := make([]string, m.bodyHeight())
	top := max((len(body)-len(lines))/2, 0)
	for i, l := range lines {
		if top+i < len(body) {
			body[top+i] = strings.Repeat(" ", max((m.width-ansi.StringWidth(l))/2, 0)) + l
		}
	}
	return m.page(body, "", m.keys())
}

// fullIn is the time until free bytes are gone at r bytes a second, when it is
// within a year. Ten seconds of writing say nothing of the years after, and a
// time past 292 years does not fit in a Duration at all.
func fullIn(free int64, r float64) (time.Duration, bool) {
	// Worked out in seconds of a float, which hold any free space and rate.
	secs := float64(free) / r
	if r <= 0 || secs > 365*24*3600 {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}
