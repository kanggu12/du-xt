package tui

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// Deleting takes three steps here, and only the last one deletes. Entries are marked in the
// table, which touches nothing. The review measures them again and shows what goes and what
// has to stay. There the word is typed, and Enter then deletes what the review showed.

// word is what has to be typed. It is the same in every language, as in `duxt delete`.
const word = "yes"

// mark is an entry that is to be deleted.
type mark struct {
	path string
	// disk is the space it has in the table, for the sum of the marks.
	disk int64
	file bool
}

// deletion is the state of the review and of what comes after it.
type deletion struct {
	// plan is what the review shows, and nil while it is measured. err is why there is none.
	plan *remove.Plan
	err  error
	// look is how far the measuring is, and stop ends it, and later the deletion.
	look *scan.Progress
	stop context.CancelFunc
	// round counts the reviews. What one that was left finds is let go.
	round int
	// sel and off are the selected item and the first one shown.
	sel, off int
	// typed is as much of the word as was typed, and wrong is set when the last key was no
	// letter of it.
	typed string
	wrong bool
	// stopping is set once the deletion was told to end. ended has the result when it has.
	stopping bool
	ended    chan *remove.Result
	// progress is how far the deletion is, since when, and result how it went.
	progress *remove.Progress
	since    time.Time
	result   *remove.Result
}

// Messages of the deletion.
type (
	// plannedMsg is a plan that was asked for in a round.
	plannedMsg struct {
		plan  *remove.Plan
		err   error
		round int
	}
	// deletedMsg is how a deletion went.
	deletedMsg struct{ r *remove.Result }
)

// rowPath is the path of a row of the open folder.
func (m model) rowPath(r row) string { return scan.Join(m.folderPath(m.dir()), r.name) }

// folderPath is the path of a folder of the tree, as it is asked of the system.
func (m model) folderPath(id tree.ID) string {
	var names []string
	for ; id != tree.Top; id = m.res.Tree.Parent(id) {
		names = append(names, string(m.res.Tree.Name(id)))
	}
	at := m.res.Path
	for i := len(names) - 1; i >= 0; i-- {
		at = scan.Join(at, names[i])
	}
	return at
}

// covers reports whether a path is another one, or is in it.
func covers(over, at string) bool {
	return at == over || strings.HasPrefix(at, strings.TrimSuffix(over, "/")+"/")
}

// markOf is the mark that an entry goes with: its own, or that of a folder it is in.
func (m model) markOf(at string) (one mark, ok bool) {
	for _, k := range m.marks {
		if covers(k.path, at) {
			return k, true
		}
	}
	return mark{}, false
}

// isGone reports whether an entry was deleted since the scan.
func (m model) isGone(at string) bool {
	for _, over := range m.gone {
		if covers(over, at) {
			return true
		}
	}
	return false
}

// toggle marks the selected entry, or takes its mark off.
func (m *model) toggle() {
	r, ok := m.selected()
	// The row of the files is many: they are marked one by one, in their list.
	if !ok || r.files || m.readOnly {
		return
	}
	at := m.rowPath(r)
	if one, marked := m.markOf(at); marked {
		// What is in a marked folder goes with it, and has no mark of its own to take off.
		if one.path == at {
			m.unmark(at)
		}
		return
	}
	// Those in it go with it from now on.
	kept := make([]mark, 0, len(m.marks)+1)
	for _, k := range m.marks {
		if !covers(at, k.path) {
			kept = append(kept, k)
		}
	}
	m.marks = append(kept, mark{path: at, disk: least(r.sizes.Disk), file: r.file})
}

// unmark takes a mark off.
func (m *model) unmark(at string) {
	kept := make([]mark, 0, len(m.marks))
	for _, k := range m.marks {
		if k.path != at {
			kept = append(kept, k)
		}
	}
	m.marks = kept
}

