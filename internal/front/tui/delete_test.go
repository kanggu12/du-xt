package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Nothing here can delete a file: the Backend is the demo, whose plans have nothing to delete.
// The tests with real folders are in a file of their own.

// watched is the demo, with a list of what it was told to delete.
type watched struct {
	*Demo
	deleted [][]string
	// looked are the paths of each review.
	looked [][]string
	// refuse is an error for every review.
	refuse error
}

func (w *watched) Look(ctx context.Context, top string, paths []string, p *scan.Progress) (*remove.Plan, error) {
	w.looked = append(w.looked, paths)
	if w.refuse != nil {
		return nil, w.refuse
	}
	return w.Demo.Look(ctx, top, paths, p)
}

func (w *watched) Delete(ctx context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result {
	var paths []string
	for _, it := range plan.Going() {
		paths = append(paths, it.Path)
	}
	w.deleted = append(w.deleted, paths)
	return w.Demo.Delete(ctx, plan, p)
}

// run presses keys, and waits after each for what it started.
func run(t *testing.T, m model, keys ...string) model {
	t.Helper()
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = press(t, m, k)
		if m.busy() {
			m = step(m, cmd)
		}
		m = withFiles(m)
	}
	return m
}

// marked are the paths of the marks.
func marked(m model) string {
	var list []string
	for _, k := range m.marks {
		list = append(list, strings.TrimPrefix(k.path, "/srv/"))
	}
	return strings.Join(list, " ")
}

// text is the screen without colors.
func text(m model) string { return ansi.Strip(m.View().Content) }

// TestMarksAreForWholeEntries marks folders in each other and files, and takes marks off.
func TestMarksAreForWholeEntries(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 120, 32)
	for _, c := range []struct {
		keys, want string
	}{
		{"d", "backup"},
		{"d", ""},
		{"down d up d", "git backup"},
		// What is in a marked folder goes with it.
		{"right d", "git backup"},
		{"left", "git backup"},
		{"d", "git"},
		// One in it has a mark of its own, until the folder has.
		{"right down d", "git backup/monthly"},
		{"left d", "git backup"},
		// The row of the files is none to mark, and the files are.
		{"end up up d", "git backup"},
		{"right d down d", "git backup restore-test.img packages.tar.zst"},
		{"up d", "git backup packages.tar.zst"},
		// Another order, and measuring again, leave the marks.
		{"left s", "git backup packages.tar.zst"},
		{"r", "git backup packages.tar.zst"},
	} {
		m = run(t, m, strings.Fields(c.keys)...)
		if got := marked(m); got != c.want {
			t.Errorf("after %q: %q, want %q", c.keys, got, c.want)
		}
	}
	if len(w.looked)+len(w.deleted) > 0 {
		t.Errorf("marking looked at %v and deleted %v", w.looked, w.deleted)
	}
	// The sum is that of the marks, and the signs stand at their rows.
	if s := text(m); !strings.Contains(s, "✗ 3 marked to delete, 194G") || strings.Count(s, "✗ ") != 3 || strings.Count(s, "• ") != 1 {
		t.Errorf("%s", s)
	}
	// In a marked folder everything goes, and above one only a part.
	if s := text(run(t, m, "right")); strings.Count(s, "✗ ") != 5 {
		t.Errorf("%s", s)
	}
	m = run(t, screenOf(t, w, 120, 32), "right", "right", "d", "left", "left")
	if s := text(m); strings.Count(s, "✗ ") != 1 || !strings.Contains(s, "▌•   148G") {
		t.Errorf("%s", s)
	}
}

// TestAFolderCoversWhatIsInIt compares paths by whole names.
func TestAFolderCoversWhatIsInIt(t *testing.T) {
	for _, c := range []struct {
		over, at string
		want     bool
	}{
		{"/a", "/a", true}, {"/a", "/a/b", true}, {"/a/b", "/a", false}, {"/a", "/ab", false}, {"/", "/a", true}, {"./a", "./a/b/c", true}, {"./a", "./a.b", false},
	} {
		if got := covers(c.over, c.at); got != c.want {
			t.Errorf("%s in %s: %v", c.at, c.over, got)
		}
	}
}

