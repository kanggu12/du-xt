package tui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/version"
)

// screens are the states of the screen, as the keys that reach them.
var screens = map[string][]string{
	"main":          nil,
	"second row":    {"down"},
	"last row":      {"end"},
	"open":          {"right"},
	"open deeper":   {"right", "right", "right"},
	"back":          {"right", "left"},
	"by new":        {"s"},
	"by name":       {"s", "s"},
	"now":           {"n"},
	"now and looks": {"n", "wait", "wait", "wait", "wait", "wait", "wait", "wait", "wait", "wait"},
	"now and back":  {"n", "esc"},
	"help":          {"?"},
	"help scrolled": {"?", "pgdown", "down"},
	"scan again":    {"r"},
	"marks":         {"d", "down", "down", "d"},
	"files":         {"end", "up", "up", "right"},
	"a file marked": {"end", "up", "up", "right", "d", "down"},
	"in a mark":     {"d", "right"},
	"review":        {"d", "down", "down", "d", "c"},
	"what stays":    {"d", "down", "down", "d", "c", "down", "y"},
	"the word":      {"end", "up", "up", "up", "up", "up", "d", "c", "y", "e", "s"},
	"deleted":       {"end", "up", "up", "up", "up", "up", "d", "c", "y", "e", "s", "enter"},
	"less":          {"d", "c", "y", "e", "s", "enter", "esc"},
}

// frameOf draws one frame of the demo.
func frameOf(t *testing.T, w, h int, dark bool, keys []string) string {
	t.Helper()
	frame, err := Snapshot(NewDemo(), "/srv", w, h, dark, false, keys)
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

// TestEveryScreenFits draws every screen at many sizes, in both languages and
// both themes, and checks what each frame must be: exactly the screen's size,
// the header on a whole rule, the rule's ┬ above the line between the panes,
// and the name and the way out always there.
func TestEveryScreenFits(t *testing.T) {
	defer i18n.Set(i18n.English)
	sizes := [][2]int{{40, 12}, {40, 14}, {52, 16}, {64, 16}, {80, 24}, {99, 24}, {100, 24}, {120, 32}, {160, 40}, {160, 14}}
	for _, lang := range []i18n.Lang{i18n.English, i18n.Korean} {
		i18n.Set(lang)
		for name, keys := range screens {
			for _, size := range sizes {
				for _, dark := range []bool{true, false} {
					w, h := size[0], size[1]
					frame := frameOf(t, w, h, dark, keys)
					where := func(format string, args ...any) {
						t.Helper()
						t.Errorf("%v %s %dx%d dark=%v: "+format, append([]any{lang, name, w, h, dark}, args...)...)
					}
					lines := strings.Split(frame, "\n")
					if len(lines) != h {
						where("%d lines", len(lines))
						continue
					}
					for i, l := range lines {
						if n := ansi.StringWidth(l); n != w {
							where("line %d is %d wide: %q", i, n, ansi.Strip(l))
						}
					}
					plain := make([]string, h)
					for i, l := range lines {
						plain[i] = ansi.Strip(l)
					}
					if !strings.Contains(plain[0], "◕ duxt") {
						where("no name in the header: %q", plain[0])
					}
					rule := []rune(strings.TrimRight(plain[1], " "))
					if len(rule) != w-1 || rule[0] != ' ' || strings.Trim(string(rule[1:]), "─┬") != "" {
						where("the rule under the header is not whole: %q", plain[1])
					}
					// Every ┬ has the line between the panes under it, and that
					// line a ┬ over it, in the same column of cells.
					if over, under := cellsOf(plain[1], '┬'), cellsOf(plain[2], '│'); !slices.Equal(over, under) {
						where("┬ at %v, │ at %v", over, under)
					}
					// The two sides of the header stand apart, more than the
					// pieces of one side.
					if g := headerSides.FindStringSubmatch(plain[0]); g != nil && len(g[1]) < headerGap {
						where("%d cells between the sides of %q", len(g[1]), plain[0])
					}
					// Nothing touches the right edge: the header and its rule
					// keep a cell there, and so does the body.
					for i, l := range plain[:h-2] {
						if !strings.HasSuffix(l, " ") {
							where("line %d reaches the edge: %q", i, l)
						}
					}
					if !strings.Contains(plain[h-1], "q") {
						where("no way out on the key line: %q", plain[h-1])
					}
				}
			}
		}
	}
}

// headerSides finds the cells before the first piece of the header's right
// side, in either language.
var headerSides = regexp.MustCompile(`\S( +)(\S+ free|\+\S+/s|full in |\S+ 남음|\+\S+/초|\S+ 뒤 가득)`)

// cellsOf are the columns of cells where a letter is in a line.
func cellsOf(line string, letter rune) []int {
	var list []int
	col := 0
	for _, r := range line {
		if r == letter {
			list = append(list, col)
		}
		col += ansi.StringWidth(string(r))
	}
	return list
}

// TestTheTimeUntilFullIsSoon works out the header's "full in" for a
// small disk and a big one: a time within a year, and none past it, where
// the hours no longer fit in a Duration.
func TestTheTimeUntilFullIsSoon(t *testing.T) {
	cases := []struct {
		free int64
		rate float64
		want time.Duration
		ok   bool
	}{
		{100 << 20, 1 << 20, 100 * time.Second, true},
		{86400<<20 + 1<<30, 1 << 20, 0, false},
		{200 << 30, 409.6, 0, false},
		{10 << 40, 800, 0, false},
		{1 << 62, 1, 0, false},
		{1 << 30, 0, 0, false},
	}
	for _, c := range cases {
		got, ok := fullIn(c.free, c.rate)
		if ok != c.ok || got != c.want {
			t.Errorf("fullIn(%d, %g) = %v, %v; want %v, %v", c.free, c.rate, got, ok, c.want, c.ok)
		}
	}
}

// TestASmallScreenSaysSo draws screens too small for anything else.
func TestASmallScreenSaysSo(t *testing.T) {
	for _, size := range [][2]int{{39, 30}, {120, 11}, {20, 5}, {1, 1}} {
		frame := frameOf(t, size[0], size[1], true, nil)
		lines := strings.Split(frame, "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) != size[0] {
				t.Errorf("%v: a line %d wide", size, ansi.StringWidth(l))
			}
		}
		if size[0] >= 30 && !strings.Contains(ansi.Strip(lines[0]), "40×12") {
			t.Errorf("%v: %q", size, ansi.Strip(lines[0]))
		}
	}
}

