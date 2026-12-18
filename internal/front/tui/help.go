package tui

import (
	"image/color"
	"math"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/version"
)

// logoW and logoH are the big logo's size in pixels: six rows of half blocks
// and thirteen cells, small enough to leave the keys on a short screen. A
// cell's half is a little taller than wide, so the disk is drawn a little
// wider than tall to look round.
const logoW, logoH = 13, 12

// bigLogo is the chip drawn large: a disk three quarters full, in the colors
// of the bars. The half is what was there, the quarter in the color of new
// space what is new, and the quiet quarter what is free: at this size a filled
// one reads better than an outline.
func (t Theme) bigLogo() []string {
	// Each pixel is 0 for nothing, 1 for the free quarter, 2 for the new one,
	// and 3 for the half that was there.
	px := make([][]int, logoH)
	rx, ry := float64(logoW)/2, float64(logoH)/2
	for y := range px {
		px[y] = make([]int, logoW)
		for x := range px[y] {
			dx, dy := float64(x)+0.5-rx, float64(y)+0.5-ry
			switch {
			case math.Hypot(dx/rx, dy/ry) > 1:
			case dx >= 0:
				px[y][x] = 3
			case dy >= 0:
				px[y][x] = 2
			default:
				px[y][x] = 1
			}
		}
	}
	colors := []color.Color{nil, t.Rule, t.Mark, t.Ink}
	lines := make([]string, logoH/2)
	for row := range lines {
		var b strings.Builder
		for x := range logoW {
			top, bottom := px[2*row][x], px[2*row+1][x]
			s := lipgloss.NewStyle()
			ch := " "
			switch {
			case top == 0 && bottom == 0:
			case top == bottom:
				ch, s = "█", s.Foreground(colors[top])
			case bottom == 0:
				ch, s = "▀", s.Foreground(colors[top])
			case top == 0:
				ch, s = "▄", s.Foreground(colors[bottom])
			default:
				// Two colors in one cell: the top as the letter, the bottom
				// behind it.
				ch, s = "▀", s.Foreground(colors[top]).Background(colors[bottom])
			}
			b.WriteString(s.Render(ch))
		}
		lines[row] = b.String()
	}
	return lines
}