// TestOnlyTheWholeWordDeletes types all kinds of things into the review.
func TestOnlyTheWholeWordDeletes(t *testing.T) {
	for _, c := range []struct {
		keys    string
		deletes bool
	}{
		{"d c y e s enter", true},
		{"d c y e x s enter", false},
		{"d c y e x y e s enter", true},
		{"d c e y y e s enter", true},
		{"d c y e e s enter", false},
		{"d c y e s s enter", false},
		{"d c y e s x enter", false},
		{"d c y e backspace e s enter", true},
		{"d c down up y e s enter", true},
		{"d c enter", false},
		{"d c y enter", false},
		{"d c y e enter", false},
		{"d c e s enter", false},
		{"d c s e y enter", false},
		{"d c Y E S enter", false},
		{"d c y e s backspace enter", false},
		{"d c y e s esc enter", false},
		// The letters of the review before are not those of this one.
		{"d c y e s esc c enter", false},
		{"d c y e esc c s enter", false},
		// Without a mark there is no review.
		{"c y e s enter", false},
		{"d d c y e s enter", false},
		// With another list the word has to be typed again.
		{"d down d c y e s d enter", false},
		{"d down d c y e s d y e s enter", true},
		// The last one was taken out.
		{"d c d y e s enter", false},
		// The space key types no letter, and neither does the one of another alphabet.
		{"d c y space e s enter", false},
		{"d c ㅛ ㄷ ㄴ enter", false},
		// What cannot be deleted is not, whatever is typed.
		{"down down d c y e s enter", false},
	} {
		w := &watched{Demo: NewDemo()}
		m := screenOf(t, w, 120, 32)
		m = run(t, m, strings.Fields(c.keys)...)
		if got := len(w.deleted) > 0; got != c.deletes || len(w.deleted) > 1 {
			t.Errorf("%q deleted %v", c.keys, w.deleted)
		}
		if c.deletes && m.mode != modeDeleted {
			t.Errorf("%q ends in %v", c.keys, m.mode)
		}
	}
}

// TestKeysBeforeTheListAreNoAnswer types ahead of the review, and pastes the word into it.
func TestKeysBeforeTheListAreNoAnswer(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 120, 32)
	m = run(t, m, "d")
	m, look := press(t, m, "c")
	if s := text(m); !strings.Contains(s, "Measuring it again") || !strings.Contains(s, "/srv/backup") {
		t.Errorf("%s", s)
	}
	m, _ = press(t, m, "y", "e", "s", "enter")
	m = step(m, look)
	if m.del.typed != "" || m.mode != modeReview {
		t.Errorf("typed %q in mode %v", m.del.typed, m.mode)
	}
	next, _ := m.Update(tea.PasteMsg{Content: "yes\n"})
	if m = next.(model); m.del.typed != "" || m.mode != modeReview || len(w.deleted) > 0 {
		t.Errorf("a paste typed %q, in mode %v", m.del.typed, m.mode)
	}
}

// TestALateReviewIsLetGo leaves the review while it is measured. What comes then is not shown,
// and not in the next one either.
func TestALateReviewIsLetGo(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 120, 32)
	m = run(t, m, "d")
	m, late := press(t, m, "c")
	m, _ = press(t, m, "esc")
	m = step(m, late)
	if m.mode != modeMain || m.del.plan != nil {
		t.Errorf("mode %v, plan %v", m.mode, m.del.plan)
	}
	m = run(t, m, "d", "down", "d")
	m, now := press(t, m, "c")
	m = step(m, late)
	if m.del.plan != nil {
		t.Errorf("the review shows the one before it: %v", m.del.plan.Items[0].Path)
	}
	m = step(m, now)
	if m.del.plan == nil || m.del.plan.Items[0].Path != "/srv/git" {
		t.Errorf("%+v", m.del.plan)
	}
}