// sgr finds the color of each cell of a line.
var sgr = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// colored is the color, as the escape sequence gives it, of each ■ of a line,
// in order.
func colored(line string) []string {
	var cells []string
	color := ""
	for len(line) > 0 {
		if loc := sgr.FindStringSubmatchIndex(line); loc != nil && loc[0] == 0 {
			color = line[loc[2]:loc[3]]
			line = line[loc[1]:]
			continue
		}
		r := []rune(line)[0]
		if r == '■' {
			cells = append(cells, color)
		}
		line = line[len(string(r)):]
	}
	return cells
}

// filled counts the cells of a bar that are not its track.
func filled(t *testing.T, th Theme, bar []string) int {
	t.Helper()
	track := colored(th.Bar(1, 1))[0]
	n := 0
	for _, c := range bar {
		if c != track {
			n++
		}
	}
	return n
}

// TestTheBarsOfTheTableShareOneScale reads the bars of the table: each is its
// folder's share of the open folder, on the same width.
func TestTheBarsOfTheTableShareOneScale(t *testing.T) {
	m := screen(t, 120, 40)
	th := m.th
	rows := m.rows()
	whole := least(m.res.Tree.Sizes(m.dir()).Disk)
	lines := m.leftPane(66, 36)
	width := 0
	for i, r := range rows {
		bar := colored(lines[1+i])
		if width == 0 {
			width = len(bar)
		}
		if len(bar) != width || width == 0 {
			t.Fatalf("row %d: a bar of %d cells, the first of %d", i, len(bar), width)
		}
		want := int(float64(least(r.sizes.Disk))/float64(whole)*float64(width) + 0.5)
		if got := filled(t, th, bar); got != want {
			t.Errorf("%s: %d cells, want %d of %d", r.name, got, want, width)
		}
	}
}

// TestTheGrowthIsAgainstTheSizeNow reads the bars of the details: every
// period's against the folder's size now, so a longer period is never
// shorter, and the title says what the scale is.
func TestTheGrowthIsAgainstTheSizeNow(t *testing.T) {
	m := screen(t, 120, 40)
	r, _ := m.selected()
	lines := m.details(50, 36)
	now := least(r.sizes.Disk)
	title := -1
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), "against its "+report.Size(r.sizes.Disk)+" now") {
			title = i
		}
	}
	if title < 0 {
		t.Fatalf("no title with the scale in %q", strip(lines))
	}
	last := -1
	for i := range periods {
		bar := colored(lines[title+2+i])
		g := least(r.grew[i].New) + least(r.grew[i].Written)
		want := int(float64(min(g, now))/float64(now)*float64(len(bar)) + 0.5)
		got := filled(t, m.th, bar)
		if got != want || got < last {
			t.Errorf("%v: %d cells, want %d, the period before %d", periods[i], got, want, last)
		}
		last = got
	}
}

// strip takes the colors out of lines.
func strip(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l)
	}
	return out
}

// screen is the demo's main screen, measured, as a model.
func screen(t *testing.T, w, h int) model {
	t.Helper()
	return screenOf(t, NewDemo(), w, h)
}

// screenOf is the main screen of a backend.
func screenOf(t *testing.T, b Backend, w, h int) model {
	t.Helper()
	m := newModel(context.Background(), b, "/srv")
	m.width, m.height = w, h
	cmd := m.measure(false)
	m = step(m, cmd)
	if m.res == nil {
		t.Fatal("not measured")
	}
	return m
}

// press presses keys on a model.
func press(t *testing.T, m model, keys ...string) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		msg, err := snapshotKey(k)
		if letter, ctrl := strings.CutPrefix(k, "ctrl+"); ctrl {
			msg, err = tea.KeyPressMsg{Code: rune(letter[0]), Mod: tea.ModCtrl}, nil
		}
		if err != nil {
			t.Fatal(err)
		}
		var next tea.Model
		next, cmd = m.Update(msg)
		m = next.(model)
	}
	return m, cmd
}

// TestTheKeysMoveAboutTheFolders presses the keys of the main screen.
func TestTheKeysMoveAboutTheFolders(t *testing.T) {
	m := screen(t, 120, 32)
	first := m.rows()[0].name
	m, _ = press(t, m, "down")
	if r, _ := m.selected(); r.name == first {
		t.Error("down did not move")
	}
	m, _ = press(t, m, "up", "up")
	if r, _ := m.selected(); r.name != first {
		t.Errorf("up past the top: %q", r.name)
	}
	m, _ = press(t, m, "right")
	if m.openPath() != "/srv/"+first || len(m.stack) != 2 {
		t.Errorf("right opened %q", m.openPath())
	}
	m, _ = press(t, m, "left", "left")
	if m.openPath() != "/srv" {
		t.Errorf("left went to %q", m.openPath())
	}
	// The files directly in a folder open nothing.
	m, _ = press(t, m, "end", "right")
	if r, _ := m.selected(); !r.files && len(m.stack) != 2 {
		t.Errorf("end then right: %q, %d deep", r.name, len(m.stack))
	}
	m, _ = press(t, m, "home")
	for _, order := range []sortBy{byNew, byName} {
		m.order = order
		rows := m.rows()
		for i := 1; i < len(rows); i++ {
			a, b := rows[i-1], rows[i]
			switch order {
			case byNew:
				if least(a.grew[day].New) < least(b.grew[day].New) {
					t.Errorf("by new: %s before %s", a.name, b.name)
				}
			case byName:
				if a.files || (a.name > b.name && !b.files) {
					t.Errorf("by name: %q before %q", a.name, b.name)
				}
			}
		}
	}
	// Measured again, the same folder is open and the same one selected.
	m.order = byDisk
	for _, keys := range [][]string{{"left", "left", "home", "down", "right", "down"}, {"left", "end", "right"}} {
		m, _ = press(t, m, keys...)
		open, r := m.openPath(), selectedName(m)
		var cmd tea.Cmd
		m, cmd = press(t, m, "r")
		m = step(m, cmd)
		if m.openPath() != open || selectedName(m) != r || len(m.stack) != 2 {
			t.Errorf("after r: %q at %q, want %q at %q", m.openPath(), selectedName(m), open, r)
		}
	}
}