// helpLines are the lines of the help screen: the logo and what duxt is, the
// keys with the command that shows the same, then what the numbers are.
func (m model) helpLines() []string {
	t := m.th
	head := lipgloss.NewStyle().Bold(true).Foreground(t.Muted)
	logo := t.bigLogo()
	beside := []string{"", "", lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render("duxt") + "  " + Fg(t.Muted).Render(version.Short())}
	// Beside the logo, in as many lines as it takes: on a narrow screen they go on below it.
	for l := range strings.SplitSeq(ansi.Wordwrap(i18n.T("tui.about"), max(m.width-logoW-6, 20), ""), "\n") {
		beside = append(beside, Fg(t.Ink).Render(l))
	}
	var lines []string
	for i := range max(len(logo), len(beside)) {
		l, b := strings.Repeat(" ", logoW), ""
		if i < len(logo) {
			l = logo[i]
		}
		if i < len(beside) {
			b = beside[i]
		}
		lines = append(lines, " "+l+"   "+b)
	}
	lines = append(lines, "", " "+head.Render(i18n.T("tui.help.keys")))
	keys := [][3]string{
		{"↑ ↓", i18n.T("tui.help.select"), ""},
		{"pgup pgdn", i18n.T("tui.help.page"), ""},
		{"home end", i18n.T("tui.help.ends"), ""},
		{"→ ⏎", i18n.T("tui.help.open"), "duxt FOLDER"},
		{"← ⌫", i18n.T("tui.help.up"), ""},
		{"s", i18n.T("tui.help.sort"), ""},
		{"d", i18n.T("tui.help.mark"), ""},
		{"c", i18n.T("tui.help.review"), "duxt delete PATH"},
		{"n", i18n.T("tui.help.now"), "duxt now FOLDER"},
		{"r", i18n.T("tui.help.again"), ""},
		{"esc", i18n.T("tui.help.back"), ""},
		{"q", i18n.T("tui.help.quit"), ""},
	}
	if m.readOnly {
		keys = slices.DeleteFunc(keys, func(k [3]string) bool { return k[0] == "d" || k[0] == "c" })
	}
	// The keys as caps, as in the key line, then what they do and the
	// command that shows the same.
	cap := lipgloss.NewStyle().Background(t.Key).Foreground(t.Ink).Bold(true).Padding(0, 1)
	// All as wide as the widest, or the rows make a staircase.
	widest := 0
	for _, k := range keys {
		widest = max(widest, ansi.StringWidth(k[0]))
	}
	// What does not fit in a line goes on in the next.
	said := func(text string) []string {
		return strings.Split(ansi.Wordwrap(text, max(m.width-3-16-1, 20), ""), "\n")
	}
	for _, k := range keys {
		name := "   " + fit(cap.Render(fit(k[0], widest)), 16)
		// The commands have a column of their own, where there is room for it.
		if k[2] != "" && 3+16+44+ansi.StringWidth(k[2]) < m.width {
			lines = append(lines, name+Fg(t.Ink).Render(fit(k[1], 44))+Fg(t.Muted).Render(k[2]))
			continue
		}
		for _, l := range said(k[1]) {
			lines = append(lines, name+Fg(t.Ink).Render(l))
			name = strings.Repeat(" ", 3+16)
		}
	}
	lines = append(lines, "", " "+head.Render(i18n.T("tui.help.numbers")))
	words := [][2]string{
		{i18n.T("col.disk"), i18n.T("tui.help.disk")},
		{i18n.T("tui.col.new"), i18n.T("tui.help.new")},
		{i18n.T("tui.written"), i18n.T("tui.help.written")},
		{i18n.T("tui.freed"), i18n.T("tui.help.freed")},
		{"≥", i18n.T("tui.help.least")},
		{"~", i18n.T("tui.help.unknown")},
		{i18n.T("tui.help.full-word"), i18n.T("tui.help.full")},
	}
	if !m.readOnly {
		words = append(words, [2]string{markSign + " " + markedIn, i18n.T("tui.help.signs")})
	}
	watch := [][2]string{
		{i18n.T("col.grew"), i18n.T("tui.help.grew")},
		{i18n.T("col.by"), i18n.T("tui.help.by")},
		{i18n.T("now.new"), i18n.T("tui.help.made")},
		{"≥", i18n.T("tui.help.first-seen")},
	}
	explain := func(words [][2]string) {
		for _, w := range words {
			name := "   " + lipgloss.NewStyle().Bold(true).Foreground(t.Ink).Render(fit(w[0], 16))
			for _, l := range said(w[1]) {
				lines = append(lines, name+Fg(t.Ink).Render(l))
				name = strings.Repeat(" ", 3+16)
			}
		}
	}
	explain(words)
	lines = append(lines, "", " "+head.Render(i18n.T("tui.help.watch")))
	explain(watch)
	lines = append(lines, "")
	for _, l := range strings.Split(ansi.Wordwrap(i18n.T("tui.help.same"), max(m.width-2, 20), ""), "\n") {
		lines = append(lines, " "+Fg(t.Muted).Render(l))
	}
	return lines
}

// helpView shows the help, scrolled to helpOff when it does not fit.
func (m model) helpView() string {
	lines := m.helpLines()
	h := m.bodyHeight()
	status := ""
	if len(lines) > h {
		h--
		off := min(m.helpOff, len(lines)-h)
		lines = lines[off : off+h]
		status = " " + Fg(m.th.Muted).Render(i18n.T("tui.help.lines", off+1, off+h, len(m.helpLines())))
	}
	return m.page(lines, status, m.keys())
}

// helpScroll moves the help by n lines, within it.
func (m *model) helpScroll(n int) {
	most := max(len(m.helpLines())-(m.bodyHeight()-1), 0)
	m.helpOff = min(max(m.helpOff+n, 0), most)
}

// small is the line shown when the screen is too small for anything else,
// cut to the width it has.
func (m model) small() string {
	return ansi.Truncate(" "+Fg(m.th.Muted).Render(i18n.T("tui.small")), m.width, "")
}