// TestWhatStaysIsInTheReview marks what can be deleted and what cannot.
func TestWhatStaysIsInTheReview(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := run(t, screenOf(t, w, 120, 32), "d", "down", "down", "d", "c")
	if s := text(m); !strings.Contains(s, "1 entry to delete  ·  1 stays ") || !strings.Contains(s, "Type yes to delete 462 files and folders for good: ___") || !strings.Contains(s, "/srv: 18.0G free now, and 148G comes back.") {
		t.Errorf("%s", s)
	}
	m = run(t, m, "down")
	if s := text(m); !strings.Contains(s, "It stays: another filesystem is in it") {
		t.Errorf("%s", s)
	}
	if m = run(t, m, "y", "e", "s", "enter"); m.mode != modeDeleted || len(w.deleted) != 1 || !slices.Equal(w.deleted[0], []string{"/srv/backup"}) {
		t.Errorf("deleted %v", w.deleted)
	}
	// A program that writes into it is named, and what it holds then.
	m = run(t, screenOf(t, w, 120, 32), "end", "up", "up", "up", "up", "up", "d", "c")
	if s := text(m); !strings.Contains(s, "/srv/www/ (java 2481)") || !strings.Contains(s, "In use by java 2481.") {
		t.Errorf("%s", s)
	}
	// With more room for the name, the note is whole.
	if s := text(run(t, screenOf(t, w, 160, 32), "end", "up", "up", "up", "up", "up", "d", "c")); !strings.Contains(s, "/srv/www/ (in use by java 2481)") {
		t.Errorf("%s", s)
	}
	m = run(t, m, "y", "e", "s", "enter")
	if s := text(m); !strings.Contains(s, "  /srv/www/\n") && !strings.Contains(s, "  /srv/www/ ") || !strings.Contains(s, "still hold open take 2.0G") {
		t.Errorf("%s", s)
	}
}

// TestWhatWasDeletedLeavesTheTable deletes a folder and a file in it that is open, and goes
// back: both are gone before anything was measured again, and after it.
func TestWhatWasDeletedLeavesTheTable(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 120, 32)
	m = run(t, m, "d", "right", "c", "y", "e", "s", "enter")
	if m.mode != modeDeleted || len(m.marks) > 0 {
		t.Fatalf("mode %v, marks %q", m.mode, marked(m))
	}
	m, again := press(t, m, "esc")
	check := func(when string) {
		t.Helper()
		if s := text(m); m.mode != modeMain || len(m.stack) != 1 || strings.Contains(s, "backup") || !strings.Contains(s, "git/") {
			t.Errorf("%s: mode %v, %d deep\n%s", when, m.mode, len(m.stack), s)
		}
	}
	check("before it is measured again")
	if s := text(m); !m.scanning || !strings.Contains(s, "Measuring again") {
		t.Errorf("%s", s)
	}
	m = step(m, again)
	check("after it")
	if s := text(m); m.scanning || len(m.gone) > 0 || !strings.Contains(s, "OF 154G") || !strings.Contains(s, "measured at") {
		t.Errorf("gone %v\n%s", m.gone, s)
	}
	// One of the files.
	m = run(t, m, "end", "up", "up", "right", "down", "d", "c", "y", "e", "s", "enter")
	m, again = press(t, m, "esc")
	for _, when := range []string{"before", "after"} {
		if s := text(m); !m.inFiles || strings.Contains(s, "packages.tar.zst") || !strings.Contains(s, "restore-test.img") || !strings.Contains(s, "README") || strings.Contains(s, "more") {
			t.Errorf("%s it is measured again:\n%s", when, s)
		}
		m = withFiles(step(m, again))
	}
	// Beside the row of the files it is not named any more either.
	back, _ := press(t, run(t, screenOf(t, w, 120, 32), "end", "up", "up", "right", "down", "d", "c", "y", "e", "s", "enter"), "esc")
	if s := text(run(t, back, "left")); !strings.Contains(s, "Largest files") || strings.Contains(s, "packages.tar.zst") {
		t.Errorf("%s", s)
	}
	// The row after the one that went is selected.
	if r, _ := m.selected(); r.name != "README" {
		t.Errorf("%q is selected", r.name)
	}
}

// TestAScanFromBeforeIsNotShown deletes while a scan runs. What that finds would bring back
// what is gone.
func TestAScanFromBeforeIsNotShown(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 120, 32)
	m = run(t, m, "d", "c", "y", "e", "s", "enter")
	m, old := press(t, m, "esc")
	// What was found by then has only the first one gone.
	found := old()
	m = run(t, m, "d", "c", "y", "e", "s", "enter")
	next, _ := m.Update(found)
	m = next.(model)
	if len(m.gone) != 2 {
		t.Errorf("gone %v", m.gone)
	}
	m, _ = press(t, m, "esc")
	if next, _ = m.Update(found); strings.Contains(text(next.(model)), "git/") {
		t.Error("what was deleted is back")
	}
}

// slow is the demo with a deletion that goes on until it is stopped.
type slow struct{ *Demo }

