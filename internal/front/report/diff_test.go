package report

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// disk is sizes with only the space on disk, in K.
func disk(k int64) tree.Sizes { return tree.Sizes{Disk: ledger.Exactly(k << 10)} }

// compared is a comparison of /data a day apart.
func compared() *Compared {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.Local)
	change := func(path string, before, after int64) snap.Change {
		return snap.Change{Path: []byte(path), Before: disk(before), After: disk(after), Was: true, Is: true}
	}
	gone, made := change("tmp", 300, 0), change("new", 0, 20)
	gone.Is, made.Was = false, false
	moved := change("kept", 50, 50)
	moved.From = []byte("old")
	return &Compared{
		Path:     "/data",
		Before:   snap.Header{Top: "/data", At: now.Add(-24 * time.Hour), Complete: true},
		After:    snap.Header{Top: "/data", At: now, Complete: true},
		AfterNow: true,
		Now:      now,
		// The order snap.Compare gives.
		Changes: []snap.Change{
			change("", 1000, 1900),
			moved,
			// Nearly all of logs grew in logs/app/2026, and that is the row.
			change("logs", 100, 1300),
			change("logs/app", 90, 1250),
			change("logs/app/2026", 0, 1150),
			change("logs/web", 10, 50),
			made,
			gone,
		},
	}
}

// diffTable writes a comparison as a table.
func diffTable(c *Compared, rows int) string {
	var b strings.Builder
	DiffTable{W: &b, Width: 80, Rows: rows}.Add(c)
	return b.String()
}