// TestTheFilesOfAFolderAreARow checks the row of the files directly in the
// open folder: what the folder has beyond its folders, which is its files and
// the folder's own 4K, so that the rows add up to the folder.
func TestTheFilesOfAFolderAreARow(t *testing.T) {
	m := screen(t, 120, 32)
	for _, r := range m.rows() {
		if r.files {
			if n, size := least(r.sizes.Inodes), least(r.sizes.Disk); n != 3 || size != 2*gb+4*kb {
				t.Errorf("%d files of %d bytes, want 3 of %d", n, size, 2*gb+4*kb)
			}
			return
		}
	}
	t.Error("no row of files")
}

// TestTheNarrowScreenSaysTheSentence checks that the details' sentence is
// on the status line when the details do not fit.
func TestTheNarrowScreenSaysTheSentence(t *testing.T) {
	frame := ansi.Strip(frameOf(t, 80, 24, true, nil))
	if !strings.Contains(frame, "of new files in the last day") {
		t.Errorf("no sentence:\n%s", frame)
	}
}

// TestTheHeaderKeepsWhatMattersMost narrows the header: how soon the disk is
// full stays longest.
func TestTheHeaderKeepsWhatMattersMost(t *testing.T) {
	for _, c := range []struct {
		w    int
		keys []string
		want []string
	}{
		{120, nil, []string{"/srv", "18.0G free", "/s", "full in"}},
		// The free space and the rate leave first.
		{70, nil, []string{"/srv", "+2.0M/s", "full in"}},
		{52, nil, []string{"/srv", "full in"}},
		{40, nil, []string{"/srv"}},
		// Three folders deep on the most usual screen.
		{80, []string{"right", "right", "right"}, []string{"/srv/backup/daily/2026-12-14", "full in"}},
		// A path that does not fit loses its middle, and keeps the folder.
		{60, []string{"right", "right", "right"}, []string{"/srv", "…", "2026-12-14", "full in"}},
		{40, []string{"right", "right", "right"}, []string{"2026-12-14"}},
		// The now screen says the rate and the time of its look, and only there.
		{120, []string{"n"}, []string{"now", "18.0G free"}},
		{40, []string{"n"}, []string{"now"}},
	} {
		header := ansi.Strip(strings.Split(frameOf(t, c.w, 24, true, c.keys), "\n")[0])
		for _, s := range append(c.want, "duxt "+version.Short()) {
			if !strings.Contains(header, s) {
				t.Errorf("%d %v: %q has no %q", c.w, c.keys, header, s)
			}
		}
		if slices.Contains(c.keys, "n") && strings.Contains(header, "full in") {
			t.Errorf("two answers to when it is full: %q", header)
		}
	}
}

// TestTheNowScreenListsEachLook takes looks and reads them back.
func TestTheNowScreenListsEachLook(t *testing.T) {
	frame := ansi.Strip(frameOf(t, 120, 40, true, []string{"n", "wait", "wait"}))
	for _, s := range []string{"grew", "git-lfs", "Each look", "/s"} {
		if !strings.Contains(frame, s) {
			t.Errorf("no %q in\n%s", s, frame)
		}
	}
	times := regexp.MustCompile(`15:02:(\d\d)`).FindAllStringSubmatch(frame, -1)
	if len(times) != 3 {
		t.Fatalf("%d looks, want 3:\n%s", len(times), frame)
	}
	// Newest first, each a look's length after the one under it.
	for i := 1; i < len(times); i++ {
		a, _ := strconv.Atoi(times[i-1][1])
		b, _ := strconv.Atoi(times[i][1])
		if a-b != int(watchFor/time.Second) {
			t.Errorf("looks at :%02d and :%02d, not %s apart", b, a, watchFor)
		}
	}
	back := ansi.Strip(frameOf(t, 120, 40, true, []string{"n", "wait", "esc"}))
	if !strings.Contains(back, "backup/") || strings.Contains(back, "Each look") {
		t.Errorf("esc did not go back:\n%s", back)
	}
}

// TestHelpScrolls scrolls the help on a short screen, and stops at its ends.
func TestHelpScrolls(t *testing.T) {
	top := ansi.Strip(frameOf(t, 100, 14, true, []string{"?"}))
	if !strings.Contains(top, "lines 1–") {
		t.Fatalf("no place in the help:\n%s", top)
	}
	end := ansi.Strip(frameOf(t, 100, 14, true, []string{"?", "pgdown", "pgdown", "pgdown", "down"}))
	if !strings.Contains(end, "duxt grew") {
		t.Errorf("the end of the help is not shown:\n%s", end)
	}
	// At the end, one line up moves at once: the place stopped at the end.
	far := []string{"?", "pgdown", "pgdown", "pgdown", "pgdown", "pgdown"}
	if ansi.Strip(frameOf(t, 100, 14, true, append(far, "up"))) == ansi.Strip(frameOf(t, 100, 14, true, far)) {
		t.Error("up at the end of the help did not move")
	}
	if back := ansi.Strip(frameOf(t, 100, 14, true, []string{"?", "pgdown", "pgup", "up"})); back != top {
		t.Errorf("back up is not the top:\n%s", back)
	}
	// End and Home go all the way, as in the folders.
	for _, keys := range [][]string{{"?", "end"}, {"?", "G"}} {
		if got := ansi.Strip(frameOf(t, 100, 14, true, keys)); got != end {
			t.Errorf("%v is not the end:\n%s", keys, got)
		}
	}
	for _, keys := range [][]string{{"?", "end", "home"}, {"?", "pgdown", "g"}} {
		if got := ansi.Strip(frameOf(t, 100, 14, true, keys)); got != top {
			t.Errorf("%v is not the top:\n%s", keys, got)
		}
	}
}

// TestNInTheHelpOfTheFoldersOpensTheNowScreen presses n in the help, as in the folders.
func TestNInTheHelpOfTheFoldersOpensTheNowScreen(t *testing.T) {
	m := screen(t, 120, 60)
	m, _ = press(t, m, "?")
	if m, cmd := press(t, m, "n"); m.mode != modeNow || cmd == nil {
		t.Errorf("mode %d", m.mode)
	}
}

// TestAWrongKeyIsSaid names a key the snapshot does not know.
func TestAWrongKeyIsSaid(t *testing.T) {
	if _, err := Snapshot(NewDemo(), "/srv", 80, 24, true, false, []string{"ctrl+nothing"}); err == nil {
		t.Error("no error")
	}
}

// failing is a backend whose scan fails.
type failing struct{ *Demo }

// Scan fails.
func (failing) Scan(context.Context, string, scan.Options, *scan.Progress) (*scan.Result, error) {
	return nil, errors.New("open /srv: permission denied")
}

