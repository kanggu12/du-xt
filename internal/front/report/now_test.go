package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// watched is a watch of a disk that grew 10M in 2 seconds: a log, a deleted file
// still written, and a folder where a program made many small files.
func watched() *now.Result {
	const m = 1 << 20
	writer := []now.Proc{{PID: 42, Name: "app"}}
	r := &now.Result{
		Disk:   mounts.Disk{Path: "/data/x", Mount: "/data", Type: "ext4", Source: "/dev/sdb1"},
		Took:   2 * time.Second,
		Before: mounts.Usage{Used: 100 * m, Free: 900 * m},
		After:  mounts.Usage{Used: 110 * m, Free: 890 * m},
		Files: []now.File{
			{Path: "/data/app/app.log", Grew: ledger.Exactly(13 * m / 2), Disk: 50 * m, By: writer},
			{Path: "/data/app/old.log", Deleted: true, Grew: ledger.Exactly(m / 2), Disk: 30 * m, By: writer},
			{Path: "/data/db/table", Grew: ledger.Between(0, 4*m, ledger.Rewritten), Disk: 4 * m, By: []now.Proc{{PID: 7, Name: "db"}, {PID: 8}}},
		},
		Held: []now.File{{Path: "/data/app/old.log", Deleted: true, Disk: 30 * m, By: writer}},
		Gone: 3,
	}
	// Small files beside the log, which keeps a line of its own.
	for _, name := range []string{"a", "b", "c"} {
		r.Files = append(r.Files, now.File{Path: "/data/app/" + name, New: true, Grew: ledger.Exactly(4096), Disk: 4096, By: writer})
	}
	for i := range 6 {
		r.Files = append(r.Files, now.File{Path: fmt.Sprintf("/data/cache/%d.tmp", i), New: true, Grew: ledger.Exactly(m / 2), Disk: m / 2, By: []now.Proc{{PID: 9, Name: "worker"}}})
	}
	return r
}

// table writes a watch at a width.
func table(r *now.Result, width int) string {
	var b strings.Builder
	NowTable{W: &b, Width: width}.Add(r)
	return b.String()
}