// refreshMarks gives the marks the sizes of a new scan, and drops those whose folder it did
// not find.
func (m *model) refreshMarks() {
	if m.res == nil {
		return
	}
	var kept []mark
	for _, k := range m.marks {
		id, ok := m.find(k.path)
		switch {
		case k.file:
			// A scan does not keep files. The folder it is in has to be there.
			_, ok = m.find(k.path[:strings.LastIndexByte(k.path, '/')+1])
		case ok:
			k.disk = least(m.res.Tree.Sizes(id).Disk)
		}
		// One that was stopped does not know of all folders.
		if ok || m.res.Left > 0 {
			kept = append(kept, k)
		}
	}
	m.marks = kept
}

// find is the folder at a path in the tree.
func (m model) find(at string) (tree.ID, bool) {
	rest, ok := strings.CutPrefix(at, m.res.Path)
	if !ok {
		return 0, false
	}
	t, id := m.res.Tree, tree.Top
	for name := range strings.SplitSeq(strings.Trim(rest, "/"), "/") {
		if name == "" {
			continue
		}
		first, n := t.Children(id)
		found := false
		for i := range n {
			if child := first + tree.ID(i); string(t.Name(child)) == name {
				id, found = child, true
				break
			}
		}
		if !found {
			return 0, false
		}
	}
	return id, true
}

// review measures what is marked, in the background.
func (m *model) review() tea.Cmd {
	ctx, cancel := context.WithCancel(m.ctx)
	p := &scan.Progress{}
	m.mode = modeReview
	m.del = deletion{look: p, stop: cancel, round: m.del.round + 1}
	paths := make([]string, len(m.marks))
	for i, k := range m.marks {
		paths[i] = k.path
	}
	b, round, top := m.b, m.del.round, m.res.Path
	return func() tea.Msg {
		plan, err := b.Look(ctx, top, paths, p)
		cancel()
		return plannedMsg{plan, err, round}
	}
}

// planned takes a plan. One of a review that was left is closed, and nothing can come of it.
func (m model) planned(msg plannedMsg) model {
	if m.mode != modeReview || msg.round != m.del.round {
		if msg.plan != nil {
			msg.plan.Close()
		}
		return m
	}
	m.del.plan, m.del.err = msg.plan, msg.err
	return m
}

// endReview lets go of the plan, and of one that is still being made, and goes back to the
// table: one more frame is drawn even where the screen ends, and a review has nothing to show in
// it then.
func (m *model) endReview() {
	if m.del.stop != nil {
		m.del.stop()
	}
	if m.del.plan != nil {
		m.del.plan.Close()
	}
	m.del, m.mode = deletion{round: m.del.round + 1}, modeMain
}

// reviewKey handles a key in the review.
func (m model) reviewKey(k string) (tea.Model, tea.Cmd) {
	plan := m.del.plan
	switch k {
	case "q":
		m.endReview()
		m.end()
		return m, tea.Quit
	case "esc", "left":
		m.endReview()
		return m, nil
	}
	// Until all of it is shown no other key does anything: one that was pressed ahead of the
	// list is no answer to it.
	if plan == nil || len(plan.Items) == 0 {
		return m, nil
	}
	n := len(plan.Items)
	m.del.wrong = false
	switch k {
	case "up":
		m.del.sel = max(m.del.sel-1, 0)
	case "down":
		m.del.sel = min(m.del.sel+1, n-1)
	case "pgup":
		m.del.sel = max(m.del.sel-m.reviewRows(), 0)
	case "pgdown":
		m.del.sel = min(m.del.sel+m.reviewRows(), n-1)
	case "home":
		m.del.sel = 0
	case "end":
		m.del.sel = n - 1
	case "d":
		// It stays. The word was for another list.
		for _, it := range plan.Drop(plan.Items[m.del.sel]) {
			m.unmark(it.Given)
		}
		m.del.typed = ""
		m.del.sel = max(min(m.del.sel, len(plan.Items)-1), 0)
		if len(plan.Items) == 0 {
			m.endReview()
		}
	case "backspace":
		m.del.typed = m.del.typed[:max(len(m.del.typed)-1, 0)]
	case "enter":
		if m.del.typed == word && len(plan.Going()) > 0 {
			cmd := m.carryOut()
			return m, cmd
		}
	default:
		// Any other key than the next letter of the word starts it again, so that keys hit at
		// random or held down do not spell it.
		if len(m.del.typed) == len(word) || k != word[len(m.del.typed):][:1] {
			m.del.typed = ""
		}
		// A letter that does not count looks as if the key was dead: capitals, or those of
		// another alphabet.
		if m.del.wrong = k != word[len(m.del.typed):][:1]; !m.del.wrong && len(plan.Going()) > 0 {
			m.del.typed += k
		}
	}
	m.del.off = scrolled(m.del.off, m.del.sel, m.reviewRows())
	return m, nil
}

