package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// look is what one look of the now screen found, for the list of looks.
type look struct {
	at   time.Time
	grew int64
	took time.Duration
}

// mostLooks is how many looks the now screen keeps: more than any screen
// shows.
const mostLooks = 60

// nowView is what grows the disk now: the files of the last look, as `duxt
// now` shows them, and under them each look so far, the latest first.
func (m model) nowView() string {
	t := m.th
	h := m.bodyHeight()
	var body []string
	switch {
	case m.watchErr != nil:
		body = m.failed(m.shown, m.watchErr)
	case m.watch == nil:
		// The disk is watched, and not the folder alone.
		disk := m.shown
		if m.diskOK && m.disk.Mount != "" {
			disk = m.disk.Mount
		}
		body = []string{" " + Fg(t.Muted).Render(i18n.T("tui.watching", visible.Text(disk), report.Ago(watchFor)))}
	default:
		// The files take what they need, and leave the looks a title and a few
		// rows. What does not fit is said in a line of its own, so there are as
		// many rows as fit with it.
		looks := min(len(m.looks), 3) + 2
		for rows := h; rows >= 3; rows-- {
			if body = m.lookTable(rows); len(body) <= h-looks {
				break
			}
		}
	}
	if room := h - len(body) - 2; room >= 2 && len(m.looks) > 0 {
		body = append(body, "")
		body = append(body, m.looksList(room)...)
	}
	status := ""
	if m.watchErr == nil {
		status = " " + Fg(t.Muted).Render(i18n.T("tui.now-every", report.Ago(watchFor)))
	}
	return m.page(body, status, m.keys())
}

// lookTable is the last look as `duxt now` writes it, with so many rows of files.
func (m model) lookTable(rows int) []string {
	t := m.th
	var b strings.Builder
	report.NowTable{W: &b, Width: m.width - 2, Rows: rows, Paint: func(p report.Part, s string) string {
		switch p {
		case report.Head:
			return lipgloss.NewStyle().Bold(true).Foreground(t.Muted).Render(s)
		case report.Grew:
			return Fg(t.Mark).Render(s)
		case report.Note:
			return Fg(t.Muted).Render(s)
		}
		return Fg(t.Ink).Render(s)
	}}.Add(m.watch)
	var body []string
	for i, l := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
		// The sentences come without a color of their own, and go on in another line
		// where they are too long.
		if strings.Contains(l, "\x1b[") {
			body = append(body, " "+l)
			continue
		}
		style := Fg(t.Ink)
		if i == 0 {
			style = style.Bold(true)
		}
		for _, part := range strings.Split(ansi.Wordwrap(l, m.width-2, ""), "\n") {
			body = append(body, " "+style.Render(part))
		}
	}
	return body
}

// looksList is each look so far in n lines with its title, the latest first,
// with bars on one scale: the most a look grew.
func (m model) looksList(n int) []string {
	t := m.th
	most := int64(0)
	for _, l := range m.looks {
		most = max(most, l.grew)
	}
	head := lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	// With nothing grown there is no scale to name.
	title := i18n.T("tui.looks-none")
	if most > 0 {
		title = i18n.T("tui.looks", units.Show(most))
	}
	lines := []string{" " + head.Render(title)}
	for i := len(m.looks) - 1; i >= 0 && len(lines) < n; i-- {
		l := m.looks[i]
		rate := ""
		// A rate only for a look the disk grew in.
		if s := l.took.Seconds(); s > 0 && l.grew > 0 {
			rate = i18n.T("tui.rate", units.Show(int64(float64(l.grew)/s)))
		}
		grew := Fg(t.Faint).Render(fitRight("-", 7))
		switch {
		case l.grew > 0:
			grew = Fg(t.Mark).Render(fitRight("+"+units.Show(l.grew), 7))
		case l.grew < 0:
			grew = Fg(t.Muted).Render(fitRight("-"+units.Show(-l.grew), 7))
		}
		lines = append(lines, "   "+Fg(t.Muted).Render(l.at.Format("15:04:05"))+"  "+grew+"  "+
			t.Bar(min(30, max(m.width-40, 6)), most, Part{l.grew, t.Mark})+"  "+Fg(t.Muted).Render(rate))
	}
	return lines
}