func TestNowTable(t *testing.T) {
	out := table(watched(), 0)
	// Spaces that line up the columns are one here: the columns are checked
	// below.
	flat := regexp.MustCompile(` +`).ReplaceAllString(out, " ")
	for _, want := range []string{
		"/data (ext4, /dev/sdb1) grew 10.0M in 2 seconds, 5.0M a second.\n",
		"At that rate its 890M free is full in 2 minutes.\n",
		// The largest growth first.
		"\n GREW DISK BY NAME\n 6.5M 50.0M app 42 /data/app/app.log\n",
		// Many small files of one folder are one line.
		"\n 3.0M 3.0M worker 9 /data/cache/ (6 files, 6 new)\n",
		// A deleted file is never one of them, however small.
		"\n 512K 30.0M app 42 /data/app/old.log (deleted, still open)\n",
		"\n12.0K 12.0K app 42 /data/app/ (3 files, 3 new)\n",
		// The program that wrote it, and how many more.
		"\n ≥0 4.0M db 7 +1 /data/db/table\n",
		"\nThe files above explain all of it.\n",
		"≥ means at least",
		"3 older files were deleted.",
		"Deleted files that programs still hold open take 30.0M.",
		"\n30.0M app 42 /data/app/old.log\n",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	for _, not := range []string{"could not be looked at", "Only files held open", "dropped"} {
		if strings.Contains(out, not) {
			t.Errorf("%q in\n%s", not, out)
		}
	}
	// The sizes end, and the paths start, in one column.
	var ends, starts []int
	// The five lines below the head of the table.
	for _, line := range strings.Split(out, "\n")[4:9] {
		ends = append(ends, ansi.StringWidth(strings.Fields(line)[0])+strings.Index(line, strings.Fields(line)[0]))
		starts = append(starts, ansi.StringWidth(line[:strings.Index(line, "/data")]))
	}
	if len(slices.Compact(ends)) != 1 || len(slices.Compact(starts)) != 1 {
		t.Errorf("not in columns: ends %v, starts %v\n%s", ends, starts, out)
	}
}

func TestNowTableSaysWhatWasMissed(t *testing.T) {
	r := watched()
	r.Refused, r.NoEvents, r.Lost = 1, errors.New("operation not permitted"), true
	r.Files = r.Files[:1]
	out := table(r, 0)
	for _, want := range []string{
		"The files above explain 6.5M of the 10.0M it grew.",
		"1 program could not be looked at",
		"(fanotify: operation not permitted)",
		"The kernel dropped events",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "≥") {
		t.Errorf("≥ with every file exact:\n%s", out)
	}
	// A file that is a range can explain the rest, or not all of it.
	r.Files = append(r.Files, now.File{Path: "/data/db/table", Grew: ledger.Between(0, 4<<20, ledger.Rewritten), Disk: 4 << 20})
	if out := table(r, 0); !strings.Contains(out, "explain 6.5M of the 10.0M it grew for certain, and those with ≥ can explain the rest.") {
		t.Errorf("a range that covers it:\n%s", out)
	}
	r.Files[1].Grew = ledger.Between(0, 1<<20, ledger.Rewritten)
	if out := table(r, 0); !strings.Contains(out, "explain 6.5M of the 10.0M it grew.\n") {
		t.Errorf("a range that does not:\n%s", out)
	}
}

// TestAWatchThatMissedAPartIsNotComplete checks what the exit code and the JSON say of a
// watch with dropped events, and of one with programs that could not be looked at.
func TestAWatchThatMissedAPartIsNotComplete(t *testing.T) {
	for _, c := range []struct {
		lost    bool
		refused int
		want    bool
	}{{false, 0, true}, {true, 0, false}, {false, 2, false}} {
		r := watched()
		r.Lost, r.Refused = c.lost, c.refused
		var b strings.Builder
		NowJSON(&b, r)
		if NowComplete(r) != c.want || strings.Contains(b.String(), `"complete":true`) != c.want {
			t.Errorf("lost %v, %d refused: complete %v, %s", c.lost, c.refused, NowComplete(r), b.String()[:200])
		}
	}
}

// TestBtrfsCountsLater watches a Btrfs disk whose own numbers stand still while files grow.
func TestBtrfsCountsLater(t *testing.T) {
	r := watched()
	r.After = r.Before
	if out := table(r, 100); strings.Contains(out, "Btrfs") {
		t.Errorf("%s", out)
	}
	r.Disk.Type = "btrfs"
	if out := table(r, 100); !strings.Contains(out, "did not grow in 2 seconds.") || !strings.Contains(out, "Btrfs counts the space of what is written up to half a minute later.") {
		t.Errorf("%s", out)
	}
	// Its own numbers say more than the files: there is nothing to explain.
	r.After.Used += 100 << 20
	if out := table(r, 100); strings.Contains(out, "Btrfs counts") {
		t.Errorf("%s", out)
	}
}

func TestNowTableWithoutGrowth(t *testing.T) {
	r := watched()
	r.After = r.Before
	r.Files, r.Held, r.Gone = nil, nil, 0
	if out := table(r, 0); out != "/data (ext4, /dev/sdb1) did not grow in 2 seconds.\n" {
		t.Errorf("%q", out)
	}
	r.After.Used -= 1 << 30
	if out := table(r, 0); !strings.HasPrefix(out, "/data (ext4, /dev/sdb1) shrank by 1.0G in 2 seconds.\n") {
		t.Errorf("%q", out)
	}
	// A rate that leaves a year is not said in days.
	r.After = r.Before
	r.After.Used += 1
	r.After.Free = 1 << 40
	if out := table(r, 0); !strings.Contains(out, "lasts more than a year") {
		t.Errorf("%q", out)
	}
}

func TestNowTableKeepsTheEndOfALongPath(t *testing.T) {
	r := watched()
	r.Files = r.Files[:1]
	r.Files[0].Path = "/data/" + strings.Repeat("deep/", 30) + "app.log"
	out := table(r, 60)
	// Sentences may wrap in the terminal, but a line of the table may not.
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "app.log") && ansi.StringWidth(line) > 60 {
			t.Errorf("wider than 60: %q", line)
		}
	}
	if !strings.Contains(out, "…") || !strings.Contains(out, "/app.log\n") {
		t.Errorf("not cut in the middle:\n%s", out)
	}
}