// scrolled is the first row to show, so that the selected one is among them.
func scrolled(off, sel, shown int) int {
	return max(min(off, sel), sel-shown+1, 0)
}

// carryOut deletes what the review shows.
func (m *model) carryOut() tea.Cmd {
	// A scan that still runs would find some of it and some not.
	if m.scanning {
		m.stop()
		m.scanning = false
		m.scans++
	}
	ctx, cancel := context.WithCancel(m.ctx)
	p := &remove.Progress{}
	m.mode = modeDelete
	m.del.progress, m.del.stop, m.del.since = p, cancel, m.b.Now()
	b, plan, ended := m.b, m.del.plan, make(chan *remove.Result, 1)
	m.del.ended = ended
	return func() tea.Msg {
		r := b.Delete(ctx, plan, p)
		cancel()
		ended <- r
		return deletedMsg{r}
	}
}

// cut ends a deletion that the screen was closed in, by a signal or the second Ctrl-C, and
// returns an error that tells how far it was. It is nil when there was none.
func (m model) cut() error {
	if m.mode != modeDelete {
		return nil
	}
	m.del.stop()
	// It ends between two names. Where the disk does not answer, nobody waits for it.
	var r *remove.Result
	select {
	case r = <-m.del.ended:
	case <-time.After(time.Second):
	}
	n := m.del.progress.Items.Load()
	switch {
	case r != nil && r.Stopped:
		return errors.New(i18n.TN("delete.cut", int(n), report.Count(n)))
	// It was at its end, and some of it could not be deleted.
	case r != nil && len(r.Left) > 0:
		return errors.New(i18n.TN("delete.unseen", int(n), report.Count(n)) + ", " + i18n.TN("delete.unseen-left", len(r.Left)+r.More, report.Count(int64(len(r.Left)+r.More))))
	}
	// Whether anything is left is not known without a result.
	return errors.New(i18n.TN("delete.unseen", int(n), report.Count(n)))
}

// deleted takes the end of a deletion: what is gone leaves the table at once.
func (m model) deleted(msg deletedMsg) model {
	m.del.result, m.mode, m.del.off = msg.r, modeDeleted, 0
	for _, it := range msg.r.Gone {
		m.gone = append(m.gone[:len(m.gone):len(m.gone)], it.Given)
	}
	// All that was asked for is done, and what stays is told.
	m.marks = nil
	if m.cache != nil {
		clear(m.cache.rows)
		clear(m.cache.grown)
		clear(m.cache.inside)
		clear(m.cache.listed)
	}
	// The folder that is open can be gone, with one above it.
	for len(m.stack) > 1 && m.isGone(m.folderPath(m.dir())) {
		m.stack, m.inFiles = m.stack[:len(m.stack)-1], false
	}
	return m
}

// deleteKey handles a key while it deletes. It can be stopped, and nothing else.
func (m model) deleteKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	// The page with the result comes then, where q quits: nobody should be left without
	// knowing what is gone.
	case "esc", "q", "ctrl+c":
		m.del.stopping = true
		m.del.stop()
	}
	return m, nil
}