// TestAFailedScanIsSaid shows the error of a scan.
func TestAFailedScanIsSaid(t *testing.T) {
	frame, err := Snapshot(failing{NewDemo()}, "/srv", 80, 24, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ansi.Strip(frame), "permission denied") {
		t.Errorf("the error is not shown:\n%s", ansi.Strip(frame))
	}
}

// TestTheFirstFrameComesBeforeAnything draws the screen as a terminal first
// shows it, before any message: no scan, no disk, no size.
func TestTheFirstFrameComesBeforeAnything(t *testing.T) {
	m := newModel(context.Background(), NewDemo(), "/srv")
	if frame := ansi.Strip(m.View().Content); !strings.Contains(frame, "Measuring /srv") {
		t.Errorf("the first frame:\n%s", frame)
	}
	for _, mode := range []mode{modeMain, modeNow, modeHelp} {
		m.mode = mode
		_ = m.View()
	}
}

// TestTheScanShowsItsProgress draws the screen while a scan runs.
func TestTheScanShowsItsProgress(t *testing.T) {
	m := newModel(context.Background(), NewDemo(), "/srv")
	m.width, m.height = 100, 24
	_ = m.measure(false)
	m.progress.Inodes.Store(1234)
	frame := ansi.Strip(m.View().Content)
	if !strings.Contains(frame, "Measuring /srv") || !strings.Contains(frame, "1,234") {
		t.Errorf("no progress:\n%s", frame)
	}
}

// TestTheMachineIsMeasured opens the screen's model on a real folder.
func TestTheMachineIsMeasured(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"big/inner", "small"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "big/inner/f"), make([]byte, 256<<10), 0o644); err != nil {
		t.Fatal(err)
	}
	frame, err := Snapshot(Machine{}, dir, 120, 30, true, false, []string{"right"})
	if err != nil {
		t.Fatal(err)
	}
	plain := ansi.Strip(frame)
	if !strings.Contains(plain, "inner/") || !strings.Contains(plain, filepath.Base(dir)+"/big") {
		t.Errorf("the folder is not shown:\n%s", plain)
	}
	// It was made a moment ago, so it is new.
	if !strings.Contains(plain, "+256K") && !strings.Contains(plain, "+260K") {
		t.Errorf("what is new is not shown:\n%s", plain)
	}
}

// broad is the demo with a folder of n old subfolders in place of its own.
type broad struct {
	*Demo
	n int
}

// Scan makes the folder of n subfolders, each read and empty.
func (w broad) Scan(_ context.Context, path string, o scan.Options, _ *scan.Progress) (*scan.Result, error) {
	t := tree.New(tree.Entry{Name: []byte(path), Folder: true, Disk: 4096}, tree.Options{Since: o.Since, Files: true})
	c := t.Contents()
	for i := range w.n {
		c.Add(tree.Entry{Name: fmt.Appendf(nil, "d%06d", i), Folder: true, Disk: int64(4096 * (i + 1))}, false)
	}
	first, _ := t.Fill(tree.Top, &c)
	for i := range w.n {
		c.Reset()
		t.Fill(first+tree.ID(i), &c)
	}
	t.Finish(ledger.Interrupted)
	return &scan.Result{Path: path, Tree: t}, nil
}

// TestTheRowsAreWorkedOutOnce asks for the rows of one folder twice, and
// again in another order and from another scan.
func TestTheRowsAreWorkedOutOnce(t *testing.T) {
	m := screenOf(t, broad{NewDemo(), 1000}, 120, 32)
	a, b := m.rows(), m.rows()
	if &a[0] != &b[0] {
		t.Error("the rows were worked out again")
	}
	m, _ = press(t, m, "s", "s")
	if c := m.rows(); &c[0] == &a[0] || c[0].name != "d000000" {
		t.Errorf("by name, the first row is %q", c[0].name)
	}
	m, cmd := press(t, m, "r")
	m = step(m, cmd)
	if d := m.rows(); &d[0] == &a[0] {
		t.Error("another scan kept the rows of the last")
	}
}

// TestSortingKeepsTheWayBack sorts in a folder opened from another: back in
// that one, the folder opened is still the one selected.
func TestSortingKeepsTheWayBack(t *testing.T) {
	m := screen(t, 120, 32)
	m, _ = press(t, m, "down", "down", "right")
	opened := m.dir()
	m, _ = press(t, m, "s", "left")
	if r, _ := m.selected(); r.id != opened {
		t.Errorf("back from %q, %q is selected", m.res.Tree.Name(opened), r.name)
	}
	// So is the row of the files, when they were open.
	m = run(t, screen(t, 120, 32), "end", "up", "up", "right", "s", "left")
	if r, _ := m.selected(); m.inFiles || !r.files {
		t.Errorf("back from the files, %q is selected", r.name)
	}
}

// TestOneReadOfTheDiskAtATime asks for reads of the disk while one is out,
// as a filesystem that stops answering leaves it.
func TestOneReadOfTheDiskAtATime(t *testing.T) {
	m := screen(t, 120, 32)
	m.diskOK = true
	if m.readUsage() == nil {
		t.Fatal("no read")
	}
	if m.readUsage() != nil {
		t.Error("a second read while the first is out")
	}
	// A read that failed comes back too, and the next can start.
	next, _ := m.Update(usageMsg{err: errors.New("stale file handle")})
	m = next.(model)
	if m.readUsage() == nil || len(m.samples) != 0 {
		t.Errorf("after a failed read: %d samples", len(m.samples))
	}
}

// TestEscBeforeTheScanStarts presses Esc before the first scan has begun,
// as a key typed ahead does.
func TestEscBeforeTheScanStarts(t *testing.T) {
	m := newModel(context.Background(), NewDemo(), "/srv")
	if _, cmd := press(t, m, "esc"); cmd != nil {
		t.Error("Esc started something")
	}
}

// TestALookTheDiskShrankInHasNoRate lists a look in which the disk shrank:
// by how much, and no rate of bytes below zero. One with no change is a "-".
func TestALookTheDiskShrankInHasNoRate(t *testing.T) {
	m := screen(t, 120, 32)
	m.looks = []look{{at: time.Now(), grew: -165502, took: time.Second}, {at: time.Now(), grew: 2 << 20, took: time.Second}}
	list := ansi.Strip(strings.Join(m.looksList(5), "\n"))
	if strings.Contains(list, "-165502") || !strings.Contains(list, "-162K") || strings.Count(list, "/s") != 1 || !strings.Contains(list, "2.0M/s") {
		t.Errorf("the looks:\n%s", list)
	}
}