func (slow) Delete(ctx context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result {
	p.Items.Store(100)
	<-ctx.Done()
	return &remove.Result{Items: 100, Disk: 5 << 20, Stopped: true}
}

// TestADeletionCanBeStopped presses Esc, q and Ctrl-C in the middle of one. Other keys do nothing
// then.
func TestADeletionCanBeStopped(t *testing.T) {
	for _, k := range []string{"esc", "q", "ctrl+c"} {
		t.Run(k, func(t *testing.T) { aDeletionCanBeStopped(t, k) })
	}
}

func aDeletionCanBeStopped(t *testing.T, k string) {
	m := screenOf(t, slow{NewDemo()}, 120, 32)
	m = run(t, m, "d", "c")
	m, cmd := press(t, m, "y", "e", "s", "enter")
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	for m.del.progress.Items.Load() == 0 {
	}
	m, _ = press(t, m, "d", "enter", "left", "r", "c")
	if s := text(m); m.mode != modeDelete || !strings.Contains(s, "100 of 462 files and folders") {
		t.Errorf("mode %v\n%s", m.mode, s)
	}
	m, quit := press(t, m, k)
	// What is gone is told first, and q leaves the page with it.
	if quit != nil {
		t.Errorf("%s leaves the screen", k)
	}
	// Where the disk does not answer, the second Ctrl-C ends it.
	if _, quit := press(t, m, "ctrl+c"); quit == nil {
		t.Error("it cannot be left")
	}
	next, _ := m.Update(<-done)
	m = next.(model)
	if s := text(m); m.mode != modeDeleted || !strings.Contains(s, "Deleted 100 files and folders") || !strings.Contains(s, "stopped") {
		t.Errorf("mode %v\n%s", m.mode, s)
	}
	// What was not deleted is still in the table.
	if m, _ = press(t, m, "esc"); !strings.Contains(text(m), "backup/") {
		t.Error("the folder left the table")
	}
}

// TestAScreenThatEndsInADeletionSaysSo ends the program in the middle of one, as a signal does.
func TestAScreenThatEndsInADeletionSaysSo(t *testing.T) {
	m := run(t, screenOf(t, slow{NewDemo()}, 120, 32), "d", "c")
	if err := m.cut(); err != nil {
		t.Errorf("before it: %v", err)
	}
	m, cmd := press(t, m, "y", "e", "s", "enter")
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	for m.del.progress.Items.Load() == 0 {
	}
	if err := m.cut(); err == nil || err.Error() != "the deletion was stopped: 100 files and folders are gone, and the rest is still there" {
		t.Errorf("%v", err)
	}
	// It has ended by then, and was told to.
	var end tea.Msg
	select {
	case end = <-done:
	case <-time.After(time.Second):
		t.Fatal("the deletion goes on")
	}
	next, _ := m.Update(end)
	if err := next.(model).cut(); err != nil {
		t.Errorf("after it: %v", err)
	}
}

// failed is the demo with one that could not be deleted.
type failed struct{ *Demo }

func (f failed) Delete(ctx context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result {
	r := f.Demo.Delete(ctx, plan, p)
	r.Left = []remove.Left{{Path: "/srv/one", Err: errors.New("busy")}}
	return r
}

// TestAScreenThatEndsAfterADeletionSaysSo ends the program when all is gone, and nobody has seen
// the result.
func TestAScreenThatEndsAfterADeletionSaysSo(t *testing.T) {
	demo := NewDemo()
	for end, b := range map[string]Backend{"files and folders are gone": demo, "files and folders are gone, 1 could not be deleted": failed{demo}} {
		m, cmd := press(t, run(t, screenOf(t, b, 120, 32), "d", "c"), "y", "e", "s", "enter")
		cmd()
		if err := m.cut(); err == nil || !strings.HasPrefix(err.Error(), "the screen was closed before the result: ") || !strings.HasSuffix(err.Error(), end) {
			t.Errorf("%v, want %q", err, end)
		}
	}
}

// TestReadOnlyHasNoKeyThatDeletes presses them all.
func TestReadOnlyHasNoKeyThatDeletes(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := screenOf(t, w, 160, 60)
	m.readOnly = true
	m = run(t, m, "d", "c", "y", "e", "s", "enter")
	if len(m.marks)+len(w.looked)+len(w.deleted) > 0 {
		t.Errorf("marks %q, looked at %v, deleted %v", marked(m), w.looked, w.deleted)
	}
	if s := text(m); strings.Contains(s, " mark ") {
		t.Errorf("%s", s)
	}
	if s := text(run(t, m, "?")); strings.Contains(s, "delete PATH") || strings.Contains(s, "mark to delete") {
		t.Errorf("%s", s)
	}
}

// TestAReviewThatFailsSaysWhy has a system that does not tell what is mounted.
func TestAReviewThatFailsSaysWhy(t *testing.T) {
	w := &watched{Demo: NewDemo(), refuse: errors.New("no table of mounts")}
	m := screenOf(t, w, 80, 24)
	m = run(t, m, "d", "c", "y", "e", "s", "enter")
	if s := text(m); m.mode != modeReview || !strings.Contains(s, "no table of mounts") || len(w.deleted) > 0 {
		t.Errorf("mode %v\n%s", m.mode, s)
	}
	if m = run(t, m, "esc"); m.mode != modeMain || marked(m) != "backup" {
		t.Errorf("mode %v, marks %q", m.mode, marked(m))
	}
}

// vanished is the demo with a folder that can be measured once, and is gone then.
type vanished struct {
	*watched
	scans *int
}

func (v vanished) Scan(ctx context.Context, top string, o scan.Options, p *scan.Progress) (*scan.Result, error) {
	if *v.scans++; *v.scans > 1 {
		return nil, errors.New("no such folder")
	}
	return v.watched.Scan(ctx, top, o, p)
}

// TestAFolderThatIsGoneHasNothingToDelete marks something in a folder that cannot be measured
// again.
func TestAFolderThatIsGoneHasNothingToDelete(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	m := run(t, screenOf(t, vanished{w, new(int)}, 120, 32), "d", "right", "r")
	if m.res != nil || len(m.marks) == 0 {
		t.Fatalf("a result %v, marks %q", m.res != nil, marked(m))
	}
	m = run(t, m, "c", "y", "e", "s", "enter", "d", "left", "right", "down", "s")
	if s := text(m); m.mode != modeMain || len(w.looked)+len(w.deleted) > 0 || !strings.Contains(s, "no such folder") || strings.Contains(s, "marked to delete") {
		t.Errorf("mode %v, looked at %v\n%s", m.mode, w.looked, s)
	}
}

// TestNoOtherWayToDelete presses thousands of keys at random, also while something is measured.
// Whenever something is deleted, it is what the review shows and what is marked, the word was
// typed letter by letter, and Enter pressed.
func TestNoOtherWayToDelete(t *testing.T) {
	keys := []string{"up", "down", "left", "right", "enter", "esc", "backspace", "pgup", "pgdown", "home", "end", "s", "n", "?", "r", "d", "c", "y", "e", "s", "y", "e", "s", "enter", "d", "down", "c"}
	times := 0
	for seed := range uint64(4) {
		r := rand.New(rand.NewPCG(seed, 3))
		w := &watched{Demo: NewDemo()}
		m := screenOf(t, w, 60+r.IntN(80), 12+r.IntN(30))
		var waiting tea.Cmd
		for range 1000 {
			k := keys[r.IntN(len(keys))]
			// By chance alone the word comes up once in thousands of keys.
			if m.mode == modeReview && r.IntN(4) > 0 {
				k = append(strings.Split(word, ""), "enter")[len(m.del.typed)]
			}
			was := m
			shown := text(m)
			var cmd tea.Cmd
			m, cmd = press(t, m, k)
			if before := len(w.deleted); m.mode == modeDelete && was.mode != modeDelete {
				var going []string
				for _, it := range was.del.plan.Going() {
					going = append(going, it.Path)
					if _, ok := was.markOf(it.Path); !ok {
						t.Fatalf("seed %d: %s goes without a mark", seed, it.Path)
					}
				}
				m = step(m, cmd)
				if k != "enter" || was.mode != modeReview || was.del.typed != word || !strings.Contains(shown, "yes") || len(w.deleted) != before+1 || !slices.Equal(w.deleted[before], going) {
					t.Fatalf("seed %d: %q in mode %v with %q typed deleted %v of %v\n%s", seed, k, was.mode, was.del.typed, w.deleted[before:], going, shown)
				}
				times++
				continue
			} else if len(w.deleted) != before {
				t.Fatalf("seed %d: %q deleted %v", seed, k, w.deleted)
			}
			// What was started ends now, or after some more keys.
			if cmd != nil && m.busy() {
				waiting = cmd
			}
			if waiting != nil && r.IntN(3) > 0 {
				m, waiting = step(m, waiting), nil
			}
			m = withFiles(m)
			if lines := strings.Split(text(m), "\n"); len(lines) != m.height {
				t.Fatalf("seed %d: %d lines", seed, len(lines))
			}
		}
	}
	if times < 20 {
		t.Errorf("only %d deletions were tried", times)
	}
}

// TestATooSmallScreenDeletesNothing makes the screen so small that only a line about that is on
// it. Keys have no effect then that nobody sees.
func TestATooSmallScreenDeletesNothing(t *testing.T) {
	w := &watched{Demo: NewDemo()}
	resize := func(m model, width, height int) model {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
		return next.(model)
	}
	for _, size := range [][2]int{{smallestW - 1, 32}, {120, smallestH - 1}} {
		m := resize(screenOf(t, w, 120, 32), size[0], size[1])
		m = run(t, m, "d", "c", "y", "e", "s", "enter")
		if len(m.marks)+len(w.looked)+len(w.deleted) > 0 {
			t.Errorf("%v: marks %q, looked at %v, deleted %v", size, marked(m), w.looked, w.deleted)
		}
		// With the word typed before, and the list gone since.
		m = run(t, resize(m, 120, 32), "d", "c", "y", "e", "s")
		if m.del.typed != word {
			t.Fatalf("typed %q", m.del.typed)
		}
		m = run(t, resize(m, size[0], size[1]), "enter")
		m = run(t, resize(m, 120, 32), "enter")
		if m.mode != modeReview || m.del.typed != "" || len(w.deleted) > 0 {
			t.Errorf("%v: mode %v, typed %q, deleted %v", size, m.mode, m.del.typed, w.deleted)
		}
		// It can be left all the same.
		if m = run(t, resize(m, size[0], size[1]), "esc"); m.mode != modeMain {
			t.Errorf("%v: mode %v after esc", size, m.mode)
		}
		w.looked = nil
	}
}

// TestALetterThatDoesNotCountSaysSo types in capitals, and with another alphabet on.
func TestALetterThatDoesNotCountSaysSo(t *testing.T) {
	const said = "only yes, in small letters"
	for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 16}, {smallestW, smallestH}} {
		aLetterThatDoesNotCountSaysSo(t, run(t, screenOf(t, &watched{Demo: NewDemo()}, size[0], size[1]), "d", "c"), said)
	}
}