// deletedKey handles a key of the page with the result.
func (m model) deletedKey(k string) (tea.Model, tea.Cmd) {
	// One line has the place then.
	page := m.bodyHeight() - 1
	most := max(len(m.resultLines())-page, 0)
	switch k {
	case "up", "k":
		m.del.off = max(m.del.off-1, 0)
	case "down", "j":
		m.del.off = min(m.del.off+1, most)
	case "pgup":
		m.del.off = max(m.del.off-page, 0)
	case "pgdown", "space":
		m.del.off = min(m.del.off+page, most)
	case "home":
		m.del.off = 0
	case "end":
		m.del.off = most
	case "q":
		m.end()
		return m, tea.Quit
	case "esc", "enter", "left", "backspace":
		m.del = deletion{round: m.del.round + 1}
		m.mode = modeMain
		m.move(0, len(m.rows()))
		// The sizes of the folders above are those of before, so all is measured again,
		// while the table stays.
		cmd := m.measure(true)
		return m, cmd
	}
	return m, nil
}

// markedLine is the status line while something is marked.
func (m model) markedLine() string {
	t := m.th
	var sum int64
	for _, k := range m.marks {
		sum += k.disk
	}
	n := len(m.marks)
	line := " " + lipgloss.NewStyle().Bold(true).Foreground(t.Bad).Render(markSign+" "+i18n.TN("tui.marked", n, report.Count(int64(n)), units.Show(sum)))
	// The key line has the key as well, so this goes where there is no room.
	if next := Fg(t.Faint).Render("  ·  ") + Fg(t.Muted).Render(i18n.T("tui.marked-next")); ansi.StringWidth(line+next) < m.width {
		line += next
	}
	return line
}

// markSign stands before a marked entry, and markedIn before one with marked ones in it.
const markSign, markedIn = "✗", "•"

// sign is what stands before a row: that it is to be deleted, that it goes with a folder it
// is in, or that something in it is to be deleted.
func (m model) sign(r row) string {
	t := m.th
	if len(m.marks) == 0 {
		return " "
	}
	at := m.folderPath(m.dir())
	if !r.files {
		at = scan.Join(at, r.name)
	}
	switch one, ok := m.markOf(at); {
	case ok && one.path == at && !r.files:
		return Fg(t.Bad).Render(markSign)
	case ok:
		return Fg(t.Muted).Render(markSign)
	}
	for _, k := range m.marks {
		// The row of the files is for the files right in the folder.
		if r.files && k.file && k.path[:strings.LastIndexByte(k.path, '/')+1] == strings.TrimSuffix(at, "/")+"/" || !r.files && covers(at, k.path) {
			return Fg(t.Bad).Render(markedIn)
		}
	}
	return " "
}

// reviewRows is how many items the review shows at once: all but the title, the heads, the
// empty lines around them, and what is under the list.
func (m model) reviewRows() int { return max(m.bodyHeight()-4-m.tailRows(), 1) }

// tailRows is how many lines stand under the list of the review, whatever is selected: one for
// each disk, and on a narrow screen what the right side has on a wide one.
func (m model) tailRows() int {
	if m.del.plan == nil {
		return 1
	}
	n := max(len(m.backs(m.reviewWidth())), 1)
	if m.width < wide {
		n++
		if m.roomy() {
			n += pathRows
		}
		if m.del.plan.Unseen > 0 && m.roomy() {
			n++
		}
	}
	return n
}

// pathRows is how many lines the path of the selected one can take on a narrow screen.
const pathRows = 2

// roomy reports whether a narrow screen is high enough for more than the list needs.
func (m model) roomy() bool { return m.bodyHeight() >= 12 }

// backs says of each disk what comes back on it, in lines of a width.
func (m model) backs(w int) (lines []string) {
	for _, d := range m.del.plan.Disks {
		size, most := d.Back()
		if size.Why() == 0 && least(size) == 0 && len(m.del.plan.Disks) > 1 {
			continue
		}
		at, free := visible.Text(cmp.Or(d.Mount, d.Path)), units.Show(d.Before.Free)
		line, short := i18n.T("tui.comes-back", at, free, report.Size(size)), i18n.T("tui.back", at, report.Size(size))
		if most {
			line, short = i18n.T("tui.comes-back-most", at, free, report.Size(size)), i18n.T("tui.back-most", at, report.Size(size))
		}
		// The header has what is free, where there is room for it.
		if ansi.StringWidth(line) > w {
			line = short
		}
		lines = append(lines, line)
	}
	return lines
}