// TestATableTooLongSaysHowManyMore draws a folder with more subfolders than
// the pane, none of them new: the last line says how many more there are.
func TestATableTooLongSaysHowManyMore(t *testing.T) {
	frame, err := Snapshot(broad{NewDemo(), 50}, "/srv", 120, 20, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The rows shown and the rows said to be left are all fifty.
	plain := ansi.Strip(frame)
	shown := len(regexp.MustCompile(`■ d0000\d\d/`).FindAllString(plain, -1))
	more := regexp.MustCompile(`\.\.\. and (\d+) more`).FindStringSubmatch(plain)
	if more == nil || shown+atoi(t, more[1]) != 50 {
		t.Errorf("%d rows shown, and %v:\n%s", shown, more, plain)
	}
}

// atoi reads a number a test found.
func atoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestTheSelectionStaysShown makes the screen smaller with the last row
// selected: the table moves to keep it.
func TestTheSelectionStaysShown(t *testing.T) {
	m := screenOf(t, broad{NewDemo(), 50}, 120, 40)
	m, _ = press(t, m, "end")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 14})
	m = next.(model)
	if frame := ansi.Strip(m.View().Content); !strings.Contains(frame, "▌") {
		t.Errorf("the selection is not shown:\n%s", frame)
	}
}

// selectedName is the name of the selected row.
func selectedName(m model) string {
	r, _ := m.selected()
	return r.name
}

// TestEscKeepsTheScanThatWasThere measures again and gives that up: the whole scan from
// before stays, with the folder that was open. What the other finds later is left.
func TestEscKeepsTheScanThatWasThere(t *testing.T) {
	m := screen(t, 120, 32)
	m, _ = press(t, m, "right", "right")
	res, open := m.res, m.openPath()
	m, cmd := press(t, m, "r")
	if m.mode != modeScan || !strings.Contains(ansi.Strip(m.keys()), "back") || m.openPath() != "/srv" {
		t.Errorf("measuring again: mode %d, %q", m.mode, ansi.Strip(m.keys()))
	}
	m, _ = press(t, m, "esc")
	m = step(m, cmd)
	if m.res != res || m.openPath() != open || m.mode != modeMain || m.scanning {
		t.Errorf("after esc: another scan %v, at %q, mode %d", m.res != res, m.openPath(), m.mode)
	}
	// Esc in the first scan shows what there is of it.
	first := newModel(context.Background(), NewDemo(), "/srv")
	cmd = first.measure(false)
	first, _ = press(t, first, "esc")
	if first.mode != modeScan {
		t.Error("left the first scan with nothing to show")
	}
	if first = step(first, cmd); first.res == nil || first.mode != modeMain {
		t.Error("the part that was measured is not shown")
	}
}

// TestHelpOfTheNowScreenGoesBackToIt opens the help from the now screen.
func TestHelpOfTheNowScreenGoesBackToIt(t *testing.T) {
	m := screen(t, 120, 60)
	m, cmd := press(t, m, "n")
	m = step(m, cmd)
	m, _ = press(t, m, "?")
	if frame := ansi.Strip(m.View().Content); m.mode != modeHelp || !strings.Contains(frame, "how much a file grew") {
		t.Errorf("no help of the now screen:\n%s", frame)
	}
	looks := len(m.looks)
	m, cmd = press(t, m, "esc")
	if m.mode != modeNow || cmd == nil || len(m.looks) != looks {
		t.Errorf("after the help: mode %d, %d looks, want %d", m.mode, len(m.looks), looks)
	}
	if m, _ = press(t, m, "esc"); m.mode != modeMain {
		t.Errorf("then mode %d", m.mode)
	}
}

// fixed is the demo with a tree and problems of the test's own.
type fixed struct {
	*Demo
	res *scan.Result
}

func (f fixed) Scan(context.Context, string, scan.Options, *scan.Progress) (*scan.Result, error) {
	return f.res, nil
}

// TestAFolderWithNothingToShowSaysWhy opens folders that are empty, that could not be
// read, and that the scan did not reach.
func TestAFolderWithNothingToShowSaysWhy(t *testing.T) {
	old := time.Now().Add(-1000 * 24 * time.Hour).UnixNano()
	tr := tree.New(tree.Entry{Name: []byte("/srv"), Folder: true, Born: old}, tree.Options{Since: moments(time.Now()), Files: true})
	c := tr.Contents()
	for _, name := range []string{"empty", "late", "locked"} {
		c.Add(tree.Entry{Name: []byte(name), Folder: true, Disk: 4096, Born: old}, false)
	}
	first, _ := tr.Fill(tree.Top, &c)
	c.Reset()
	tr.Fill(first, &c)
	c.Miss(ledger.Unreadable)
	tr.Fill(first+2, &c)
	left := tr.Finish(ledger.Interrupted)
	b := fixed{NewDemo(), &scan.Result{Path: "/srv", Tree: tr, Left: left, Problems: []scan.Problem{{Path: "/srv/locked", Err: errors.New("permission denied")}}}}
	for row, want := range []string{"No folders or files in it.", "The scan stopped before it was read.", "Could not be read: permission denied."} {
		for _, w := range []int{60, 120} {
			m := screenOf(t, b, w, 24)
			m, _ = press(t, m, "s", "s")
			for range row {
				m, _ = press(t, m, "down")
			}
			// The sentence says it before the folder is opened.
			if text, _ := m.verdict(mustSelect(t, m)); row == 2 && text != want {
				t.Errorf("selected: %q, want %q", text, want)
			}
			m, _ = press(t, m, "right")
			if frame := ansi.Strip(m.View().Content); !strings.Contains(frame, want) {
				t.Errorf("%d wide, no %q in\n%s", w, want, frame)
			}
		}
	}
}

// mustSelect is the selected row.
func mustSelect(t *testing.T, m model) row {
	t.Helper()
	r, ok := m.selected()
	if !ok {
		t.Fatal("nothing selected")
	}
	return r
}

// TestTheSentenceIsWhole reads the sentence on every folder of the demo at widths from
// the least that has a right pane, in both languages: it goes on in a second line, and
// is never cut.
func TestTheSentenceIsWhole(t *testing.T) {
	defer i18n.Set(i18n.English)
	for _, lang := range []i18n.Lang{i18n.English, i18n.Korean} {
		i18n.Set(lang)
		for _, w := range []int{110, 120, 140} {
			m := screen(t, w, 40)
			for range m.rows() {
				text, _ := m.verdict(mustSelect(t, m))
				pane := w - w*55/100 - 6
				lines := m.details(pane, 36)
				got := strings.Join(strings.Fields(ansi.Strip(lines[1])+" "+ansi.Strip(lines[2])), " ")
				if got != text {
					t.Errorf("%s, %d wide: %q, want %q", lang, w, got, text)
				}
				m, _ = press(t, m, "down")
			}
		}
	}
}

