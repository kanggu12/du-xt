package report

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestALongPathIsCutInTheMiddle cuts paths of wide and narrow letters to
// widths from the least to the most: never wider than asked, the start and
// the end where they were, and "…" between them.
func TestALongPathIsCutInTheMiddle(t *testing.T) {
	paths := []string{
		strings.Repeat("가", 24),
		"k/" + strings.Repeat("가", 24),
		"/srv/backup/daily/" + strings.Repeat("나다", 12) + "/db",
		strings.Repeat("a", 100),
		"/srv/" + strings.Repeat("👨‍👩‍👧", 10) + "/x",
	}
	for _, p := range paths {
		for w := 0; w <= ansi.StringWidth(p)+1; w++ {
			got := Middle(p, w)
			if n := ansi.StringWidth(got); n > w {
				t.Errorf("Middle(%q, %d) is %d wide: %q", p, w, n, got)
			}
			if w < 5 || ansi.StringWidth(p) <= w {
				continue
			}
			start, end, ok := strings.Cut(got, "…")
			if !ok || !strings.HasPrefix(p, start) || !strings.HasSuffix(p, end) {
				t.Errorf("Middle(%q, %d) = %q", p, w, got)
			}
			// Only a wide letter across a cut leaves a cell empty.
			if n := ansi.StringWidth(got); n < w-2 {
				t.Errorf("Middle(%q, %d) is %d wide", p, w, n)
			}
		}
	}
}

// TestANameKeepsItsEndAndItsNote lays out long paths at every width: no line is wider
// than the terminal, and the last folder and the note stay while there is room.
func TestANameKeepsItsEndAndItsNote(t *testing.T) {
	columns := []column{{true, 0}, {true, 2}, {false, 1}}
	lines := []line{
		{[]string{"DISK", "ITEMS", "████"}, "NAME", ""},
		{[]string{"1.2G", "4,976,120", "██░░"}, "/srv/backup/daily/2026-12-14/db/main/base/16384/", " (new)"},
		{[]string{"4.0K", "1", "░░░░"}, "한글/폴더/이름/", ""},
	}
	for width := 1; width <= 90; width++ {
		var b strings.Builder
		lay(&b, width, columns, lines)
		out := b.String()
		for l := range strings.Lines(out) {
			if w := ansi.StringWidth(strings.TrimSuffix(l, "\n")); w > max(width, 6) {
				t.Errorf("%d wide at %d: %q", w, width, l)
			}
		}
		if width >= 24 && (!strings.Contains(out, "16384/ (new)\n") || !strings.Contains(out, "이름/\n")) {
			t.Errorf("at %d the end of a name is gone:\n%s", width, out)
		}
		// The bar leaves first, then the number.
		if strings.Contains(out, "████") && !strings.Contains(out, "4,976,120") {
			t.Errorf("at %d the bar stayed and the number left:\n%s", width, out)
		}
	}
	var b strings.Builder
	lay(&b, 0, columns, lines)
	if !strings.Contains(b.String(), "/srv/backup/daily/2026-12-14/db/main/base/16384/ (new)\n") {
		t.Errorf("cut with no limit:\n%s", b.String())
	}
}

// TestAShareReadsOnTheSideItIs writes shares near the least, none and all with the decimals
// they need, two at most.
func TestAShareReadsOnTheSideItIs(t *testing.T) {
	for _, c := range []struct {
		share, least float64
		want         string
	}{{79.7, 80, "79.7"}, {79.96, 80, "79.96"}, {80, 80, "80"}, {80.4, 80, "80"}, {97, 80, "97"}, {0.2, 0.5, "0.2"}, {99.97, 80, "99.97"}, {100, 100, "100"}, {79.9999999999, 80, "79.99"}, {80.0000001, 80.000001, "80"}, {80.0049, 80.0045, "80.01"}, {0, 0, "0"}, {99.9999997, 0, ">99.99"}, {0.0000001, 0, "<0.01"}, {99.9999, 99.99999, ">99.99"}} {
		if got := Share(c.share, c.least); got != c.want {
			t.Errorf("%v of %v: %s, want %s", c.share, c.least, got, c.want)
		}
	}
	for _, c := range []struct {
		part, whole int64
		want        string
	}{{0, 10, "0%"}, {10, 10, "100%"}, {1, 3, "33%"}, {1 << 30, 1<<30 + 3, ">99.99%"}, {3, 1 << 30, "<0.01%"}, {1e14 - 1, 1e14, ">99.99%"}, {997, 1000, "99.7%"}} {
		if got := Percent(c.part, c.whole); got != c.want {
			t.Errorf("%d of %d: %s, want %s", c.part, c.whole, got, c.want)
		}
	}
}