// reviewWidth is the width of the list of the review.
func (m model) reviewWidth() int {
	if m.width < wide {
		return m.width - 2
	}
	return m.width * 55 / 100
}

// reviewView is what is to be deleted: the list, the selected item beside it, and the line
// in which the word is typed.
func (m model) reviewView() string {
	t := m.th
	if m.del.err != nil {
		return m.page(m.failed(m.shown, m.del.err), "", m.keys())
	}
	h, lw := m.bodyHeight(), m.reviewWidth()
	left := m.reviewList(lw)
	body := make([]string, h)
	var right []string
	if m.width >= wide {
		right = m.reviewDetails(m.width-lw-6, h)
	}
	for i := range body {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body[i] = " " + l
		if m.width >= wide {
			body[i] = " " + fit(l, lw) + "  " + m.paneRule() + " " + r
		}
	}
	plan := m.del.plan
	status := ""
	switch {
	case plan == nil:
		so := report.Count(m.del.look.Inodes.Load()) + "  ·  " + units.Show(m.del.look.Disk.Load())
		status = Fg(t.Muted).Render(i18n.T("tui.reviewing", so))
	case len(plan.Going()) == 0:
		status = Fg(t.Warn).Render(i18n.T("tui.none-goes"))
	default:
		status = m.question(plan)
	}
	return m.page(body, " "+status, m.keys())
}

// question asks for the word, with what was typed of it. After a key that is no letter of it, it
// says which letters count, also where that takes the place of the question.
func (m model) question(plan *remove.Plan) string {
	t := m.th
	n := least(plan.Inodes())
	whole, short := i18n.TN("delete.ask", int(n), report.Count(n)), i18n.T("tui.ask")
	ask, hint := whole, ""
	fits := func(ask, hint string) bool { return ansi.StringWidth(ask+hint)+len(word)+2 <= m.width }
	if !fits(ask, "") {
		ask = short
	}
	if m.del.wrong {
		hint = "   " + i18n.T("tui.only-word")
		switch {
		case fits(ask, hint):
		case fits(short, hint):
			ask = short
		default:
			ask, hint = i18n.T("tui.only-word")+": ", ""
		}
	}
	// What is typed stands in the letters that are still to come.
	rest := word[len(m.del.typed):]
	return lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(ask) +
		lipgloss.NewStyle().Bold(true).Foreground(t.Bad).Render(m.del.typed) +
		Fg(t.Faint).Render(strings.Repeat("_", len(rest))) + Fg(t.Muted).Render(hint)
}