// TestNumbersOfTheDetailsAreWhole shows a folder of ten million files of which a part
// could not be read.
func TestNumbersOfTheDetailsAreWhole(t *testing.T) {
	m := screen(t, 100, 40)
	r := mustSelect(t, m)
	r.sizes.Inodes = ledger.AtLeast(10_000_000, ledger.Unreadable)
	m.cache.rows[rowsKey{tree.Top, byDisk}] = []row{r}
	if pane := ansi.Strip(strings.Join(m.details(38, 36), "\n")); !strings.Contains(pane, "≥10,000,000") {
		t.Errorf("%s", pane)
	}
}

// TestTheSortedColumnIsMarked sorts at a width without a status line of its own.
func TestTheSortedColumnIsMarked(t *testing.T) {
	m := screen(t, 60, 24)
	for _, want := range []string{"DISK↓", "NEW 1D↓", "NAME↓"} {
		if head := ansi.Strip(m.leftPane(58, 20)[0]); !strings.Contains(head, want) || strings.Count(head, "↓") != 1 {
			t.Errorf("%q, want %s", head, want)
		}
		m, _ = press(t, m, "s")
	}
}

// TestTheDemoFitsOnItsDisk checks the made-up server of the pictures: what is in /srv
// takes no more than is used of its disk, and the now screen names folders that are there.
func TestTheDemoFitsOnItsDisk(t *testing.T) {
	m := screen(t, 120, 40)
	u, _ := m.b.Usage(mounts.Disk{})
	if n := least(m.res.Tree.Sizes(tree.Top).Disk); n > u.Used {
		t.Errorf("%d in /srv, and %d used", n, u.Used)
	}
	r, err := m.b.Watch(context.Background(), "/srv", now.Options{For: watchFor})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Files {
		dir := strings.Split(strings.TrimPrefix(filepath.Dir(f.Path), "/srv/"), "/")
		id := tree.Top
		for _, name := range dir {
			first, n := m.res.Tree.Children(id)
			found := false
			for i := range n {
				if string(m.res.Tree.Name(first+tree.ID(i))) == name {
					id, found = first+tree.ID(i), true
					break
				}
			}
			if !found {
				t.Errorf("%s is in no folder of the demo", f.Path)
				break
			}
		}
	}
}

// TestAPathIsCutOnlyForAFullDisk draws a disk that fills slowly: the rate leaves before
// the path loses anything.
func TestAPathIsCutOnlyForAFullDisk(t *testing.T) {
	m := screen(t, 60, 24)
	m, _ = press(t, m, "right", "right", "right")
	for i := range 5 {
		m.samples = append(m.samples, sample{time.Unix(int64(i), 0), int64(i) << 20, 900 << 30})
	}
	if header := ansi.Strip(m.header()); !strings.Contains(header, "/srv/backup/daily/2026-12-14") || strings.Contains(header, "/s") && strings.Contains(header, "…") {
		t.Errorf("%q", header)
	}
	m.width = 120
	if header := ansi.Strip(m.header()); !strings.Contains(header, "+1.0M/s") || strings.Contains(header, "full in") {
		t.Errorf("%q", header)
	}
}

// TestTheFilesOfARowAreNamed selects the row of the files right in a folder: the largest
// are listed beside the table, and under it on a narrow screen. A folder whose files cannot
// be listed says why.
func TestTheFilesOfARowAreNamed(t *testing.T) {
	for _, w := range []int{60, 120} {
		frame := ansi.Strip(frameOf(t, w, 40, true, []string{"end", "up", "up"}))
		for _, want := range []string{"Largest files", "1.6G", "restore-test.img", "packages.tar.zst", "README"} {
			if !strings.Contains(frame, want) {
				t.Errorf("%d wide, no %q in\n%s", w, want, frame)
			}
		}
	}
	m := screen(t, 120, 40)
	m, cmd := press(t, m, "end", "up", "up")
	if r := mustSelect(t, m); !r.files {
		t.Fatalf("%q is selected", r.name)
	}
	if cmd == nil {
		t.Fatal("the files are not asked for")
	}
	// Asked for once, whatever comes meanwhile.
	if again := m.askFiles(); again != nil {
		t.Error("asked for again")
	}
	m, _ = update(m, filesMsg{res: m.res, dir: tree.Top, err: &fs.PathError{Op: "open", Path: "/srv", Err: errors.New("permission denied")}})
	if frame := ansi.Strip(m.View().Content); !strings.Contains(frame, "Could not be read: permission denied.") {
		t.Errorf("%s", frame)
	}
	// Those of another scan are left.
	before := m.cache.files[tree.Top]
	m, _ = update(m, filesMsg{res: &scan.Result{}, dir: tree.Top})
	if m.cache.files[tree.Top] != before {
		t.Error("the files of an older scan are taken")
	}
}

// update hands a message to the model.
func update(m model, msg tea.Msg) (model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(model), cmd
}

