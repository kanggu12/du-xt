package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// Theme is one set of colors, for a dark or a light terminal. Surfaces stay
// without color; color says what something means: Mark is what was made
// lately, and the name's chip, Written the older files written to, Warn what
// could not be read, Bad a disk about to be full. Mark is a sky blue, apart
// from the siblings' teal, violet and amber, and from Bad's red, which it
// often stands beside.
type Theme struct {
	Dark bool
	// Ink and Muted are the two levels of text, Faint the dots between pieces
	// of text, and Rule the lines between parts of the screen.
	Ink, Muted, Faint, Rule color.Color
	// Mark is duxt's color: new space, and the chip.
	Mark color.Color
	// Written is the older files written to lately, which grew by anything up
	// to their size: Mark's hue, quieter.
	Written color.Color
	// Warn is a size that is only the least it can be, Bad a disk that fills
	// within a day.
	Warn, Bad color.Color
	// Selected is the background of the selected row, Key the keycaps', and
	// Track the empty part of a bar.
	Selected, Key, Track color.Color
	// empty is the letter of the empty part of a bar: the one of the other parts in a color of
	// its own, or another letter where the terminal has few colors.
	empty string
}

// NewTheme returns the theme for a dark or a light background.
func NewTheme(dark bool) Theme {
	ld := lipgloss.LightDark(dark)
	return Theme{
		Dark:     dark,
		Ink:      ld(lipgloss.Color("#16181D"), lipgloss.Color("#E6E8EC")),
		Muted:    ld(lipgloss.Color("#5C6370"), lipgloss.Color("#9BA2AE")),
		Faint:    ld(lipgloss.Color("#8B929E"), lipgloss.Color("#6A717D")),
		Rule:     ld(lipgloss.Color("#D9DDE3"), lipgloss.Color("#30353D")),
		Mark:     ld(lipgloss.Color("#0369A1"), lipgloss.Color("#4FB3FF")),
		Written:  ld(lipgloss.Color("#5B7A93"), lipgloss.Color("#7F9BB3")),
		Warn:     ld(lipgloss.Color("#A16207"), lipgloss.Color("#F2C14E")),
		Bad:      ld(lipgloss.Color("#C8323C"), lipgloss.Color("#FF6B6B")),
		Selected: ld(lipgloss.Color("#EDF1F5"), lipgloss.Color("#23272E")),
		Key:      ld(lipgloss.Color("#ECEEF1"), lipgloss.Color("#2A2D34")),
		Track:    ld(lipgloss.Color("#E6E8EC"), lipgloss.Color("#2B2E35")),
		empty:    "■",
	}
}

// In is the theme for a terminal with so many colors. With 16 the nearest ones to those above
// would be the same for names, sizes and what is new, so they are named here, and text has the
// color that the terminal gives it. Without any, a bar is told by its letters.
func (t Theme) In(p colorprofile.Profile) Theme {
	if p == colorprofile.Unknown || p >= colorprofile.ANSI256 {
		return t
	}
	ld := lipgloss.LightDark(t.Dark)
	gray := lipgloss.Color("8")
	t.Ink, t.Faint, t.Track, t.empty = lipgloss.NoColor{}, gray, gray, "·"
	t.Muted = ld(gray, lipgloss.Color("7"))
	t.Rule = ld(lipgloss.Color("7"), gray)
	t.Mark = ld(lipgloss.Color("4"), lipgloss.Color("12"))
	t.Written = lipgloss.Color("6")
	t.Warn = ld(lipgloss.Color("3"), lipgloss.Color("11"))
	t.Bad = ld(lipgloss.Color("1"), lipgloss.Color("9"))
	t.Selected = ld(lipgloss.Color("7"), lipgloss.Color("0"))
	t.Key = ld(lipgloss.Color("7"), gray)
	return t
}

// Fg is a style with a foreground color.
func Fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// chipMark is the chip: a disk three quarters full, as the charts of disk
// use draw it, in one cell. The logo is the same disk drawn large.
const chipMark = "◕"

// Chip is the name in the header with its mark.
func (t Theme) Chip(name string) string {
	return Fg(t.Mark).Render(chipMark) + " " + lipgloss.NewStyle().Foreground(t.Ink).Bold(true).Render(name)
}

// KeyCap draws a key as a small cap followed by what it does.
func (t Theme) KeyCap(key, label string) string {
	k := lipgloss.NewStyle().Background(t.Key).Foreground(t.Ink).Bold(true).Padding(0, 1).Render(key)
	return k + " " + Fg(t.Muted).Render(label)
}

// Part is one part of a bar: its value and its color.
type Part struct {
	Value int64
	Color color.Color
}

// Bar draws parts of a whole as one bar w cells wide: each part takes the
// cells nearest its share, and the rest is the track. A part too small for
// half a cell takes none, as it is on that scale.
func (t Theme) Bar(w int, whole int64, parts ...Part) string {
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	used, sum := 0, int64(0)
	for _, p := range parts {
		if p.Value <= 0 || whole <= 0 {
			continue
		}
		sum += p.Value
		// Where this part ends, from the parts so far, so that rounding
		// does not add up across parts.
		end := min(int(float64(min(sum, whole))/float64(whole)*float64(w)+0.5), w)
		if end > used {
			b.WriteString(Fg(p.Color).Render(strings.Repeat("■", end-used)))
			used = end
		}
	}
	if used < w {
		b.WriteString(Fg(t.Track).Render(strings.Repeat(t.empty, w-used)))
	}
	return b.String()
}

// fit pads or cuts a line of styled text to exactly w cells. A letter two
// cells wide that does not fit leaves one cell short, which is padded too.
func fit(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// fitRight puts text at the right of w cells.
func fitRight(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + s
}