// reviewList is the items with their numbers, and what comes back.
func (m model) reviewList(w int) []string {
	t, plan := m.th, m.del.plan
	head := lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	title := lipgloss.NewStyle().Bold(true).Foreground(t.Ink)
	// The columns that have room, with the name last.
	const size, last = 7, 14
	withFreed, withLast := w >= 44, w >= 60
	columns := func(disk, freed, written, name string) string {
		line := "  " + disk + "  "
		if withFreed {
			line += freed + "  "
		}
		if withLast {
			line += written + "  "
		}
		return line + name
	}
	nameW := w - ansi.StringWidth(columns(strings.Repeat(" ", size), strings.Repeat(" ", size), strings.Repeat(" ", last), ""))
	heads := columns(head.Render(fitRight(i18n.T("col.disk"), size)), head.Render(fitRight(i18n.T("col.freed"), size)), head.Render(fit(i18n.T("col.last"), last)), head.Render(i18n.T("col.name")))
	shown := m.reviewRows()
	if plan == nil {
		// Measured again, the sizes are of now. Until then only the names are certain.
		n := len(m.marks)
		lines := []string{title.Render(i18n.TN("tui.review", n, report.Count(int64(n)))), "", heads}
		for i, k := range m.marks {
			if i == shown {
				break
			}
			blank := Fg(t.Faint).Render(fitRight("·", size))
			lines = append(lines, columns(blank, blank, strings.Repeat(" ", last), Fg(t.Muted).Render(report.Middle(visible.Exact(k.path), nameW))))
		}
		return lines
	}
	n, stay := len(plan.Going()), len(slices.DeleteFunc(slices.Clone(plan.Staying()), missing))
	top := title.Render(i18n.TN("tui.review", n, report.Count(int64(n))))
	if stay > 0 {
		top += Fg(t.Faint).Render("  ·  ") + lipgloss.NewStyle().Bold(true).Foreground(t.Warn).Render(i18n.TN("tui.staying", stay, report.Count(int64(stay))))
	}
	lines := []string{top, "", heads}
	off := scrolled(m.del.off, m.del.sel, shown)
	for i := off; i < min(off+shown, len(plan.Items)); i++ {
		it := plan.Items[i]
		c := t.Ink
		var line string
		switch {
		case it.Err != nil:
			// In place of its numbers, that it stays.
			stays := i18n.T("tui.stays")
			if missing(it) {
				stays = i18n.T("tui.vanished")
			}
			wide := ansi.StringWidth(columns(strings.Repeat(" ", size), strings.Repeat(" ", size), strings.Repeat(" ", last), "")) - 4
			line = "  " + Fg(t.Warn).Render(fit(stays, wide)) + "  " + Fg(t.Muted).Render(report.Middle(report.ItemName(it), nameW))
		case it.In != "":
			blank := strings.Repeat(" ", size)
			line = columns(blank, blank, strings.Repeat(" ", last), Fg(t.Muted).Render(report.Middle(report.ItemName(it), nameW)))
		default:
			if _, exact := it.Sizes.Disk.Exact(); !exact {
				c = t.Warn
			}
			name := report.ItemName(it)
			// One that a program uses says so in the list too.
			if len(it.Programs) > 0 {
				by := report.Opened(it.Programs)
				// The program alone where there is no room for more, and else the color.
				note := " " + i18n.T("delete.open", by)
				if nameW-ansi.StringWidth(note) < min(ansi.StringWidth(name), 12) {
					note = " (" + by + ")"
				}
				if room := nameW - ansi.StringWidth(note); room >= min(ansi.StringWidth(name), 12) {
					name = Fg(t.Ink).Render(report.Middle(name, room)) + Fg(t.Warn).Render(note)
				} else {
					name = Fg(t.Warn).Render(report.Middle(name, nameW))
				}
			} else {
				name = Fg(t.Ink).Render(report.Middle(name, nameW))
			}
			line = columns(Fg(c).Render(fitRight(report.Size(it.Sizes.Disk), size)), Fg(c).Render(fitRight(report.Freed(it), size)),
				Fg(t.Muted).Render(fit(report.When(it.Written, plan.At), last)), name)
		}
		if i == m.del.sel {
			line = highlight(Fg(t.Bad).Render("▌")+line[1:], t.Selected, w)
		}
		lines = append(lines, line)
	}
	if more := len(plan.Items) - off - shown; more > 0 {
		lines = append(lines, "  "+Fg(t.Muted).Render(i18n.TN("tui.more", more, report.Count(int64(more)))))
	} else {
		lines = append(lines, "")
	}
	// What each disk has then: more than one where the screen goes into others.
	if n > 0 {
		for _, l := range m.backs(w) {
			lines = append(lines, Fg(t.Muted).Render(fit(l, w)))
		}
	}
	// On a narrow screen this is all there is of the selected one.
	if m.width < wide {
		it := plan.Items[min(m.del.sel, len(plan.Items)-1)]
		text, style := m.itemSentence(it)
		lines = append(lines, style.Render(fit(text, w)))
		if plan.Unseen > 0 && m.roomy() {
			lines = append(lines, Fg(t.Muted).Render(fit(i18n.TN("now.refused", plan.Unseen, report.Count(int64(plan.Unseen))), w)))
		}
		// The list cuts a long path, and two can differ in what is cut.
		if at := report.ItemName(it); m.roomy() && ansi.StringWidth(at) > nameW {
			lines = append(lines, m.wholePath(at, w, pathRows)...)
		}
	}
	return lines
}

