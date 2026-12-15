package tui

import (
	"strings"
	"time"

	"charm.land/lipgloss/v2"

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
		body = []string{" " + Fg(t.Bad).Render(visible.Text(m.watchErr.Error()))}
	case m.watch == nil:
		body = []string{" " + Fg(t.Muted).Render(i18n.T("tui.watching", visible.Text(m.top), report.Ago(watchFor)))}
	default:
		// The files take what they need, and leave the looks some rows.
		rows := max(h-12-min(len(m.looks), 6), 3)
		var b strings.Builder
		report.NowTable{W: &b, Width: m.width - 2, Rows: rows}.Add(m.watch)
		for i, l := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			style := Fg(t.Ink)
			if i == 0 {
				style = lipgloss.NewStyle().Bold(true).Foreground(t.Ink)
			}
			body = append(body, " "+style.Render(l))
		}
	}
	if room := h - len(body) - 2; room >= 2 && len(m.looks) > 0 {
		body = append(body, "")
		body = append(body, m.looksList(room)...)
	}
	status := " " + Fg(t.Muted).Render(i18n.T("tui.now-every", report.Ago(watchFor)))
	return m.page(body, status, m.keys())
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
	lines := []string{" " + head.Render(i18n.T("tui.looks", units.Show(most)))}
	for i := len(m.looks) - 1; i >= 0 && len(lines) < n; i-- {
		l := m.looks[i]
		rate := ""
		// A rate only for a look the disk grew in, as the column before it:
		// a disk that shrank says so with its "-".
		if s := l.took.Seconds(); s > 0 && l.grew > 0 {
			rate = i18n.T("tui.rate", units.Show(int64(float64(l.grew)/s)))
		}
		grew := Fg(t.Faint).Render(fitRight("-", 7))
		if l.grew > 0 {
			grew = Fg(t.Mark).Render(fitRight("+"+units.Show(l.grew), 7))
		}
		lines = append(lines, "   "+Fg(t.Muted).Render(l.at.Format("15:04:05"))+"  "+grew+"  "+
			t.Bar(min(30, max(m.width-40, 6)), most, Part{l.grew, t.Mark})+"  "+Fg(t.Muted).Render(rate))
	}
	return lines
}
