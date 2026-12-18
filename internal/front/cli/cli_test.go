//go:build linux

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// call runs a command line in a folder, as if its output went to a terminal of the
// given width, or to a file for 0.
func call(t *testing.T, dir string, width int, args ...string) (code int, out, errOut string) {
	t.Helper()
	t.Chdir(dir)
	var o, e bytes.Buffer
	code = run(args, streams{out: &o, err: &e, outWidth: width, outHeight: 24})
	return code, o.String(), e.String()
}

// folder is a small tree: a (one file), b.txt, and a link to a.
func folder(t *testing.T) string {
	tr := fstree.New(t)
	tr.File("a/file", 100_000)
	tr.File("b.txt", 10)
	tr.Symlink("a", "link")
	tr.Settle()
	return tr.Path
}

func TestCommandLines(t *testing.T) {
	dir := folder(t)
	for _, c := range []struct {
		args string
		code int
		// out and errOut are text the two streams have to contain. An empty one
		// has to stay empty.
		out, errOut string
	}{
		{"version", exitDone, "duxt ", ""},
		{"--version", exitDone, "duxt ", ""},
		{"-v", exitDone, "duxt ", ""},
		{"--help", exitDone, "duxt [folder ...]", ""},
		{"check --help", exitDone, "--max", ""},
		{"a", exitDone, "\ta\n", ""},
		{"-sh a", exitDone, "\ta\n", ""},
		{"gone", exitIncomplete, "", "gone: no such file"},
		{"--no-such-option", exitUsage, "", "--no-such-option"},
		{"version now", exitUsage, "", "version takes nothing"},
		{"-s -a a", exitUsage, "", "-a"},
		{"-s -d 2 a", exitUsage, "", "-d 2"},
		// As it was typed, larger than a depth here.
		{"-s -d 99999999999 a", exitUsage, "", "not -d 99999999999\n"},
		{"-d -1 a", exitUsage, "", "depth"},
		{"-B lots a", exitUsage, "", "lots"},
		{"-t -0 a", exitUsage, "", "-0"},
		{"-j -1 a", exitUsage, "", "jobs"},
		{"--time-limit -1s a", exitUsage, "", "not a length of time"},
		{"--time-limit soon a", exitUsage, "", "soon"},
		{"--json --csv a", exitUsage, "", "--csv"},
		{"--json -c a", exitUsage, "", "--total"},
		{"-X gone a", exitUsage, "", "gone"},
		{"check a", exitUsage, "", "--max"},
		{"check --max=lots a", exitUsage, "", "lots"},
		{"check --max=1G a", exitDone, "within the limit of 1G", ""},
		{"check --max=1K a b.txt", exitOver, "a: 104K, over the limit of 1K", ""},
		{"check --max=1K --apparent-size b.txt", exitDone, "b.txt: 10, within", ""},
		// Over the limit is certain, whatever else went wrong.
		{"check --max=1K gone a", exitOver, "over", "gone"},
		{"check --max=1G gone a", exitIncomplete, "within", "gone"},
		{"grew --help", exitDone, "--since", ""},
		{"grew a", exitDone, "NEW", ""},
		{"grew --since 7d --json a", exitDone, `"since":`, ""},
		{"grew --csv a", exitDone, "path,path_base64,new,written,disk", ""},
		{"grew --since soon a", exitUsage, "", "not a time"},
		{"grew --since 2999-01-01 a", exitUsage, "", "future"},
		{"grew --since 0d a", exitUsage, "", "length of time"},
		{"grew --json --csv a", exitUsage, "", "--csv"},
		{"grew --json gone", exitIncomplete, `"error":`, "gone"},
		{"now --help", exitDone, "--for", ""},
		{"now --for 900ms a", exitUsage, "", "--for"},
		{"now --for soon a", exitUsage, "", "--for"},
		{"now a b.txt", exitUsage, "", "one folder"},
		{"now gone", exitIncomplete, "", "gone: no such file"},
		{"by --help", exitDone, "owner|group", ""},
		{"by a", exitUsage, "", "owner or group"},
		{"by owner --json --csv a", exitUsage, "", "--csv"},
		{"browse --help", exitDone, "browse [folder]", ""},
		{"browse a b.txt", exitUsage, "", "one folder"},
		{"browse --theme blue a", exitUsage, "", "dark or light"},
		{"browse --snapshot 80 a", exitUsage, "", "120x32"},
		{"browse --snapshot 80x0 a", exitUsage, "", "120x32"},
		{"browse --demo --snapshot 80x24 --keys sideways /srv", exitUsage, "", "no key"},
		{"browse --demo --snapshot 100x24 --keys down,right /srv", exitDone, "/srv/git", ""},
		{"browse --snapshot 100x24 --keys right a", exitDone, "file", ""},
		// A link is measured as du does in lines, and followed everywhere else.
		{"-a --inodes link", exitDone, "1\tlink\n", ""},
		{"-a --inodes -D link", exitDone, "2\tlink\n", ""},
		{"--json link", exitDone, `"inodes":{"min":2,"max":2}`, ""},
		{"check --max=1K link", exitOver, "link: ", ""},
		{"save -o /dev/null link", exitDone, "1 folder, 1", ""},
		{"by owner --csv link", exitDone, ",2,\n", ""},
		{"browse --snapshot 100x24 link", exitDone, "(1 file)", ""},
		// du says nothing when the patterns leave out what is given.
		{"-s --exclude=a a", exitDone, "", ""},
		{"check --max=1 --exclude=a a", exitUsage, "", "left out by --exclude"},
		{"save --exclude=a a", exitUsage, "", "left out by --exclude"},
		{"browse nothing", exitIncomplete, "", "cannot read nothing: no such file"},
		{"browse b.txt", exitUsage, "", "b.txt is a file"},
		// The demo to try needs a terminal as the screen does, also where there is no /srv.
		{"browse --demo", exitIncomplete, "", "the screen needs a terminal, as docker run -it gives one"},
		{"browse --demo /srv", exitIncomplete, "", "the screen needs a terminal, as docker run -it"},
		{"browse --demo a", exitUsage, "", "--demo shows a made-up /srv"},
		{"browse --demo /srv/", exitIncomplete, "", "the screen needs a terminal"},
		// It reads nothing of the computer, what --exclude-from names neither.
		{"browse --demo --exclude-from gone", exitIncomplete, "", "the screen needs a terminal"},
		{"browse --keys down a", exitUsage, "", "--keys goes with --snapshot"},
		{"browse --demo --snapshot 100x24", exitDone, "/srv", ""},
		// A time limit ends the screen's scan too, and the screen says so.
		{"browse --time-limit 1ns --snapshot 100x12 a", exitDone, "stopped before the end", ""},
		// Without a terminal the screen cannot open, and says what can.
		{"browse a", exitIncomplete, "", "duxt with a folder"},
		// These only ask. The tests that delete are in a file of their own.
		{"delete --help", exitDone, "delete path ...", ""},
		{"delete", exitUsage, "", "needs the path"},
		{"delete a", exitUsage, "", "in a terminal only"},
		{"delete --dry-run --yes a", exitUsage, "", "only one of"},
		{"delete --json a", exitUsage, "", "--yes or --dry-run"},
		{"doctor --help", exitDone, "doctor [folder]", ""},
		{"doctor a b.txt", exitUsage, "", "one folder"},
		{"doctor a", exitDone, "One name asked: it answered in ", ""},
		{"doctor --json a", exitDone, `"answers":{"names":1,`, ""},
		// A folder that is not there cannot be looked at.
		{"doctor nothing", exitIncomplete, "", "cannot read nothing: no such file"},
		// The same words for every command, and never a system call's name.
		{"now nothing", exitIncomplete, "", "cannot read nothing: no such file"},
		{"grew nothing", exitIncomplete, "", "cannot read nothing: no such file"},
		{"save -o nothing/x a", exitIncomplete, "", "cannot write nothing/x: no such file"},
		{"-X nothing a", exitUsage, "", "cannot read nothing: no such file"},
		{"doctor --json nothing", exitIncomplete, `"filesystem":null,"filesystem_error":`, ""},
		// A file is on a filesystem, and is no folder to list.
		{"doctor b.txt", exitIncomplete, "not known", ""},
		{"by group --csv a", exitDone, "path,path_base64,id,name,disk", ""},
		{"by owner gone", exitIncomplete, "", "gone: no such file"},
		{"save --help", exitDone, "--output", ""},
		{"save a b.txt", exitUsage, "", "one folder"},
		{"diff --help", exitDone, "--since", ""},
		{"diff a b.txt", exitUsage, "", "one folder"},
		{"diff --to x a", exitUsage, "", "--from"},
		{"diff --from x --to y a", exitUsage, "", "no folder"},
		{"diff --from x --since 7d a", exitUsage, "", "--since"},
		{"diff --since soon a", exitUsage, "", "not a time"},
		{"grew --since 1600-01-01 a", exitUsage, "", "before 1970"},
		{"diff --json --csv a", exitUsage, "", "--csv"},
		// What du takes, with its names for the human sizes.
		{"-s -B human-readable a", exitDone, "K\ta\n", ""},
		{"-d +0 a", exitDone, "\ta\n", ""},
		// Deeper than any folder, as du takes it.
		{"-d 4294967296 a", exitDone, "\ta\n", ""},
		{"-d 18446744073709551616 a", exitUsage, "", "depth"},
		{"-B 1Y a", exitUsage, "", "too large for a number"},
		{"now --for 5 a", exitUsage, "", "--for 5: not a length of time"},
		{"-d", exitUsage, "", "-d needs a value"},
		// The word after the options was taken for the command.
		{"-sh now", exitUsage, "", "a folder named now is ./now"},
		{"-j x a", exitUsage, "", "-j is a number of jobs above 0"},
		{"-j 0 a", exitUsage, "", "above 0"},
		{"--json=yes a", exitUsage, "", "--json: takes no value"},
		{"--all=false a", exitUsage, "", "--all: takes no value"},
		{"check --max=1 --json=false a", exitUsage, "", "--json: takes no value"},
		{"help nonsense", exitUsage, "", "there is no command nonsense"},
		{"help grew", exitDone, "what grew in the last day", ""},
		{"grew --since soon a", exitUsage, "", "Try 'duxt grew --help'."},
		// Here the option stands behind the command.
		{"now -s a", exitUsage, "", "there is no option -s\nTry"},
		{"diff gone", exitIncomplete, "", "cannot read gone: no such file"},
		{"by owner --json gone", exitIncomplete, `"error":"no such file or directory","by":"owner","owners":[]}`, "gone: no such file"},
		{"check --max=102400 a", exitOver, "a: 104K, over the limit of 102400", ""},
		{"diff --from gone a", exitIncomplete, "", "duxt: gone: no such file"},
		// No folder given, and none known.
		{"diff --from gone --json", exitIncomplete, `{"schema":1,"top":null,"complete":false,"error":"gone: no such file or directory","folders":[]}`, "duxt: gone: no such file"},
		{"diff --from b.txt a", exitIncomplete, "", "b.txt: not a saved scan"},
		// A variable that is not set is no wish for what comes without the option.
		{"diff --from= a", exitUsage, "", "a file with an empty name"},
		{"diff --from b.txt --to=", exitUsage, "", "a file with an empty name"},
		{"save --output= a", exitUsage, "", "a file with an empty name"},
		// What is there cannot be written to.
		{"save -o a a", exitIncomplete, "", "cannot write a: is a directory"},
		{"save -o b.txt/x a", exitIncomplete, "", "cannot write b.txt/x: not a directory"},
		// Every command has an object for a program, also when there is nothing to tell.
		{"diff --json gone", exitIncomplete, `"top":"gone","complete":false,"error":"stat gone: no such file or directory","folders":[]}`, "cannot read gone"},
		{"diff --json --from b.txt a", exitIncomplete, `"complete":false,"error":"b.txt: not a saved scan`, "b.txt: not a saved scan"},
		{"diff --json --since soon a", exitUsage, "", "not a time"},
		{"now --json gone", exitIncomplete, `"path":"gone","complete":false,"error":"`, "cannot read gone"},
	} {
		t.Run(c.args, func(t *testing.T) {
			code, out, errOut := call(t, dir, 0, strings.Fields(c.args)...)
			if code != c.code {
				t.Errorf("exit code %d, want %d", code, c.code)
			}
			for _, s := range []struct{ stream, got, want string }{{"stdout", out, c.out}, {"stderr", errOut, c.errOut}} {
				if !strings.Contains(s.got, s.want) || (s.want == "" && s.got != "") {
					t.Errorf("%s is %q, want %q in it", s.stream, s.got, s.want)
				}
			}
		})
	}
	if code, _, errOut := call(t, dir, 0, ""); code != exitUsage || !strings.Contains(errOut, "empty") {
		t.Errorf("an empty name: exit code %d, stderr %q", code, errOut)
	}
}

