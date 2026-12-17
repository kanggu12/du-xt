package report

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// column is one column of a table, all but the last, which is the name.
type column struct {
	// number is set for what lines up on the right.
	number bool
	// leaves is the order in which the columns leave a table that is too wide, the
	// lowest first. One with 0 stays.
	leaves int
}

// line is one line of a table. note stands behind the name.
type line struct {
	cells      []string
	name, note string
}

// Part is what a piece of a table is, for painting it.
type Part int

const (
	Plain Part = iota // a number or a name
	Head              // the name of a column
	Grew              // how much something grew
	Note              // a note behind a name, or a line about what was left out
)

// Paint puts colors around a piece of text. nil leaves it as it is.
type Paint func(Part, string) string

// on paints a text.
func (p Paint) on(part Part, s string) string {
	if p == nil || s == "" {
		return s
	}
	return p(part, s)
}

// leastName is the room that the names have at least, while there is a column that can
// leave. The name is what people look for, and a size of nothing helps nobody.
const leastName = 24

// lay writes the lines of a table, each column as wide as its widest cell. width is that
// of the terminal, and 0 is no limit. A name that does not fit loses its middle: its end
// says which one it is.
func lay(w io.Writer, width int, columns []column, lines []line) {
	layPainted(w, width, columns, lines, nil)
}

// layPainted is lay with colors. The first line is the heads, and the first column what
// grew.
func layPainted(w io.Writer, width int, columns []column, lines []line, paint Paint) {
	layAs(w, width, columns, lines, paint, false)
}

// layWhole is lay with every name whole, however long: two that differ in the middle would look
// the same. Columns leave a narrow terminal all the same.
func layWhole(w io.Writer, width int, columns []column, lines []line) {
	layAs(w, width, columns, lines, nil, true)
}

// layShown is lay that tells which columns are there: those that left a narrow terminal
// are not.
func layShown(w io.Writer, width int, columns []column, lines []line) []bool {
	widths := layAs(w, width, columns, lines, nil, false)
	shown := make([]bool, len(widths))
	for i, n := range widths {
		shown[i] = n > 0
	}
	return shown
}

// layAs does it. whole leaves the names as they are. It returns the widths of the columns,
// 0 for one that left.
func layAs(w io.Writer, width int, columns []column, lines []line, paint Paint, whole bool) []int {
	widths, names := make([]int, len(columns)), 0
	for _, l := range lines {
		for i, c := range l.cells {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
		names = max(names, ansi.StringWidth(l.name)+ansi.StringWidth(l.note))
	}
	// Two cells stand behind each column that is there.
	room := func() int {
		left := width
		for _, n := range widths {
			if n > 0 {
				left -= n + 2
			}
		}
		return left
	}
	for width > 0 && room() < min(names, leastName) {
		next := -1
		for i, c := range columns {
			if c.leaves > 0 && widths[i] > 0 && (next < 0 || c.leaves < columns[next].leaves) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		widths[next] = 0
	}
	for at, l := range lines {
		rest := Plain
		if at == 0 {
			rest = Head
		}
		var b strings.Builder
		for i, c := range l.cells {
			if widths[i] == 0 {
				continue
			}
			// A Korean letter takes two cells, which Printf does not know.
			pad := strings.Repeat(" ", widths[i]-ansi.StringWidth(c))
			if columns[i].number {
				c = pad + c
			} else {
				c += pad
			}
			part := rest
			if i == 0 && at > 0 {
				part = Grew
			}
			b.WriteString(paint.on(part, c) + "  ")
		}
		name, note := l.name, l.note
		if n := room(); width > 0 && !whole && ansi.StringWidth(name+note) > n {
			// The note is short, and says something of its own. It leaves where
			// the name would have no room beside it.
			if left := n - ansi.StringWidth(note); left >= 8 {
				name = Middle(name, left)
			} else {
				name, note = Middle(name, n), ""
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String()+paint.on(rest, name)+paint.on(Note, note), " "))
	}
	return widths
}

// Middle shortens a path to w cells by cutting its middle, where the folders between the
// start and the name are least needed.
func Middle(s string, w int) string {
	// Short enough, or too narrow to cut in two: the end is cut.
	if ansi.StringWidth(s) <= w || w < 5 {
		return ansi.Truncate(s, max(w, 0), "…")
	}
	// A third of the cells for the start, the rest for the end, and one for
	// the "…". Everything is counted in cells: a letter of Hangul is two.
	head := (w - 1) / 3
	tail := w - 1 - head
	start := ansi.Truncate(s, head, "")
	// The end keeps the last cells: what is dropped is the width less them.
	cut := ansi.StringWidth(s) - tail
	end := ansi.TruncateLeft(s, cut, "")
	// A wide letter across the cut is kept whole, so one cell more goes.
	if ansi.StringWidth(end) > tail {
		end = ansi.TruncateLeft(s, cut+1, "")
	}
	return start + "…" + end
}

// barWidth is the width of the bar that shows a folder's share.
const barWidth = 16

// share shows part of whole as a bar and as a percentage, in two cells.
func share(part, whole int64) (bar, percent string) {
	if whole <= 0 {
		return "", ""
	}
	of := float64(part) / float64(whole)
	full := min(int(of*barWidth+0.5), barWidth)
	return strings.Repeat("█", full) + strings.Repeat("░", barWidth-full), fmt.Sprintf("%.0f%%", of*100)
}

// Percent is part of whole, as Share writes it, with the sign.
func Percent(part, whole int64) string { return Share(Of(part, whole), 0) + "%" }

// Of is part of whole in percent. A part that is neither none nor all is neither, also where
// the division of large numbers rounds it to one of them.
func Of(part, whole int64) float64 {
	of := float64(part) * 100 / float64(whole)
	switch {
	case part == 0:
		return 0
	case part >= whole:
		return 100
	}
	return min(max(of, math.SmallestNonzeroFloat64), math.Nextafter(100, 0))
}

// Share writes a share in percent: whole, or with one or two decimals where that takes for it
// to read as neither none nor all where it is neither, and not as the other side of least, as
// 79.7 below 80 and 99.97 of nearly all. Past two decimals it is cut toward its side of least,
// and one that is still none or all is written as below 0.01 or above 99.99. A least of 0 has no
// side.
func Share(share, least float64) string {
	for decimals := range 3 {
		text := strconv.FormatFloat(share, 'f', decimals, 64)
		shown, _ := strconv.ParseFloat(text, 64)
		if (shown < least) == (share < least) && (shown == 0) == (share == 0) && (shown == 100) == (share == 100) {
			return text
		}
	}
	switch {
	case share < 0.01:
		return "<0.01"
	case share > 99.99:
		return ">99.99"
	case share < least:
		return strconv.FormatFloat(math.Floor(share*100)/100, 'f', 2, 64)
	}
	return strconv.FormatFloat(math.Ceil(share*100)/100, 'f', 2, 64)
}

// without drops a column from a table.
func without(i int, columns []column, lines []line) []column {
	for j := range lines {
		lines[j].cells = slices.Delete(lines[j].cells, i, i+1)
	}
	return slices.Delete(columns, i, i+1)
}