func aLetterThatDoesNotCountSaysSo(t *testing.T, m model, said string) {
	t.Helper()
	for _, c := range []struct {
		key  string
		want bool
	}{{"Y", true}, {"y", false}, {"ㄷ", true}, {"down", false}, {"x", true}, {"y", false}, {"e", false}, {"s", false}} {
		m = run(t, m, c.key)
		if got := strings.Contains(text(m), said); got != c.want {
			t.Errorf("after %q: %v\n%s", c.key, got, text(m))
		}
	}
}

// parted is the demo with plans of more than one disk, of which something stays.
type parted struct{ *Demo }

func (parted) Look(context.Context, string, []string, *scan.Progress) (*remove.Plan, error) {
	size := func(n int64) ledger.Bytes { return ledger.Exactly(n) }
	one := remove.MadeUp([]*remove.Item{{
		Given: "/srv/backup", Path: "/srv/backup", Fixed: 3, FixedAt: "/srv/backup/daily",
		Sizes: tree.Sizes{Disk: size(8 << 20), Apparent: size(8 << 20), Freed: size(8 << 20), Inodes: size(40)},
	}}, mounts.Disk{Path: "/srv", Mount: "/srv"}, mounts.Usage{Free: 1 << 30, Size: 4 << 30}, time.Now())
	two := remove.MadeUp([]*remove.Item{{
		Given: "/srv/mnt/b", Path: "/srv/mnt/b",
		Sizes: tree.Sizes{Disk: size(3 << 20), Apparent: size(3 << 20), Freed: size(3 << 20), Inodes: size(2)},
	}}, mounts.Disk{Path: "/srv/mnt", Mount: "/srv/mnt"}, mounts.Usage{Free: 2 << 30, Size: 4 << 30}, time.Now())
	one.Items, one.Disks = append(one.Items, two.Items...), append(one.Disks, two.Disks...)
	one.Unseen = 2
	return one, nil
}