func TestATerminalGetsTheTable(t *testing.T) {
	dir := folder(t)
	_, table, _ := call(t, dir, 80, ".")
	if !strings.Contains(table, "NAME") || !strings.Contains(table, "a/") || !strings.Contains(table, "b.txt") {
		t.Errorf("no table: %s", table)
	}
	// Options that say nothing about the output keep it.
	if _, out, _ := call(t, dir, 80, "-x", "-j2", "."); out != table {
		t.Errorf("with -x -j2: %s", out)
	}
	// du's output options, and any output that is not a terminal, get du's lines.
	_, lines, _ := call(t, dir, 0, ".")
	if strings.Contains(lines, "NAME") || !strings.HasSuffix(lines, "\t.\n") {
		t.Errorf("no lines: %s", lines)
	}
	if _, out, _ := call(t, dir, 80, "-k", "."); out != lines {
		t.Errorf("with -k: %s", out)
	}
	// Two folders are two tables with a line between them.
	if _, out, _ := call(t, dir, 80, "a", "a"); strings.Count(out, "NAME") != 2 || strings.Count(out, "\n\n") != 1 {
		t.Errorf("two folders: %s", out)
	}
}

func TestNamesCannotDriveTheTerminal(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("x/\x1b[2J")
	for _, args := range [][]string{{"x"}, {"-a", "x"}} {
		if _, out, _ := call(t, tr.Path, 80, args...); strings.Contains(out, "\x1b") || !strings.Contains(out, `\x1b[2J`) {
			t.Errorf("%q writes %q", args, out)
		}
	}
	// A program gets the name as it is.
	if _, out, _ := call(t, tr.Path, 0, "x"); !strings.Contains(out, "x/\x1b[2J\n") {
		t.Errorf("into a program: %q", out)
	}
}