// TestNowTableSaysWhatItLeavesOut shows a few of many deleted files that are held, and
// a disk that grew with no file to show for it.
func TestNowTableSaysWhatItLeavesOut(t *testing.T) {
	r := watched()
	r.Held = nil
	for i := range 12 {
		r.Held = append(r.Held, now.File{Path: fmt.Sprintf("/data/held/%d", i), Deleted: true, Disk: int64(12-i) << 20, By: []now.Proc{{PID: 9, Name: "worker"}}})
	}
	var b strings.Builder
	NowTable{W: &b, Width: 100, Rows: 9}.Add(r)
	// The files that grew have five rows, and the held ones the other four, the
	// largest first.
	if out := b.String(); strings.Count(out, "/data/held/") != 4 || !strings.Contains(out, "take 78.0M") || !strings.HasSuffix(out, "\n... and 8 more, 36.0M\n") {
		t.Errorf("%s", out)
	}
	// What is missing is too little to show in the numbers.
	r.After.Used = r.Before.Used + 10<<20 + 8192
	if out := table(r, 100); !strings.Contains(out, "The files above explain all of it.") {
		t.Errorf("%s", out)
	}
	r.After = mounts.Usage{Used: r.Before.Used}
	if out := table(r, 100); !strings.Contains(out, "did not grow in 2 seconds.\nIt is full: no space is free.\n") {
		t.Errorf("%s", out)
	}
	r = watched()
	r.Files, r.Held = nil, nil
	if out := table(r, 100); !strings.Contains(out, "No file that was seen explains the 10.0M it grew.") || strings.Contains(out, "above") {
		t.Errorf("%s", out)
	}
}

func TestNowTableInKorean(t *testing.T) {
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	out := table(watched(), 0)
	for _, want := range []string{"/data (ext4, /dev/sdb1): 10.0M 늘었습니다(2초 동안, 초당 5.0M).", "(파일 6개, 새 파일 6개)", "(지웠지만 열려 있음)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}

func TestNowJSON(t *testing.T) {
	var b strings.Builder
	r := watched()
	r.Files[0].Path = "/data/app/\xffname"
	NowJSON(&b, r)
	if strings.Count(b.String(), "\n") != 1 {
		t.Errorf("not one line: %q", b.String())
	}
	var got struct {
		Schema   int    `json:"schema"`
		Mount    string `json:"mount"`
		Complete bool   `json:"complete"`
		Seconds  float64
		Grew     int64 `json:"grew"`
		Found    struct{ Min, Max int64 }
		Events   bool `json:"events"`
		Gone     int  `json:"gone"`
		Files    []struct {
			Path       string `json:"path"`
			PathBase64 []byte `json:"path_base64"`
			Deleted    bool   `json:"deleted"`
			Grew       struct {
				Min, Max int64
				Why      []string
			}
			By []struct {
				PID  int    `json:"pid"`
				Name string `json:"name"`
			}
		}
		Held []struct{ Disk int64 }
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	if got.Schema != schema || got.Mount != "/data" || !got.Complete || got.Seconds != 2 || got.Grew != 10<<20 || !got.Events || got.Gone != 3 {
		t.Errorf("%+v", got)
	}
	// The table's range of 4M and the three small files on top of 10M.
	if got.Found.Min != 10<<20+3*4096 || got.Found.Max != 14<<20+3*4096 {
		t.Errorf("found %+v", got.Found)
	}
	if len(got.Files) != 12 || string(got.Files[0].PathBase64) != "/data/app/\xffname" || got.Files[0].By[0].Name != "app" {
		t.Errorf("files %+v", got.Files)
	}
	if f := got.Files[2]; f.Grew.Min != 0 || f.Grew.Max != 4<<20 || f.Grew.Why[0] != "rewritten" || f.By[1].Name != "" {
		t.Errorf("a range: %+v", f)
	}
	if len(got.Held) != 1 || got.Held[0].Disk != 30<<20 {
		t.Errorf("held %+v", got.Held)
	}
	// A watch that could not look at every program is not complete.
	b.Reset()
	r.Refused = 1
	NowJSON(&b, r)
	if !strings.Contains(b.String(), `"complete":false`) {
		t.Errorf("complete with a program not looked at: %s", b.String())
	}
}

// TestFilesWithoutAPathAreNotInAFolder has more files with a path too long to tell than have
// a line each. They are not in the folder one is in.
func TestFilesWithoutAPathAreNotInAFolder(t *testing.T) {
	r := &now.Result{}
	for i := range 5 {
		r.Files = append(r.Files, now.File{Grew: ledger.Exactly(1 << 20), Disk: 1 << 20, By: []now.Proc{{PID: 10 + i, Name: "app"}}})
	}
	r.After.Used = 5 << 20
	out := table(r, 0)
	if !strings.Contains(out, "(a path of over 4,096 bytes) (5 files, 0 new)") || strings.Contains(out, "./") {
		t.Error(out)
	}
}
