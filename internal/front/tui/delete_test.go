package tui

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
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

func (w *watched) Look(ctx context.Context, paths []string, p *scan.Progress) (*remove.Plan, error) {
	w.looked = append(w.looked, paths)
	if w.refuse != nil {
		return nil, w.refuse
	}
	return w.Demo.Look(ctx, paths, p)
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
	if s := text(m); !strings.Contains(s, "1 entry to delete  ·  1 stays ") || !strings.Contains(s, "Type yes to delete 462 files and folders for good: ___") || !strings.Contains(s, "148G comes back on /srv, 18.0G free now.") {
		t.Errorf("%s", s)
	}
	m = run(t, m, "down")
	if s := text(m); !strings.Contains(s, "It stays: another filesystem is mounted in it") {
		t.Errorf("%s", s)
	}
	if m = run(t, m, "y", "e", "s", "enter"); m.mode != modeDeleted || len(w.deleted) != 1 || !slices.Equal(w.deleted[0], []string{"/srv/backup"}) {
		t.Errorf("deleted %v", w.deleted)
	}
	// A program that writes into it is named, and what it holds then.
	m = run(t, screenOf(t, w, 120, 32), "end", "up", "up", "up", "up", "up", "d", "c")
	if s := text(m); !strings.Contains(s, "/srv/www/ (open in java 2481)") || !strings.Contains(s, "Open in java 2481.") {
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

// TestADeletionCanBeStopped presses Esc in the middle of one. Other keys do nothing then.
func TestADeletionCanBeStopped(t *testing.T) {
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
	m, _ = press(t, m, "esc")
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