func TestLinesKeepTheOrderGiven(t *testing.T) {
	_, out, _ := call(t, folder(t), 0, "--inodes", "-s", "link", "b.txt", "a", "link/")
	if want := "1\tlink\n1\tb.txt\n2\ta\n2\tlink/\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}

// failing is a place to write to that is full.
type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

func TestAFailedWriteIsAnError(t *testing.T) {
	dir := folder(t)
	t.Chdir(dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if code, _, errOut := call(t, dir, 0, "save", "-o", "a.duxt", "a"); code != exitDone {
		t.Fatal(errOut)
	}
	// Every command that writes: the disk asked about can be the one its output
	// goes to.
	for _, args := range [][]string{{"-s", "a"}, {"--json", "a"}, {"--csv", "a"}, {"--prom", "a"}, {"check", "--max=1K", "a"}, {"grew", "a"}, {"grew", "--csv", "a"},
		{"by", "owner", "a"}, {"by", "group", "--csv", "a"}, {"diff", "--from", "a.duxt"}, {"diff", "--from", "a.duxt", "--json"}, {"doctor", "a"}, {"now", "--for", "1s", "--json", "a"}} {
		var e bytes.Buffer
		if code := run(args, streams{out: failing{}, err: &e}); code != exitIncomplete || !strings.Contains(e.String(), "no space left") {
			t.Errorf("%q: exit code %d, stderr %q", args, code, e.String())
		}
	}
}

// TestDiffTellsTheFolderOfASavedScanThatWasRead gives a saved scan that is read, and a second
// one that is not: the folder is known from the first.
func TestDiffTellsTheFolderOfASavedScanThatWasRead(t *testing.T) {
	dir := folder(t)
	t.Chdir(dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if code, _, errOut := call(t, dir, 0, "save", "-o", "a.duxt", "a"); code != exitDone {
		t.Fatal(errOut)
	}
	code, out, _ := call(t, dir, 0, "diff", "--json", "--from", "a.duxt", "--to", "gone.duxt")
	if want := `"top":` + strconv.Quote(filepath.Join(dir, "a")) + `,"complete":false`; code != exitIncomplete || !strings.Contains(out, want) {
		t.Errorf("exit %d, %q is missing:\n%s", code, want, out)
	}
}

// missing is a result that lacks n folders.
func missing(n, more int, left int) *scan.Result {
	t := tree.New(tree.Entry{Name: []byte("top"), Folder: true}, tree.Options{})
	if left == 0 {
		var c tree.Contents
		c.Miss(ledger.Unreadable)
		t.Fill(tree.Top, &c)
	}
	t.Finish(ledger.Interrupted)
	r := &scan.Result{Path: "top", Tree: t, More: more, Left: left}
	for i := range n {
		r.Problems = append(r.Problems, scan.Problem{Path: fmt.Sprint("top/", i), Err: syscall.EACCES})
	}
	return r
}

func TestWhatIsMissingIsToldInFewLines(t *testing.T) {
	defer i18n.Set(i18n.English)
	for _, c := range []struct {
		r     *scan.Result
		all   bool
		limit bool
		lines int
		last  string
	}{
		{missing(1, 0, 0), false, false, 1, "cannot read top/0: permission denied"},
		// One line about a single rest is as long as the rest.
		{missing(6, 0, 0), false, false, 6, "cannot read top/5: permission denied"},
		{missing(7, 0, 0), false, false, 6, "... and 2 more; --errors lists them"},
		{missing(7, 0, 0), true, false, 7, "cannot read top/6: permission denied"},
		{missing(10, 2000, 0), true, false, 11, "... and 2,000 more"},
		{missing(0, 0, 1), false, true, 1, "top: the time limit is over, with 1 known folder not read"},
		{missing(0, 0, 1234), false, false, 1, "top: stopped, with 1,234 known folders not read"},
	} {
		var e bytes.Buffer
		(&scanOptions{allErrors: c.all}).tell(c.r, streams{err: &e}, c.limit)
		lines := strings.Split(strings.TrimSuffix(e.String(), "\n"), "\n")
		if len(lines) != c.lines || lines[len(lines)-1] != "duxt: "+c.last {
			t.Errorf("%d lines, want %d with %q at the end:\n%s", len(lines), c.lines, c.last, e.String())
		}
	}
	// Some of the names in a folder.
	var e bytes.Buffer
	r := missing(0, 0, 0)
	r.Problems = []scan.Problem{{Path: "top/\x1b", Names: 3, Err: syscall.EIO}}
	i18n.Set(i18n.Korean)
	(&scanOptions{}).tell(r, streams{err: &e}, false)
	if want := "duxt: 크기를 알 수 없는 이름 3개: top/\\x1b: input/output error\n"; e.String() != want {
		t.Errorf("got %q, want %q", e.String(), want)
	}
}

func TestFoldersAfterTheEndGetOneLine(t *testing.T) {
	code, out, errOut := call(t, folder(t), 0, "--json", "--time-limit=1ns", "a", "b.txt", "link")
	if code != exitIncomplete || errOut != "duxt: the time limit is over, with 3 of the folders given not measured\n" {
		t.Errorf("exit code %d, stderr %q", code, errOut)
	}
	// JSON still has an object for each.
	if strings.Count(out, `"complete":false,"error":"not measured`) != 3 {
		t.Errorf("stdout %q", out)
	}
}

func TestALimitAndAPartNotRead(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		size ledger.Bytes
		over *bool
	}{
		{ledger.Exactly(10), &no},
		{ledger.Exactly(11), &yes},
		{ledger.AtLeast(11, ledger.Unreadable), &yes},
		// The part that was not read may be nothing or a lot.
		{ledger.AtLeast(10, ledger.Unreadable), nil},
		{ledger.Between(3, 9, ledger.Rewritten), &no},
	} {
		got := isOver(c.size, 10)
		if (got == nil) != (c.over == nil) || (got != nil && *got != *c.over) {
			t.Errorf("%v: %v, want %v", c.size, got, c.over)
		}
	}
}

func TestPatternsFromAFile(t *testing.T) {
	dir := folder(t)
	list := filepath.Join(t.TempDir(), "list")
	// White space at the end of a line is left out, as du does.
	if err := os.WriteFile(list, []byte("*.txt\r\n  \n\nlink \t"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := call(t, dir, 0, "-a", "--inodes", "-X", list, "--exclude=file", "."); out != "1\t./a\n2\t.\n" {
		t.Errorf("got %q", out)
	}
}

// locked is a buffer that two goroutines can use.
type locked struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *locked) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func TestProgressLeavesNothingBehind(t *testing.T) {
	defer i18n.Set(i18n.English)
	var out locked
	var p scan.Progress
	p.Inodes.Store(1234)
	p.Disk.Store(5 << 30)
	hide := show(streams{err: &out, errWidth: 30}, &p)
	// Until the first line is there.
	for {
		out.mu.Lock()
		n := out.b.Len()
		out.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	hide()
	got := out.b.String()
	if !strings.HasPrefix(got, "\r1,234 items, 5.0G, ") || !strings.HasSuffix(got, "\r\x1b[K") {
		t.Errorf("got %q", got)
	}
	// Nothing for a scan that is over at once, or without a terminal.
	out.b.Reset()
	show(streams{err: &out, errWidth: 30}, &p)()
	show(streams{err: &out}, &p)()
	if out.b.Len() != 0 {
		t.Errorf("got %q", out.b.String())
	}
}

func TestNowWatchesTheDiskOfAFolder(t *testing.T) {
	dir := folder(t)
	code, out, errOut := call(t, dir, 0, "now", "--for", "1s", "--json", "a")
	// Without root, the programs of other users cannot be looked at.
	if code != exitDone && code != exitIncomplete || errOut != "" {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var r struct {
		Path     string  `json:"path"`
		Seconds  float64 `json:"seconds"`
		Complete bool    `json:"complete"`
		Files    []any   `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Path != "a" || r.Seconds < 1 || r.Complete != (code == exitDone) || r.Files == nil {
		t.Errorf("%+v, %v: %s", r, err, out)
	}
	code, out, _ = call(t, dir, 80, "now", "--for", "1s")
	if code != exitDone && code != exitIncomplete || !strings.Contains(out, " in 1 second") {
		t.Errorf("exit %d: %s", code, out)
	}
}

func TestDiffComparesWithTheSavedScan(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tr := fstree.New(t)
	tr.File("a/file", 100_000)
	tr.File("a/b.txt", 10)
	tr.File("a/old/x", 20_000)
	tr.Settle()
	if code, _, errOut := call(t, tr.Path, 0, "diff", "a"); code != exitIncomplete || !strings.Contains(errOut, "duxt save") {
		t.Errorf("nothing saved: exit %d, %s", code, errOut)
	}
	if code, out, errOut := call(t, tr.Path, 0, "save", "a"); code != exitDone || !strings.Contains(out, "Saved a: 2 folders, ") || errOut != "" {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if code, out, _ := call(t, tr.Path, 0, "diff", "a"); code != exitDone || !strings.Contains(out, "Nothing in a changed.") {
		t.Errorf("exit %d: %s", code, out)
	}
	// The same scan, saved where it is asked to be.
	if code, _, errOut := call(t, tr.Path, 0, "save", "--exclude", "*.txt", "-o", "texts.duxt", "a"); code != exitDone {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// The scan now counts as the saved one did, unless told otherwise.
	if _, out, _ := call(t, tr.Path, 0, "diff", "--from", "texts.duxt", "a"); !strings.Contains(out, "Nothing in a changed.") {
		t.Errorf("%s", out)
	}
	if _, out, _ := call(t, tr.Path, 0, "diff", "--from", "texts.duxt", "--exclude", "*.log", "a"); !strings.Contains(out, `--exclude="*.txt" and with --exclude="*.log"`) {
		t.Errorf("%s", out)
	}
	tr.File("a/new/y", 50_000)
	if err := os.Rename(filepath.Join(tr.Path, "a/old"), filepath.Join(tr.Path, "a/kept")); err != nil {
		t.Fatal(err)
	}
	tr.Settle()
	code, out, _ := call(t, tr.Path, 80, "diff", "a")
	if code != exitDone || !regexp.MustCompile(`\+\S+K  new/ \(new\)`).MatchString(out) || !strings.Contains(out, "BEFORE    NOW  CHANGE") {
		t.Errorf("exit %d: %s", code, out)
	}
	// A filesystem that records when folders were made tells the move.
	if !strings.Contains(out, "kept/ (moved from old/)") && !strings.Contains(out, "kept/ (new)") {
		t.Errorf("the folder moved: %s", out)
	}
	// A scan given without a folder is compared with the folder it is of,
	// wherever this runs.
	if code, out, _ := call(t, filepath.Join(tr.Path, "a/new"), 0, "diff", "--from", "../../texts.duxt"); code != exitDone || !strings.Contains(out, "  new/ (new)") || strings.Contains(out, "(gone)") {
		t.Errorf("from another folder: exit %d, %s", code, out)
	}
	_, out, _ = call(t, tr.Path, 0, "diff", "--from", "texts.duxt", "--to", "texts.duxt")
	if !strings.Contains(out, "Nothing in "+filepath.Join(tr.Path, "a")+" changed.") {
		t.Errorf("%s", out)
	}
}

// TestASavedScanIsOfTheFolderMeant saves the folder above the one that a link leads to, which is
// not the one above the link, and one by the path of the link itself.
func TestASavedScanIsOfTheFolderMeant(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tr := fstree.New(t)
	tr.File("srv/data/in/file", 1000)
	tr.File("srv/data/in/deep/er/file", 1000)
	tr.File("other", 1000)
	tr.Symlink("srv/data/in", "link")
	top, err := filepath.EvalSymlinks(tr.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ in, path, of string }{
		{".", "link/..", "srv/data"}, {"link", "..", "srv/data"}, {".", "link", "link"}, {"link", ".", "link"}, {"srv", "../srv/./data/../data", "srv/data"},
		// The link is above all of it, and people know the folder by it.
		{"link/deep/er", "..", "link/deep"}, {"link/deep", "../deep/er/..", "link/deep"},
	} {
		out := filepath.Join(t.TempDir(), "s.duxt")
		// A shell that went through a link has its path in PWD, and so has this.
		in := filepath.Join(top, c.in)
		if code, _, errOut := call(t, in, 0, "save", "-o", out, c.path); code != exitDone {
			t.Fatalf("%s: exit %d, %s", c.path, code, errOut)
		}
		f, err := openScan(out)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.Header().Top; got != filepath.Join(top, c.of) {
			t.Errorf("%s in %s: saved as %s", c.path, c.in, got)
		}
		if _, text, _ := call(t, in, 0, "doctor", "--json", c.path); !strings.Contains(text, strconv.Quote(filepath.Join(top, c.of))) {
			t.Errorf("doctor %s in %s: %s", c.path, c.in, text)
		}
	}
}

// TestASavedScanBeingComparedCanBeReplaced saves into the file that another program has begun to
// compare with. Neither waits for the other, and that one reads the scan it began with.
func TestASavedScanBeingComparedCanBeReplaced(t *testing.T) {
	dir := folder(t)
	save := func(path string) {
		t.Helper()
		if code, _, errOut := call(t, dir, 0, "save", "-o", "s.duxt", path); code != exitDone {
			t.Fatalf("exit %d, %s", code, errOut)
		}
	}
	save("a")
	s, err := openScan("s.duxt")
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	save(".")
	if took := time.Since(begun); took > 10*time.Second {
		t.Errorf("the save took %v", took)
	}
	n := 0
	for _, ok := s.Next(); ok; _, ok = s.Next() {
		n++
	}
	if s.Err() != nil || n != 1 || filepath.Base(s.Header().Top) != "a" {
		t.Errorf("%d folders of %s, %v", n, s.Header().Top, s.Err())
	}
}

// TestNotAllOfAnotherFileIsRead compares with files that are no saved scans. One of them has no end.
func TestNotAllOfAnotherFileIsRead(t *testing.T) {
	dir := folder(t)
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600), os.WriteFile(filepath.Join(dir, "short"), []byte("duxt"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/dev/zero", "empty", "short", "b.txt"} {
		if code, out, errOut := call(t, dir, 0, "diff", "--from", name, "a"); code != exitIncomplete || out != "" || !strings.Contains(errOut, "not a saved scan") {
			t.Errorf("%s: exit %d, %s%s", name, code, out, errOut)
		}
	}
}

// TestAPatternLeavesOutTheFolderItself saves a folder by a path that no pattern has, and compares
// it by one that has it. It was measured then, and is now.
func TestAPatternLeavesOutTheFolderItself(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tr := fstree.New(t)
	tr.File("srv/logs/file", 1000)
	tr.Settle()
	logs := filepath.Join(tr.Path, "srv/logs")
	if code, _, errOut := call(t, logs, 0, "save", "--exclude", "*/logs", "."); code != exitDone {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	if code, out, errOut := call(t, logs, 0, "diff", logs); code != exitDone || !strings.Contains(out, "Nothing in "+logs+" changed.") {
		t.Errorf("exit %d, %s%s", code, out, errOut)
	}
}

// TestAPatternOfAPathLeavesOutTheSameLater saves a folder by one path with a pattern that has that
// path in it, and compares it by another.
func TestAPatternOfAPathLeavesOutTheSameLater(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	tr := fstree.New(t)
	tr.File("srv/data/file", 1000)
	tr.File("srv/tmp/large", 500_000)
	tr.Settle()
	srv := filepath.Join(tr.Path, "srv")
	for _, c := range []struct{ in, exclude, save, diff string }{
		{".", srv + "/tmp", srv, "srv"}, {"srv", "./tmp", ".", srv}, {".", "srv/tm?", "srv", srv}, {"srv", "./tmp", ".", "."}, {"srv", "tmp", ".", srv},
	} {
		out := filepath.Join(t.TempDir(), "s.duxt")
		if code, _, errOut := call(t, filepath.Join(tr.Path, c.in), 0, "save", "-o", out, "--exclude", c.exclude, c.save); code != exitDone {
			t.Fatalf("exit %d, %s", code, errOut)
		}
		for _, args := range [][]string{{"diff", "--from", out, c.diff}, {"diff", "--from", out}} {
			if code, text, errOut := call(t, filepath.Join(tr.Path, c.in), 0, args...); code != exitDone || !strings.Contains(text, " changed.") || strings.Contains(text, "--exclude") {
				t.Errorf("--exclude=%s %s, then %q: exit %d, %s%s", c.exclude, c.save, args, code, text, errOut)
			}
		}
	}
}

// stopped is a scan of a folder that was stopped before it read anything in it.
func stopped(path string) *scan.Result {
	t := tree.New(tree.Entry{Name: []byte(path), Folder: true, Disk: 4096}, tree.Options{Identity: true})
	return &scan.Result{Path: path, Tree: t, Left: t.Finish(ledger.Interrupted)}
}

// TestDiffWithAScanThatWasStopped compares with saved scans of which one was
// stopped. A whole scan is taken before it, and without one the code is 1.
func TestDiffWithAScanThatWasStopped(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := folder(t)
	top := filepath.Join(dir, "a")
	// keep saves the stopped scan as duxt save does after Ctrl-C.
	keep := func() {
		t.Helper()
		r := stopped(top)
		h := header(top, time.Now(), r, scanOptions{})
		if h.Complete {
			t.Error("a stopped scan is saved as a whole one")
		}
		if err := save(streams{out: io.Discard, err: io.Discard}, r, h, ""); err != nil {
			t.Fatal(err)
		}
	}
	keep()
	if code, out, _ := call(t, dir, 0, "diff", "a"); code != exitIncomplete || !strings.Contains(out, "A part was not read") {
		t.Errorf("only a stopped scan: exit %d, %s", code, out)
	}
	if code, out, _ := call(t, dir, 0, "save", "a"); code != exitDone {
		t.Errorf("exit %d, %s", code, out)
	}
	keep()
	code, out, _ := call(t, dir, 0, "diff", "a")
	if code != exitDone || !strings.Contains(out, "Nothing in a changed.") || !strings.Contains(out, "was stopped before its end") {
		t.Errorf("a whole scan before a stopped one: exit %d, %s", code, out)
	}
	// With no time to scan there is nothing to save and nothing to compare.
	for _, command := range []string{"save", "diff"} {
		if code, out, _ := call(t, dir, 0, command, "--time-limit", "1ns", "a"); code != exitIncomplete || out != "" {
			t.Errorf("%s with no time: exit %d, %s", command, code, out)
		}
	}
}

func TestByNamesTheOwners(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	dir := folder(t)
	code, out, _ := call(t, dir, 80, "by", "owner", "a")
	if code != exitDone || !strings.Contains(out, "OWNER") || !strings.HasSuffix(out, "100%  "+me.Username+"\n") {
		t.Errorf("exit %d: %s", code, out)
	}
	_, out, _ = call(t, dir, 0, "by", "owner", "--json", "a")
	if !strings.Contains(out, `"id":`+me.Uid+`,"name":"`+me.Username+`"`) {
		t.Errorf("%s", out)
	}
}

func TestATableInAPipeHasEveryRow(t *testing.T) {
	tr := fstree.New(t)
	for i := range 30 {
		tr.File(fmt.Sprintf("a/%02d/new", i), int64(1000*(i+1)))
	}
	tr.Settle()
	// A terminal of 24 lines shows what fits, and a pipe all of it.
	_, out, _ := call(t, tr.Path, 80, "grew", "a")
	if !strings.Contains(out, "... and 18 more") {
		t.Errorf("%s", out)
	}
	_, out, _ = call(t, tr.Path, 0, "grew", "a")
	if strings.Contains(out, "more") || !strings.Contains(out, " 00/") || !strings.Contains(out, " 29/") {
		t.Errorf("%s", out)
	}
}

// TestDuxtAloneWritesLinesWithoutATerminal checks that duxt with no folder
// opens the screen only on a terminal: into a file or a program it writes
// the folder's lines, as before.
// TestATableCountsTheFilesItLeavesOut shows a folder of more files than fit: the last
// line has the rest of them, with their space, as if all had been kept.
func TestATableCountsTheFilesItLeavesOut(t *testing.T) {
	tr := fstree.New(t)
	for i := range 60 {
		tr.File(fmt.Sprintf("file%02d", i), 8192)
	}
	for i := range 5 {
		tr.File(fmt.Sprintf("empty%d", i), 0)
	}
	tr.Dir("folder")
	tr.Settle()
	// The terminal has 24 rows, of which 18 are for entries.
	if _, out, _ := call(t, tr.Path, 80, "."); !strings.Contains(out, "... and 48 more, ") || strings.Count(out, "file") != 18 {
		t.Errorf("%s", out)
	}
	_, out, _ := call(t, tr.Path, 80, "grew", ".")
	shown := strings.Count(out, "  file")
	if !strings.Contains(out, fmt.Sprintf("... and %d more, %s", 61-shown, units.Show(int64(60-shown)*8192+4096))) {
		t.Errorf("%d shown: %s", shown, out)
	}
}

func TestDuxtAloneWritesLinesWithoutATerminal(t *testing.T) {
	dir := folder(t)
	code, out, errOut := call(t, dir, 0)
	if code != exitDone || !strings.HasSuffix(out, "\t.\n") || errOut != "" {
		t.Errorf("code %d, out %q, err %q", code, out, errOut)
	}
}

// TestTheCommandLineSpeaksKorean asks for help and makes mistakes in Korean. Nothing of
// cobra's own English is left.
func TestTheCommandLineSpeaksKorean(t *testing.T) {
	dir := folder(t)
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	english := regexp.MustCompile(`Usage:|Flags:|Commands:|Examples:|help for|Help about|unknown|invalid|needs an argument|Use "`)
	for _, c := range []struct{ args, want string }{
		{"--help", "쓰는 법:"},
		{"help", "명령:"},
		{"grew --help", "저장본 없이 최근에"},
		{"help doctor", "옵션:"},
		{"--nothing", "--nothing 옵션은 없습니다"},
		{"check a", "--max=크기"},
		{"check --max=lots a", "크기로 읽을 수 없습니다"},
		{"diff --since soon a", "언제인지 읽을 수 없습니다"},
		{"-sh now", "now 명령에는 -s 옵션이 없습니다"},
		{"browse a", "화면은 터미널에서만 열립니다"},
	} {
		_, out, errOut := call(t, dir, 0, strings.Fields(c.args)...)
		if all := out + errOut; !strings.Contains(all, c.want) || english.MatchString(all) {
			t.Errorf("duxt %s:\n%s", c.args, all)
		}
	}
}

// TestAPathToTypeAgainIsQuoted writes paths as a shell takes them.
func TestAPathToTypeAgainIsQuoted(t *testing.T) {
	for in, want := range map[string]string{"/srv/data": "/srv/data", "/srv/한글": "/srv/한글", "/srv/my data": "'/srv/my data'", "/a'b": `'/a'\''b'`, "/$HOME": "'/$HOME'"} {
		if got := quoted(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

// TestAReaderThatLeavesIsNoError writes into a pipe that nobody reads any more, as in
// duxt / | head: nothing is said, and the code is that of an incomplete output.
func TestAReaderThatLeavesIsNoError(t *testing.T) {
	dir := folder(t)
	t.Chdir(dir)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r.Close()
	for _, args := range [][]string{{"-a", "."}, {"--json", "."}, {"by", "owner", "."}} {
		var e bytes.Buffer
		if code := run(args, streams{out: w, err: &e}); code != exitIncomplete || e.Len() > 0 {
			t.Errorf("%q: exit code %d, stderr %q", args, code, e.String())
		}
	}
}

// TestMetricsAreForTheFoldersGiven asks for metrics with and without a depth: every
// folder of a disk would swamp the server that reads them.
func TestMetricsAreForTheFoldersGiven(t *testing.T) {
	dir := folder(t)
	if _, out, _ := call(t, dir, 0, "--prom", "."); strings.Count(out, "duxt_disk_bytes{") != 1 {
		t.Errorf("%s", out)
	}
	if _, out, _ := call(t, dir, 0, "--prom", "-d", "1", "."); strings.Count(out, "duxt_disk_bytes{") != 2 {
		t.Errorf("%s", out)
	}
}

// TestASavedLinkOfTheFirstVersionIsExplained compares a link with a scan that version 0.1.0
// saved of the link itself: everything behind it would look new.
func TestASavedLinkOfTheFirstVersionIsExplained(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := folder(t)
	top := filepath.Join(dir, "link")
	r, err := scan.Run(t.Context(), top, scan.Options{Identity: true}, &scan.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	h := header(top, time.Now(), r, scanOptions{})
	h.Options.Follow = false
	if err := save(streams{out: io.Discard, err: io.Discard}, r, h, ""); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := call(t, dir, 0, "diff", "link"); code != exitIncomplete || out != "" || !strings.Contains(errOut, "is a link, and the saved scan is of the link itself") {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
	// One of this version is of the folder.
	if code, out, _ := call(t, dir, 0, "save", "link"); code != exitDone || !strings.Contains(out, "1 folder") {
		t.Errorf("exit %d: %s", code, out)
	}
	if code, out, errOut := call(t, dir, 0, "diff", "link"); code != exitDone || !strings.Contains(out, "Nothing in link changed.") {
		t.Errorf("exit %d: %s%s", code, out, errOut)
	}
	// A file is called one.
	if code, out, _ := call(t, dir, 0, "save", "b.txt"); code != exitDone || !strings.Contains(out, "Saved b.txt: a file, 4.0K, in ") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// TestTheDocsHaveEveryCommandAndOption looks for each in the guides: the name of a command in a
// heading of Commands, or as the screen's, and each option under the command or where it stands
// for all scans.
func TestTheDocsHaveEveryCommandAndOption(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile("../../../docs/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	commands, screen := read("commands.md"), read("screen.md")
	// section is what stands under a heading, down to the next of its level.
	section := func(head string) string {
		_, rest, ok := strings.Cut(commands, "\n## "+head+"\n")
		if !ok {
			t.Fatalf("commands.md has no heading %q", head)
		}
		body, _, _ := strings.Cut(rest, "\n## ")
		return body
	}
	common := section("Options of every scan")
	root := newRoot(streams{out: io.Discard, err: io.Discard}, nil)
	seen := 0
	check := func(c *cobra.Command, body string) {
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if f.Hidden || f.Name == "help" || f.Name == "version" {
				return
			}
			seen++
			if !strings.Contains(body, "--"+f.Name) && !strings.Contains(common, "--"+f.Name) {
				t.Errorf("the docs do not have --%s of %s", f.Name, c.CommandPath())
			}
			if f.Shorthand != "" && !strings.Contains(body, "`-"+f.Shorthand) && !strings.Contains(common, "`-"+f.Shorthand) && !strings.Contains(body, " -"+f.Shorthand) {
				t.Errorf("the docs do not have -%s of %s", f.Shorthand, c.CommandPath())
			}
		})
	}
	check(root, section("duxt"))
	for _, c := range root.Commands() {
		switch c.Name() {
		case "help", "completion", "version":
		case "browse":
			check(c, screen)
		case "save", "diff":
			check(c, section("duxt save and duxt diff"))
		default:
			check(c, section("duxt "+c.Name()))
		}
	}
	if seen < 60 {
		t.Errorf("only %d options were looked for", seen)
	}
}

// TestErrorsForProgramsAreInOneLanguage has the same JSON in each, and people their own.
func TestErrorsForProgramsAreInOneLanguage(t *testing.T) {
	dir := folder(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	defer i18n.Set(i18n.English)
	for _, args := range [][]string{{"--json", "--time-limit=1ns", "a"}, {"diff", "--json", "a"}, {"diff", "--json", "--from", "b.txt", "a"}} {
		i18n.Set(i18n.English)
		_, english, _ := call(t, dir, 0, args...)
		i18n.Set(i18n.Korean)
		_, korean, said := call(t, dir, 0, args...)
		if english != korean || !strings.Contains(english, `"error":"`) {
			t.Errorf("%q: %q in Korean, %q in English", args, korean, english)
		}
		if !strings.ContainsFunc(said, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) {
			t.Errorf("%q says %q", args, said)
		}
	}
}

// TestTheRestOfWhatGrewHasBoth leaves files out that are new, and some that are older and were
// written to.
func TestTheRestOfWhatGrewHasBoth(t *testing.T) {
	made, written := tree.Entry{Born: 5, Written: 5, Disk: 4096}, tree.Entry{Born: 1, Written: 5, Disk: 8192}
	tr := tree.New(tree.Entry{Name: []byte("top"), Folder: true, Born: 1, Written: 5, Disk: 512}, tree.Options{Since: []int64{3}})
	c := tr.Contents()
	for i, e := range []tree.Entry{made, made, made, written, written} {
		e.Name = []byte{byte('a' + i)}
		c.Add(e, i < 2 || i == 3)
	}
	tr.Fill(tree.Top, &c)
	tr.Finish(ledger.Interrupted)
	var out bytes.Buffer
	p := report.Period{Since: time.Unix(0, 3), Now: time.Unix(0, 6)}
	report.GrewTable{W: &out, Rows: 1, Period: p}.Add(&scan.Result{Path: "top", Tree: tr, Dropped: 2})
	if want := "... and 4 more, 8.0K new and 16.0K written\n"; !strings.Contains(out.String(), want) {
		t.Errorf("no %q in\n%s", want, out.String())
	}
}

// TestTheScreenTakesTheOptionsOfTheScan opens the screen from duxt alone with the options of
// the scan that it takes as well, and writes lines with any other.
func TestTheScreenTakesTheOptionsOfTheScan(t *testing.T) {
	for args, want := range map[string]bool{"": true, "--older-than 90d": true, "--tape -x --exclude a -j 2": true, "--gentle --time-limit 1m": true, "-s": false, "--older-than 90d -h": false, "--errors": false, "--json": false} {
		root := newRoot(streams{}, nil)
		if err := root.ParseFlags(strings.Fields(args)); err != nil || forScreen(root.Flags()) != want {
			t.Errorf("%q: %v %v", args, !want, err)
		}
	}
}

// TestATerminalThatOnlyAddsTextHasNoScreen runs what opens the screen in one: duxt alone writes
// the table, and browse says that it cannot. A question can still be asked there.
func TestATerminalThatOnlyAddsTextHasNoScreen(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, c := range []struct {
		args string
		code int
		want string
	}{{"", exitDone, "ITEMS  NAME\n"}, {"browse", exitIncomplete, "needs a terminal"}} {
		var out bytes.Buffer
		s := streams{out: &out, err: &out, outWidth: 80, outHeight: 24, screen: true, dumb: true}
		if code := run(strings.Fields(c.args), s); code != c.code || !strings.Contains(out.String(), c.want) {
			t.Errorf("duxt %s: exit %d\n%s", c.args, code, out.String())
		}
	}
}