func TestDiffTable(t *testing.T) {
	got := diffTable(compared(), 0)
	want := `Since the scan of 2026-12-14 09:00 (1 day ago):
BEFORE    NOW  CHANGE  NAME
  1.0M   1.9M   +900K  /data
     0   1.1M   +1.1M  logs/app/2026/
  300K      -   -300K  tmp/ (gone)
     -  20.0K  +20.0K  new/ (new)
 50.0K  50.0K       0  kept/ (moved from old/)
`
	space := regexp.MustCompile(` +`)
	if space.ReplaceAllString(got, " ") != space.ReplaceAllString(want, " ") {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// The sizes are right under their heading.
	lines := strings.Split(got, "\n")
	if end := strings.Index(lines[1], "NOW") + 3; lines[2][end-1] != 'M' || lines[4][end-1] != '-' {
		t.Errorf("not aligned:\n%s", got)
	}
}

func TestDiffTableSaysWhatIsLeftOut(t *testing.T) {
	c := compared()
	c.Before.Options = snap.Options{Exclude: []string{"*.tmp"}}
	c.After.Complete = false
	// Part of logs/app/2026 could not be read, and so of every folder above.
	for _, i := range []int{0, 2, 3, 4} {
		c.Changes[i].After.Disk = ledger.AtLeast(least(c.Changes[i].After.Disk), ledger.Unreadable)
	}
	got := diffTable(c, 2)
	for _, want := range []string{
		"≥1.9M  ≥+900K  /data",
		"≥1.1M  ≥+1.1M  logs/app/2026/",
		"... and 2 more, +20.0K",
		`The two scans counted differently, with --exclude="*.tmp" and with no options`,
		"≥ means at least",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// TestDiffSaysForWhichPathAPatternWas has the same pattern in both scans, which were given by two
// paths.
func TestDiffSaysForWhichPathAPatternWas(t *testing.T) {
	c := compared()
	c.Before.Options = snap.Options{Exclude: []string{"./x"}, As: "."}
	c.After.Options = snap.Options{Exclude: []string{"./x"}, As: "/data"}
	if got, want := diffTable(c, 2), `differently, with --exclude="./x" for "." and with --exclude="./x" for "/data"`; !strings.Contains(got, want) {
		t.Errorf("no %q in\n%s", want, got)
	}
	// Nobody knows what a program before 0.3.1 was given.
	if c.Before.Options.As = ""; strings.Contains(diffTable(c, 2), "differently") {
		t.Error("the same options differ")
	}
}

// TestDiffMarksWhichWayAChangeCanBeOff compares sizes of which one, the other or
// both miss a part. A saved scan of an ordinary user often does: one folder of
// another user is enough.
func TestDiffMarksWhichWayAChangeCanBeOff(t *testing.T) {
	exact := func(k int64) ledger.Bytes { return ledger.Exactly(k << 10) }
	open := func(k int64) ledger.Bytes { return ledger.AtLeast(k<<10, ledger.Unreadable) }
	for _, c := range []struct {
		before, after ledger.Bytes
		want          string
	}{
		{exact(10), exact(40), "+30.0K"},
		{exact(10), open(40), "≥+30.0K"},
		{open(10), exact(40), "≤+30.0K"},
		{open(40), open(10), "~-30.0K"},
	} {
		ch := snap.Change{Was: true, Is: true}
		ch.Before.Disk, ch.After.Disk = c.before, c.after
		if got := changed(ch); got != c.want {
			t.Errorf("%v to %v: %q, want %q", c.before, c.after, got, c.want)
		}
	}
	c := compared()
	c.Before.Complete, c.After.Complete = false, false
	for _, i := range []int{0, 2, 3, 4} {
		c.Changes[i].Before.Disk = ledger.AtLeast(least(c.Changes[i].Before.Disk), ledger.Unreadable)
	}
	got := diffTable(c, 2)
	// The folder that grew the most is still the first row.
	if lines := strings.Split(got, "\n"); !strings.Contains(lines[3], "≤+1.1M  logs/app/2026/") || !strings.Contains(got, "or either (~)") {
		t.Errorf("%s", got)
	}
	var b strings.Builder
	DiffCSV(&b, c)
	if !strings.Contains(b.String(), "/data,,1024000,1945600,921600,changed,,unreadable") {
		t.Errorf("%s", b.String())
	}
}

func TestDiffTableOfTwoSavedScans(t *testing.T) {
	c := compared()
	c.AfterNow = false
	c.Changes = nil
	got := diffTable(c, 0)
	if want := "From the scan of 2026-12-14 09:00 to the scan of 2026-12-15 09:00:\nNothing in /data changed.\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// TestDiffNamesTheFoldersWhenTheyDiffer compares a scan of one folder with
// another folder.
func TestDiffNamesTheFoldersWhenTheyDiffer(t *testing.T) {
	c := compared()
	if got := diffTable(c, 0); strings.Contains(got, "The scans are of") {
		t.Errorf("%s", got)
	}
	c.Before.Top = "/mnt/old"
	if got := diffTable(c, 0); !strings.Contains(got, "The scans are of two folders: /mnt/old and /data.") {
		t.Errorf("%s", got)
	}
}

func TestDiffTableInKorean(t *testing.T) {
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	got := diffTable(compared(), 0)
	for _, want := range []string{"2026-12-14 09:00 저장본(1일 전) 이후:", "전", "지금", "변화", "tmp/ (없어짐)", "new/ (새 폴더)", "kept/ (old/에서 옮김)"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

func TestDiffJSON(t *testing.T) {
	c := compared()
	c.Changes[1].From = []byte("old\xff")
	var b strings.Builder
	DiffJSON(&b, c)
	if strings.Count(b.String(), "\n") != 1 {
		t.Errorf("not one line: %q", b.String())
	}
	var got struct {
		Complete bool `json:"complete"`
		Before   struct {
			Top string
			At  time.Time
		}
		Folders []struct {
			Path       string `json:"path"`
			From       string `json:"from"`
			FromBase64 []byte `json:"from_base64"`
			Was, Is    bool
			Before     struct{ Disk struct{ Min, Max int64 } }
			Grew       struct{ Min, Max int64 }
		} `json:"folders"`
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	f := got.Folders
	if got.Before.Top != "/data" || !got.Before.At.Equal(c.Before.At) {
		t.Errorf("before: %+v", got.Before)
	}
	if !got.Complete || len(f) != 8 || f[0].Path != "." || f[0].Grew.Min != 900<<10 || f[0].Grew.Max != 900<<10 {
		t.Errorf("%+v", got)
	}
	if string(f[1].FromBase64) != "old\xff" || f[1].Before.Disk.Min != 50<<10 || f[7].Is || !f[7].Was {
		t.Errorf("%+v", f)
	}
}

func TestDiffCSV(t *testing.T) {
	var b strings.Builder
	DiffCSV(&b, compared())
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	want := []string{
		"path,path_base64,before,after,change,state,from,at_least_because,from_base64",
		"/data,,1024000,1945600,921600,changed,,,",
		"/data/kept,,51200,51200,0,moved,/data/old,,",
		"/data/new,,,20480,20480,new,,,",
		"/data/tmp,,307200,,-307200,gone,,,",
	}
	for _, w := range want {
		found := false
		for _, l := range lines {
			found = found || l == w
		}
		if !found {
			t.Errorf("no %q in\n%s", w, b.String())
		}
	}
}

// TestDiffShowsAFolderThatMovedIntoAnother moves a folder from one folder to
// another: one shrank and the other grew by it, and the row says why.
func TestDiffShowsAFolderThatMovedIntoAnother(t *testing.T) {
	c := compared()
	c.Changes = []snap.Change{
		{Path: []byte("a"), Before: disk(808), After: disk(4), Was: true, Is: true},
		{Path: []byte("b"), Before: disk(4), After: disk(808), Was: true, Is: true},
		{Path: []byte("b/big"), Before: disk(804), After: disk(804), Was: true, Is: true, From: []byte("a/big")},
	}
	got := diffTable(c, 0)
	for _, want := range []string{"-804K  a/\n", "804K  804K       0  b/big/ (moved from a/big/)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// TestDiffShowsAMoveInAFolderThatDidNotChange renames a folder in one whose size stayed: it
// is a row of its own, with its whole path.
func TestDiffShowsAMoveInAFolderThatDidNotChange(t *testing.T) {
	c := compared()
	c.Changes = []snap.Change{
		{Path: []byte("d/renamed"), Before: disk(12), After: disk(12), Was: true, Is: true, From: []byte("d/e")},
	}
	if got := diffTable(c, 0); !strings.Contains(got, "12.0K  12.0K       0  d/renamed/ (moved from d/e/)\n") {
		t.Errorf("%s", got)
	}
}

// TestDiffNamesAMoveThatARowDoesNotEndAt moves a folder into one that grew by more: that one
// is a row, and the move is one as well, without adding to the rows left out twice.
func TestDiffNamesAMoveThatARowDoesNotEndAt(t *testing.T) {
	c := compared()
	c.Changes = []snap.Change{
		{Path: []byte("a"), Before: disk(108), After: disk(4), Was: true, Is: true},
		{Path: []byte("c"), Before: disk(4), After: disk(160), Was: true, Is: true},
		{Path: []byte("c/b"), Before: disk(104), After: disk(104), Was: true, Is: true, From: []byte("a/b")},
		{Path: []byte("c/new"), After: disk(52), Is: true},
	}
	got := diffTable(c, 0)
	for _, want := range []string{"+156K  c/\n", "-104K  a/\n", "c/b/ (moved from a/b/)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	// Left out, the move is counted once, in c.
	if got := diffTable(c, 1); !strings.Contains(got, "\n... and 2 more, -104K\n") {
		t.Errorf("%s", got)
	}
}

// TestDiffTellsLeftOutMovesAsMoved moves two folders from one folder to another: when only
// those are left out, they have no size of their own to tell.
func TestDiffTellsLeftOutMovesAsMoved(t *testing.T) {
	c := compared()
	c.Changes = []snap.Change{
		{Path: []byte("c/p"), Before: disk(104), After: disk(4), Was: true, Is: true},
		{Path: []byte("c/q"), Before: disk(4), After: disk(104), Was: true, Is: true},
		{Path: []byte("c/q/x"), Before: disk(50), After: disk(50), Was: true, Is: true, From: []byte("c/p/x")},
		{Path: []byte("c/q/y"), Before: disk(50), After: disk(50), Was: true, Is: true, From: []byte("c/p/y")},
	}
	if got := diffTable(c, 2); !strings.Contains(got, "\n... and 2 more, which moved within the rows above\n") {
		t.Errorf("%s", got)
	}
}

// TestDiffSaysWhyANewerScanWasPassedOver has a newer saved scan that was stopped, or damaged.
func TestDiffSaysWhyANewerScanWasPassedOver(t *testing.T) {
	c := compared()
	c.Passed = time.Date(2026, 12, 15, 8, 0, 0, 0, time.Local)
	if got := diffTable(c, 0); !strings.Contains(got, "The scan of 2026-12-15 08:00 was stopped before its end") {
		t.Errorf("%s", got)
	}
	c.PassedDamaged = true
	if got := diffTable(c, 0); !strings.Contains(got, "The scan of 2026-12-15 08:00 cannot be read to its end") {
		t.Errorf("%s", got)
	}
}

func TestDiffTableDoesNotHideWhatWasDeleted(t *testing.T) {
	c := compared()
	made, gone := snap.Change{Path: []byte("daily/new"), After: disk(1000), Is: true}, snap.Change{Path: []byte("daily/old"), Before: disk(900), Was: true}
	c.Changes = []snap.Change{
		{Path: nil, Before: disk(1000), After: disk(1100), Was: true, Is: true},
		// 1000K came and 900K went: the folder is the row, not where the
		// most came.
		{Path: []byte("daily"), Before: disk(900), After: disk(1000), Was: true, Is: true},
		made, gone,
	}
	if got := diffTable(c, 0); !strings.Contains(got, "+100K  daily/\n") {
		t.Errorf("%s", got)
	}
	// With little gone, the new one is the row.
	c.Changes[3].Before = disk(5)
	c.Changes[1].Before = disk(5)
	if got := diffTable(c, 0); !strings.Contains(got, "daily/new/ (new)") {
		t.Errorf("%s", got)
	}
	// The one folder is the whole change, but two others changed as much
	// between them.
	c.Changes[1].Before, c.Changes[1].After = disk(1000), disk(1100)
	c.Changes[2].After, c.Changes[3].Before = disk(100), disk(95)
	c.Changes = append(c.Changes, snap.Change{Path: []byte("daily/same"), Before: disk(0), After: disk(95), Was: true, Is: true})
	if got := diffTable(c, 0); !strings.Contains(got, "  daily/\n") {
		t.Errorf("%s", got)
	}
}