// TestEachDiskIsInTheReview marks on two disks, with something in one that has to stay.
func TestEachDiskIsInTheReview(t *testing.T) {
	for _, width := range []int{60, 80, 120, 160} {
		m := run(t, screenOf(t, parted{NewDemo()}, width, 24), "d", "c")
		s := strings.Join(strings.Fields(text(m)), " ")
		for _, want := range []string{"/srv: 1.0G free now, and up to 8.0M comes back.", "/srv/mnt: 2.0G free now, and 3.0M comes back.", "3 files and folders cannot be deleted,", "≤8.0M", "2 programs could not be looked at"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d wide: %q is missing\n%s", width, want, text(m))
			}
		}
	}
}

// lost is the demo with a deletion that leaves many files.
type lost struct{ *Demo }

func (lost) Delete(_ context.Context, plan *remove.Plan, _ *remove.Progress) *remove.Result {
	r := &remove.Result{Items: 100, Disk: 5 << 20, Gone: plan.Going()}
	for i := range 30 {
		r.Left = append(r.Left, remove.Left{Path: fmt.Sprintf("/srv/backup/a name that takes more than a line of a narrow screen/%d", i), Err: errors.New("no")})
	}
	for i := range 4 {
		r.Held = append(r.Held, remove.Held{Path: fmt.Sprintf("/srv/backup/held%d", i), Disk: 1 << 20, By: []remove.Program{{PID: 7, Name: "tail", Files: 1}}})
	}
	return r
}