// wholePath is a path over as many lines as it takes, and at most n.
func (m model) wholePath(at string, w, n int) (lines []string) {
	if ansi.StringWidth(at) > n*w {
		at = report.Middle(at, n*w)
	}
	for _, l := range strings.Split(ansi.Hardwrap(at, w, true), "\n") {
		lines = append(lines, Fg(m.th.Muted).Render(l))
	}
	return lines[:min(len(lines), n)]
}

// missing reports whether something was gone before it was looked at.
func missing(it *remove.Item) bool { return errors.Is(it.Err, fs.ErrNotExist) }

// itemSentence says what matters most of an item.
func (m model) itemSentence(it *remove.Item) (string, lipgloss.Style) {
	t := m.th
	warn := Fg(t.Warn).Bold(true)
	switch {
	case missing(it):
		return i18n.T("tui.vanished-as"), Fg(t.Muted)
	case it.Err != nil:
		return i18n.T("tui.stays-as", report.Stays(it)), warn
	case it.In != "":
		return i18n.T("tui.goes-with", visible.Exact(it.In)), Fg(t.Muted)
	// The programs are in the list as well.
	case it.Fixed > 0:
		return report.Fixed(it), warn
	case it.Unread > 0:
		return i18n.TN("delete.unread", it.Unread, report.Count(int64(it.Unread))), warn
	case len(it.Programs) > 0:
		return i18n.T("tui.in-use", report.Opened(it.Programs)), warn
	}
	return i18n.T("tui.last-written", report.When(it.Written, m.del.plan.At)), Fg(t.Muted)
}

// reviewDetails is the selected item: what it is, its sizes, and the programs that use it.
func (m model) reviewDetails(w, h int) []string {
	t, plan := m.th, m.del.plan
	if plan == nil || len(plan.Items) == 0 {
		return nil
	}
	it := plan.Items[min(m.del.sel, len(plan.Items)-1)]
	title := lipgloss.NewStyle().Bold(true).Foreground(t.Ink)
	head := lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	name := visible.Exact(path.Base(it.Path))
	if it.Kind == remove.Folder && it.Err == nil {
		name += "/"
	}
	lines := []string{title.Render(fit(name, w))}
	text, style := m.itemSentence(it)
	said := strings.Split(ansi.Wordwrap(text, w, ""), "\n")
	if len(said) > 2 {
		said = []string{said[0], strings.Join(said[1:], " ")}
	}
	for i := range 2 {
		line := ""
		if i < len(said) {
			line = style.Render(fit(said[i], w))
		}
		lines = append(lines, line)
	}
	if it.Goes() {
		// All that is on the right ends in one column, which the names of programs move.
		const countW = 9
		end := barAt + 2
		for _, p := range it.Programs {
			end = max(end, 2+ansi.StringWidth(report.Opened([]remove.Program{p}))+countW)
		}
		end = min(end, w)
		number := func(label, value string, known bool) {
			c := t.Ink
			if !known {
				c = t.Warn
			}
			lines = append(lines, "  "+Fg(t.Muted).Render(fit(label, labelW))+Fg(c).Render(fitRight(value, end-labelW-2)))
		}
		exact := func(_ int64, ok bool) bool { return ok }
		items := report.Count(least(it.Sizes.Inodes))
		if !exact(it.Sizes.Inodes.Exact()) {
			items = "≥" + items
		}
		lines = append(lines, head.Render(fit(i18n.T("tui.measured-now"), w)))
		number(i18n.T("tui.disk"), report.Size(it.Sizes.Disk), exact(it.Sizes.Disk.Exact()))
		number(i18n.T("tui.length"), report.Size(it.Sizes.Apparent), exact(it.Sizes.Apparent.Exact()))
		number(i18n.T("tui.freed"), report.Freed(it), exact(it.Sizes.Freed.Exact()) && !it.Part())
		number(i18n.T("tui.items"), items, exact(it.Sizes.Inodes.Exact()))
		// Where the sentence says something else.
		if len(it.Programs) > 0 || it.Part() {
			number(i18n.T("tui.written-last"), report.When(it.Written, plan.At), true)
		}
		if len(it.Programs) > 0 {
			lines = append(lines, "", head.Render(fit(i18n.T("tui.programs"), w)))
			for i, p := range it.Programs {
				if len(lines) >= h-2 {
					lines = append(lines, "  "+Fg(t.Muted).Render(i18n.TN("tui.more", len(it.Programs)-i, report.Count(int64(len(it.Programs)-i)))))
					break
				}
				lines = append(lines, "  "+Fg(t.Ink).Render(fit(report.Opened([]remove.Program{p}), end-2-countW))+Fg(t.Muted).Render(fitRight(i18n.TN("tui.open-files", p.Files, report.Count(int64(p.Files))), countW)))
			}
		}
		if plan.Unseen > 0 && len(lines) < h-3 {
			lines = append(lines, "")
			for _, l := range strings.Split(ansi.Wordwrap(i18n.TN("now.refused", plan.Unseen, report.Count(int64(plan.Unseen))), w, ""), "\n") {
				lines = append(lines, Fg(t.Muted).Render(l))
			}
		}
	}
	// Whole, as the list cuts it.
	at := m.wholePath(visible.Exact(it.Path), w, 4)
	for len(lines) < h-len(at) {
		lines = append(lines, "")
	}
	return append(lines[:max(h-len(at), 0)], at...)
}