// TestAFullDiskIsTheLoudestState draws the header with no space free, and with a program
// that writes for a few seconds only.
func TestAFullDiskIsTheLoudestState(t *testing.T) {
	m := screen(t, 120, 24)
	m.samples = nil
	for i := range 12 {
		m.samples = append(m.samples, sample{time.Unix(int64(i), 0), int64(i) << 20, max(5-int64(i), 0) << 20})
	}
	if header := ansi.Strip(m.header()); !strings.HasSuffix(strings.TrimSpace(header), "0 free  ·  full") {
		t.Errorf("%q", header)
	}
	// 100 MB a second for ten seconds, after fifty quiet ones: full in a day at the
	// rate of the minute, with 1.5 TB free.
	m.samples = nil
	for i := range 61 {
		m.samples = append(m.samples, sample{time.Unix(int64(i), 0), max(int64(i)-50, 0) * 100 << 20, 1500 << 30})
	}
	if header := ansi.Strip(m.header()); !strings.Contains(header, "+100M/s") || strings.Contains(header, "full in 4 hours") {
		t.Errorf("a burst: %q", header)
	}
	m.samples = m.samples[50:]
	if header := ansi.Strip(m.header()); !strings.Contains(header, "full in 4 hours") {
		t.Errorf("all that is known: %q", header)
	}
	// 3 MB written once, soon after the screen was opened, with 180 MB free.
	for wrote := range 11 {
		for seen := wrote + 2; seen <= 12; seen++ {
			m.samples = nil
			for i := range seen {
				used := int64(0)
				if i > wrote {
					used = 3 << 20
				}
				m.samples = append(m.samples, sample{time.Unix(int64(i), 0), used, 180 << 20})
			}
			if header := ansi.Strip(m.header()); strings.Contains(header, "full in") {
				t.Errorf("written once after %d seconds, seen after %d: %q", wrote, seen-1, header)
			}
		}
	}
	// The same in a screen that was open for long, and 3 MB every twenty seconds.
	for wrote := range 60 {
		for _, every := range []int{100, 20} {
			m.samples = nil
			for i := range 61 {
				m.samples = append(m.samples, sample{time.Unix(int64(i), 0), int64((i-wrote-1+100)/every) * 3 << 20, 180 << 20})
			}
			header := ansi.Strip(m.header())
			if growing := strings.Contains(header, "K/s"); strings.Contains(header, "full in") != (growing && every == 20) {
				t.Errorf("written after %d seconds, and each %d: %q", wrote, every, header)
			}
		}
	}
}

// TestTheSentencesOfTheNowScreenAreWhole reads them at narrow widths in both languages: they
// go on in the next line.
func TestTheSentencesOfTheNowScreenAreWhole(t *testing.T) {
	defer i18n.Set(i18n.English)
	for _, lang := range []i18n.Lang{i18n.English, i18n.Korean} {
		i18n.Set(lang)
		for _, w := range []int{40, 60, 80, 100} {
			frame := ansi.Strip(frameOf(t, w, 40, true, []string{"n"}))
			text := strings.Join(strings.Fields(frame), " ")
			for _, want := range []string{i18n.T("now.held", "900M"), i18n.T("now.found-all")} {
				if !strings.Contains(text, want) {
					t.Errorf("%s, %d wide, no %q in\n%s", lang, w, want, frame)
				}
			}
		}
	}
}

// TestOtherFilesystemsAreSaid opens a folder in which only other disks are mounted, and one
// that has folders of its own as well.
func TestOtherFilesystemsAreSaid(t *testing.T) {
	tr := tree.New(tree.Entry{Name: []byte("/data"), Folder: true}, tree.Options{Since: moments(time.Now()), Files: true})
	c := tr.Contents()
	tr.Fill(tree.Top, &c)
	tr.Finish(ledger.Interrupted)
	m := screenOf(t, fixed{NewDemo(), &scan.Result{Path: "/data", Tree: tr, Elsewhere: map[tree.ID]int{tree.Top: 2}}}, 80, 24)
	frame := ansi.Strip(m.View().Content)
	for _, want := range []string{"2 other filesystems are mounted in it.", "2 other filesystems left out"} {
		if !strings.Contains(frame, want) {
			t.Errorf("no %q in\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "No folders") || strings.Contains(frame, "open") {
		t.Errorf("%s", frame)
	}
}

// TestTheBarsOfThePaneHaveRoom measures them at the least width that has a pane, and looks
// for the name of the scale and the share of the selected folder.
func TestTheBarsOfThePaneHaveRoom(t *testing.T) {
	for w, least := range map[int]int{100: 11, 120: 20, 160: 30} {
		m := screen(t, w, 40)
		lines := m.details(w-w*55/100-6, 36)
		bars := 0
		for _, l := range lines {
			if n := strings.Count(ansi.Strip(l), "■"); n > 0 {
				if bars++; n != least {
					t.Errorf("%d wide: a bar of %d cells, want %d", w, n, least)
				}
			}
		}
		if text := ansi.Strip(strings.Join(lines, "\n")); bars != 6 || !strings.Contains(text, "Space · of 302G") || !strings.Contains(text, " 49%") {
			t.Errorf("%d wide, %d bars:\n%s", w, bars, text)
		}
	}
}

// TestGrowthOfAPartHasItsMark draws what a folder grew that was not read whole: at least what
// was made, and nobody knows how much of what was written to.
func TestGrowthOfAPartHasItsMark(t *testing.T) {
	m := screen(t, 120, 30)
	for _, c := range []struct {
		b             ledger.Bytes
		made, written string
	}{
		{ledger.Exactly(5 << 20), "+5.0M", "≤5.0M"},
		{ledger.AtLeast(5<<20, ledger.Unreadable), "≥5.0M", "~5.0M"},
		{ledger.AtLeast(0, ledger.Unreadable), "-", "-"},
	} {
		if made, written := strings.TrimSpace(ansi.Strip(m.made(c.b, 8))), strings.TrimSpace(ansi.Strip(m.written(c.b, 8))); made != c.made || written != c.written {
			t.Errorf("%v: %q and %q, want %q and %q", c.b, made, written, c.made, c.written)
		}
	}
}

// TestNoHelpIsCut reads the help of both screens in both languages: what is too long goes on in
// the next line.
func TestNoHelpIsCut(t *testing.T) {
	defer i18n.Set(i18n.English)
	for _, lang := range []i18n.Lang{i18n.English, i18n.Korean} {
		i18n.Set(lang)
		for _, keys := range [][]string{{"?"}, {"n", "?"}} {
			for _, w := range []int{40, 60, 80, 100, 160} {
				for _, line := range strings.Split(ansi.Strip(frameOf(t, w, 100, true, keys)), "\n") {
					if strings.Contains(line, "…") {
						t.Errorf("%v %v, %d wide: cut: %s", lang, keys, w, line)
					}
				}
			}
		}
	}
}

// TestTheLastFrameCanBeDrawn ends every screen by each key that can: one more frame is drawn
// after it.
func TestTheLastFrameCanBeDrawn(t *testing.T) {
	for name, keys := range screens {
		// A word of the snapshots, and no key.
		keys = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return k == "wait" })
		for _, end := range []string{"q", "ctrl+c"} {
			m, cmd := press(t, run(t, screen(t, 120, 32), keys...), end)
			if cmd == nil {
				t.Errorf("%s: %s does not end it", name, end)
			}
			if lines := strings.Count(m.View().Content, "\n") + 1; lines != 32 {
				t.Errorf("%s, after %s: %d lines", name, end, lines)
			}
		}
	}
	// While what is marked is measured again.
	m, _ := press(t, run(t, screen(t, 120, 32), "d"), "c")
	if m.mode != modeReview || m.del.plan != nil {
		t.Fatalf("mode %v", m.mode)
	}
	m, _ = press(t, m, "q")
	_ = m.View()
}