// TestTheWholeResultCanBeRead scrolls through a result on the smallest screen.
func TestTheWholeResultCanBeRead(t *testing.T) {
	m := run(t, screenOf(t, lost{NewDemo()}, smallestW, smallestH), "d", "c", "y", "e", "s", "enter")
	if s := text(m); m.mode != modeDeleted || !strings.Contains(s, "Deleted 100 files") || !strings.Contains(s, "scroll") || strings.Contains(s, "held3") {
		t.Fatalf("mode %v\n%s", m.mode, s)
	}
	// What there is to know stands before the names of what is gone.
	all := ansi.Strip(strings.Join(m.resultLines(), "\n"))
	if free, left, held, gone := strings.Index(all, "free"), strings.Index(all, "Could not be deleted"), strings.Index(all, "held0"), strings.Index(all, "What is gone:"); free < 0 || left < free || held < left || gone < held {
		t.Errorf("free at %d, left at %d, held at %d, gone at %d\n%s", free, left, held, gone, all)
	}
	seen := text(m)
	for range len(m.resultLines()) {
		m = run(t, m, "down")
		seen += text(m)
	}
	for _, want := range []string{"held0", "held3", "Could not be deleted", "screen/0: no", "screen/29: no"} {
		if !strings.Contains(seen, want) {
			t.Errorf("%q is never seen", want)
		}
	}
	if end := text(m); text(run(t, m, "pgdown")) != end || text(run(t, m, "pgdown", "up")) == end || text(run(t, m, "up")) == end || text(run(t, m, "home", "end")) != end || !strings.Contains(text(run(t, m, "home")), "Deleted 100") {
		t.Error("it goes past the end")
	}
	// It starts at its first line, however far down the list before it was.
	m = run(t, screenOf(t, lost{NewDemo()}, smallestW, smallestH), "d", "down", "d", "down", "down", "d", "down", "d", "c", "end")
	if m.del.off == 0 {
		t.Fatal("the list does not scroll")
	}
	if s := text(run(t, m, "y", "e", "s", "enter")); !strings.Contains(s, "Deleted 100 files") {
		t.Errorf("%s", s)
	}
	// Where all of it fits, nothing scrolls.
	m = run(t, screenOf(t, NewDemo(), 120, 32), "d", "c", "y", "e", "s", "enter")
	if s := text(m); strings.Contains(s, "scroll") || text(run(t, m, "down")) != s {
		t.Errorf("%s", s)
	}
}

// TestKeysWithNoEffectAreNotNamed looks at the key line on a row that cannot be marked, and in a
// list with nothing to open.
func TestKeysWithNoEffectAreNotNamed(t *testing.T) {
	m := screenOf(t, NewDemo(), 160, 32)
	for _, c := range []struct {
		keys       string
		mark, open bool
	}{{"home", true, true}, {"end up up", false, true}, {"right", true, false}, {"left home d", false, true}, {"right", false, true}} {
		m = run(t, m, strings.Fields(c.keys)...)
		lines := strings.Split(strings.TrimRight(text(m), "\n "), "\n")
		last := lines[len(lines)-1]
		if strings.Contains(last, " mark") != c.mark || strings.Contains(last, " open") != c.open {
			t.Errorf("after %q: %s", c.keys, last)
		}
	}
	// A mark is taken off by the same key.
	if s := text(run(t, m, "left")); !strings.Contains(s, " unmark") {
		t.Errorf("%s", s)
	}
}