// deleteView is the screen while it deletes: one block in the middle, as while it measures.
func (m model) deleteView() string {
	t, p := m.th, m.del.progress
	whole := least(m.del.plan.Inodes())
	done := p.Items.Load()
	so := i18n.T("tui.deleted-so-far", report.Count(done), report.Count(whole), units.Show(p.Disk.Load()))
	if took := m.b.Now().Sub(m.del.since).Round(time.Second); took >= time.Second {
		so += "  ·  " + report.Ago(took)
	}
	w := min(m.width-8, 72)
	return m.middle([]string{
		lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(fit(i18n.T("tui.deleting"), w)),
		Fg(t.Muted).Render(fit(so, w)),
		t.Bar(w, whole, Part{done, t.Bad}),
		Fg(t.Muted).Render(report.Middle(visible.Text(p.Where()), w)),
	}, w)
}

// middle is a page with one block of lines in the middle of the screen, at one edge. Each
// centered on its own would jump about as the last line changes.
func (m model) middle(lines []string, w int) string {
	body := make([]string, m.bodyHeight())
	top := max((len(body)-len(lines))/2, 0)
	for i, l := range lines {
		if top+i < len(body) {
			body[top+i] = strings.Repeat(" ", (m.width-w)/2) + l
		}
	}
	return m.page(body, "", m.keys())
}

// deletedView is how it went. What does not fit is further down.
func (m model) deletedView() string {
	lines, h, status := m.resultLines(), m.bodyHeight(), ""
	if n := len(lines); n > h {
		h--
		off := min(m.del.off, n-h)
		lines = lines[off : off+h]
		status = " " + Fg(m.th.Muted).Render(i18n.T("tui.help.lines", off+1, off+h, n))
	}
	return m.page(lines, status, m.keys())
}

// mostTold is how many of each kind the page with the result lists. It is made anew for each
// key, and nobody reads ten thousand lines.
const mostTold = 1000

// resultLines is how it went, as `duxt delete` writes it.
func (m model) resultLines() (body []string) {
	var b strings.Builder
	report.RemoveTable{W: &b, Width: m.width - 2, Few: mostTold, Screen: true}.Result(m.del.plan, m.del.result)
	for i, l := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
		style := Fg(m.th.Ink)
		if i == 0 {
			style = style.Bold(true)
		}
		// A path is longer than a line at times, and has no space to end one at.
		for _, part := range strings.Split(ansi.Wrap(l, m.width-2, ""), "\n") {
			body = append(body, " "+style.Render(part))
		}
	}
	return body
}