// TestAScanAgainKeepsTheSelection measures again with the row of the files selected, and with one
// of the files, which is another row then.
func TestAScanAgainKeepsTheSelection(t *testing.T) {
	m := run(t, screen(t, 120, 32), "end", "up", "up", "r")
	if r := mustSelect(t, m); !r.files {
		t.Errorf("%q is selected, and was the row of the files", r.name)
	}
	m = run(t, m, "right", "down")
	was := mustSelect(t, m).name
	files := m.cache.files[tree.Top].list
	m, cmd := press(t, m, "r")
	m = step(m, cmd)
	// The one before it is the smallest now.
	m, _ = update(m, filesMsg{res: m.res, dir: tree.Top, list: append(slices.Clone(files[1:]), scan.LargestFile{Name: files[0].Name, Disk: 1})})
	if r := mustSelect(t, m); r.name != was {
		t.Errorf("%q is selected, and was %q", r.name, was)
	}
}

// TestFewColors draws with 16 colors and with none: what is empty in a bar is another letter, and
// what is new has another color than a name.
func TestFewColors(t *testing.T) {
	for _, dark := range []bool{true, false} {
		for _, p := range []colorprofile.Profile{colorprofile.NoTTY, colorprofile.ASCII, colorprofile.ANSI} {
			m := screen(t, 120, 32)
			m.th = NewTheme(dark)
			m, _ = update(m, tea.ColorProfileMsg{Profile: p})
			if bar := ansi.Strip(m.th.Bar(4, 4, Part{1, m.th.Mark})); bar != "■···" {
				t.Errorf("%v: %q", p, bar)
			}
			if m.th.Dark != dark || m.th.Ink == m.th.Mark || m.th.Mark == m.th.Written || m.th.Mark == m.th.Track {
				t.Errorf("%v: %+v", p, m.th)
			}
			for i, l := range strings.Split(m.View().Content, "\n") {
				if n := ansi.StringWidth(l); n != 120 {
					t.Errorf("%v: line %d is %d wide", p, i, n)
				}
			}
			// The terminal tells its background later.
			m, _ = update(m, tea.BackgroundColorMsg{Color: color.White})
			if m.th.Dark || m.th.empty != "·" {
				t.Errorf("%v: %+v", p, m.th)
			}
		}
		if bar := ansi.Strip(NewTheme(dark).In(colorprofile.ANSI256).Bar(4, 4, Part{1, color.White})); bar != "■■■■" {
			t.Errorf("%q", bar)
		}
	}
}

// TestCtrlZGivesTheTerminalBack suspends the screen, but not a deletion, nor where no shell could
// bring it back.
func TestCtrlZGivesTheTerminalBack(t *testing.T) {
	defer func(was func() bool) { resumable = was }(resumable)
	resumable = func() bool { return false }
	if _, cmd := press(t, screen(t, 120, 32), "ctrl+z"); cmd != nil {
		t.Error("nobody could bring it back")
	}
	resumable = func() bool { return true }
	_, cmd := press(t, screen(t, 120, 32), "ctrl+z")
	if cmd == nil {
		t.Fatal("nothing happens")
	}
	if got := fmt.Sprintf("%T", cmd()); got != "tea.execMsg" {
		t.Error(got)
	}
	// The word is for the list that is seen now.
	m, _ := press(t, run(t, screen(t, 120, 32), "d", "c"), "y", "e", "s", "ctrl+z")
	if m.mode != modeReview || m.del.typed != "" {
		t.Errorf("mode %v with %q typed after Ctrl-Z", m.mode, m.del.typed)
	}
	m, _ = press(t, run(t, screen(t, 120, 32), "d", "c"), "y", "e", "s", "enter")
	if m.mode != modeDelete {
		t.Fatalf("mode %v", m.mode)
	}
	if _, cmd = press(t, m, "ctrl+z"); cmd != nil {
		t.Error("a deletion is suspended")
	}
}

// TestAScanThatWasStoppedInAFolderSaysSo has no folder left, and one read in part.
func TestAScanThatWasStoppedInAFolderSaysSo(t *testing.T) {
	m := screen(t, 120, 32)
	tr := tree.New(tree.Entry{Name: []byte("srv"), Folder: true}, tree.Options{Files: true, Since: moments(time.Now())})
	c := tr.Contents()
	c.Add(tree.Entry{Name: []byte("a"), Disk: 4096}, false)
	c.Miss(ledger.Interrupted)
	tr.Fill(tree.Top, &c)
	tr.Finish(ledger.Interrupted)
	m.res = &scan.Result{Path: "/srv", Tree: tr}
	s := ansi.Strip(m.View().Content)
	if !strings.Contains(s, "the scan stopped before the end") || strings.Contains(s, "could not be read") {
		t.Errorf("%s", s)
	}
	// What the bars are shares of is the least as well.
	if !strings.Contains(s, "OF ≥4.0K") || !strings.Contains(s, "Space · of ≥4.0K") {
		t.Errorf("%s", s)
	}
}

// TestALongListOfFilesSaysWhichItHas opens a folder with more files than are listed.
func TestALongListOfFilesSaysWhichItHas(t *testing.T) {
	m := run(t, screen(t, 120, 32), "end", "up", "up", "right")
	for _, n := range []int{mostFiles - 1, mostFiles} {
		tr := tree.New(tree.Entry{Name: []byte("srv"), Folder: true}, tree.Options{Files: true, Since: moments(time.Now())})
		c := tr.Contents()
		list := make([]scan.LargestFile, n)
		for i := range list {
			list[i] = scan.LargestFile{Name: fmt.Sprint("f", i), Disk: 4096}
		}
		for range n + 5 {
			c.Add(tree.Entry{Name: []byte("f"), Disk: 4096}, false)
		}
		tr.Fill(tree.Top, &c)
		tr.Finish(ledger.Interrupted)
		m.res = &scan.Result{Path: "/srv", Tree: tr}
		m.rowsOf(tree.Top)
		m, _ = update(m, filesMsg{res: m.res, dir: tree.Top, list: list})
		if s := ansi.Strip(m.View().Content); strings.Contains(s, "THE 1,000 LARGEST FILES") != (n == mostFiles) {
			t.Errorf("%d files:\n%s", n, s)
		}
	}
}