// long is the demo with plans of many folders, whose paths differ in the middle.
type long struct{ *Demo }

func (long) Look(context.Context, string, []string, *scan.Progress) (*remove.Plan, error) {
	var items []*remove.Item
	for i := range 40 {
		at := fmt.Sprintf("/srv/%s/%02d/%s", strings.Repeat("folder-", 8), i, strings.Repeat("in-it-", 6))
		items = append(items, &remove.Item{Given: at, Path: at})
	}
	p := remove.MadeUp(items, mounts.Disk{Path: "/srv", Mount: "/srv"}, mounts.Usage{}, time.Now())
	p.Unseen = 1
	return p, nil
}

// TestTheSelectedPathIsWhole goes through paths that are longer than the list is wide. All that
// stands under the list has to be on the screen as well.
func TestTheSelectedPathIsWhole(t *testing.T) {
	for _, size := range [][2]int{{60, 24}, {80, 24}, {120, 30}} {
		m := run(t, screenOf(t, long{NewDemo()}, size[0], size[1]), "d", "c")
		for range 7 {
			m = run(t, m, "down")
		}
		s, at := text(m), m.del.plan.Items[7].Path
		// The path is over several lines, on the right of a wide screen.
		var lines strings.Builder
		for _, l := range strings.Split(s, "\n") {
			if i := strings.LastIndex(l, "│"); i >= 0 {
				l = l[i+len("│"):]
			}
			lines.WriteString(strings.TrimSpace(l))
		}
		if !strings.Contains(lines.String(), at) {
			t.Errorf("%v: %s is nowhere whole\n%s", size, at, s)
		}
		for _, want := range []string{"/srv: ", "more", "1 program could not be looked at", "Type yes to delete"} {
			if !strings.Contains(strings.Join(strings.Fields(s), " "), want) {
				t.Errorf("%v: %q is missing\n%s", size, want, s)
			}
		}
	}
}

// BenchmarkTheResult draws the page with as much as it lists.
func BenchmarkTheResult(b *testing.B) {
	m := newModel(b.Context(), NewDemo(), "/srv")
	m.width, m.height, m.mode = 100, 30, modeDeleted
	m.del.plan, _ = parted{}.Look(b.Context(), "", nil, nil)
	m.del.result = &remove.Result{}
	for i := range 10_000 {
		m.del.result.Left = append(m.del.result.Left, remove.Left{Path: fmt.Sprintf("/srv/backup/some folder/another/%d", i), Err: errors.New("no")})
	}
	for b.Loop() {
		_ = m.View()
	}
}

// half is the demo with a plan in which one is gone already, and one stays.
type half struct{ *Demo }

func (half) Look(context.Context, string, []string, *scan.Progress) (*remove.Plan, error) {
	gone := &fs.PathError{Op: "open", Path: "/srv/a", Err: syscall.ENOENT}
	items := []*remove.Item{{Given: "/srv/a", Path: "/srv/a", Err: gone}, {Given: "/srv/b", Path: "/srv/b", Err: remove.ErrSystem}, {Given: "/srv/c", Path: "/srv/c"}}
	return remove.MadeUp(items, mounts.Disk{Path: "/srv", Mount: "/srv"}, mounts.Usage{}, time.Now()), nil
}

// TestWhatIsGoneAlreadyDoesNotStay reviews something that went after it was marked.
func TestWhatIsGoneAlreadyDoesNotStay(t *testing.T) {
	m := run(t, screenOf(t, half{NewDemo()}, 120, 32), "d", "c")
	if s := text(m); !strings.Contains(s, "1 entry to delete  ·  1 stays") || !strings.Contains(s, "gone already") || !strings.Contains(s, "It is not there any more.") || strings.Contains(s, "no such file") {
		t.Errorf("%s", s)
	}
	if s := text(run(t, m, "down")); !strings.Contains(s, "It stays: the system needs it.") {
		t.Errorf("%s", s)
	}
}
