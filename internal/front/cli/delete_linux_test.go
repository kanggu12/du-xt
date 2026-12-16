//go:build throwaway

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// answer is call in a terminal, where somebody types an answer.
func answer(t *testing.T, dir, typed string, args ...string) (code int, out, errOut string) {
	t.Helper()
	t.Chdir(dir)
	var o, e bytes.Buffer
	code = run(append([]string{"delete"}, args...), streams{out: &o, err: &e, in: strings.NewReader(typed), outWidth: 100, outHeight: 24, screen: true})
	return code, o.String(), e.String()
}

// left are the names that are still in a folder.
func left(t *testing.T, dir string) string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

// TestOnlyTheWordDeletes gives all kinds of answers. Nothing but yes deletes anything.
func TestOnlyTheWordDeletes(t *testing.T) {
	for typed, gone := range map[string]bool{
		"yes\n": true, " yes \n": true,
		"": false, "\n": false, "y\n": false, "Y\n": false, "YES\n": false, "no\n": false, "yes please\n": false, "yesyes\n": false,
		// The input ended before the line did, as when a terminal closes.
		"yes": false,
		// Only the first line is an answer.
		"\nyes\n": false,
	} {
		dir := folder(t)
		code, out, errOut := answer(t, dir, typed, "a", "link")
		want, rest := exitIncomplete, "a b.txt link"
		if gone {
			want, rest = exitDone, "b.txt"
		}
		if got := left(t, dir); got != rest || code != want || gone == strings.Contains(errOut, "nothing was deleted") || gone != strings.Contains(out, "Deleted 3 files and folders, ") {
			t.Errorf("%q: exit %d, left %q\n%s%s", typed, code, got, out, errOut)
		}
		// What goes is written before the question.
		table, _, _ := strings.Cut(out, "Type yes to delete 3 files and folders for good: ")
		for _, want := range []string{"LAST WRITTEN", filepath.Join(dir, "a") + "/\n", filepath.Join(dir, "link") + " (a link)\n", "just now  ", " comes back.\n"} {
			if !strings.Contains(table, want) {
				t.Errorf("%q is not in the table:\n%s", want, table)
			}
		}
	}
}

// TestDeleteForScripts has no terminal: without --yes nothing is deleted, and with it nothing
// when one of the paths cannot be.
func TestDeleteForScripts(t *testing.T) {
	for _, c := range []struct {
		args string
		code int
		rest string
		// out and errOut are in what is written.
		out, errOut string
	}{
		{"delete a", exitUsage, "a b.txt link", "", "--yes deletes without asking"},
		{"delete", exitUsage, "a b.txt link", "", "needs the path"},
		{"delete --yes", exitUsage, "a b.txt link", "", "needs the path"},
		{"delete --yes -n a", exitUsage, "a b.txt link", "", "only one of"},
		{"delete --json a", exitUsage, "a b.txt link", "", "--yes or --dry-run"},
		{"delete -n a", exitDone, "a b.txt link", "/a/\n", ""},
		{"delete -n --json a", exitDone, "a b.txt link", `"dry_run":true,"complete":true`, ""},
		{"delete -n a gone", exitIncomplete, "a b.txt link", "gone: no such file", ""},
		{"delete --yes a", exitDone, "b.txt link", "Deleted 2 files and folders", ""},
		{"delete --yes a/ a/file a", exitDone, "b.txt link", "Deleted 2 files and folders", ""},
		{"delete -n a a", exitDone, "a b.txt link", "/a was given twice.\n", ""},
		{"delete -n a a/file", exitDone, "a b.txt link", "/a, and goes with it.\n", ""},
		// The link and not the folder it leads to.
		{"delete --yes link/", exitDone, "a b.txt", "Deleted 1 file or folder", ""},
		{"delete --yes link/file", exitDone, "a b.txt link", "a/file\n", ""},
		{"delete --yes a gone", exitIncomplete, "a b.txt link", "gone: no such file", "nothing was deleted"},
		{"delete --yes a .", exitIncomplete, "a b.txt link", ".: give it by its name", "nothing was deleted"},
		{"delete --yes a ..", exitIncomplete, "a b.txt link", "..: give it by its name", "nothing was deleted"},
		{"delete --yes a /", exitIncomplete, "a b.txt link", "/: the system needs it", "nothing was deleted: --yes deletes only when all of it can go"},
		{"delete --yes a /usr", exitIncomplete, "a b.txt link", "/usr: the system needs it", "nothing was deleted"},
		{"delete --yes --json a /usr", exitIncomplete, "a b.txt link", `"deleted":null`, "nothing was deleted"},
	} {
		dir := folder(t)
		code, out, errOut := call(t, dir, 0, strings.Fields(c.args)...)
		if got := left(t, dir); code != c.code || got != c.rest || !strings.Contains(out, c.out) || !strings.Contains(errOut, c.errOut) || (c.out == "" && out != "") || (c.errOut == "" && errOut != "") {
			t.Errorf("%s: exit %d, want %d; left %q, want %q\n%s%s", c.args, code, c.code, got, c.rest, out, errOut)
		}
	}
	// A * gives the name of a file as an option.
	for _, name := range []string{"--yes", "--yes=true"} {
		dir := folder(t)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := call(t, dir, 0, "delete", name, "a", "b.txt"); code != exitUsage || left(t, dir) != name+" a b.txt link" || !strings.Contains(errOut, "has the name --yes") {
			t.Errorf("%s: exit %d, left %q, %s", name, code, left(t, dir), errOut)
		}
		// As a path it is one.
		if code, _, errOut := call(t, dir, 0, "delete", "-n", "./"+name); code != exitDone {
			t.Errorf("./%s: exit %d, %s", name, code, errOut)
		}
	}
	// An empty path, as of a variable that is not set.
	dir := folder(t)
	if code, _, errOut := call(t, dir, 0, "delete", "--yes", "a", ""); code != exitUsage || left(t, dir) != "a b.txt link" {
		t.Errorf("an empty path: exit %d, %s", code, errOut)
	}
}

// TestDeleteAsJSON reads the object of a deletion.
func TestDeleteAsJSON(t *testing.T) {
	dir := folder(t)
	f, err := os.Open(filepath.Join(dir, "a/file"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	code, out, errOut := call(t, dir, 0, "delete", "--yes", "--json", "a", "a/file", "link")
	type program struct {
		PID   int
		Name  string
		Files int
	}
	var got struct {
		Schema   int
		DryRun   *bool `json:"dry_run"`
		Complete bool
		Items    []struct {
			Given, Path, Kind, In string
			Disk, Inodes          struct{ Min, Max int64 }
			Written               time.Time
			Unread                *int
			Programs              []program
		}
		Freed struct{ Min, Max int64 }
		Disks []struct {
			Mount string
			Free  struct{ Before, After int64 }
		}
		Deleted struct {
			Inodes, Disk int64
			Stopped      *bool
			Left         []any
			Held         []struct {
				Path string
				Disk int64
				By   []program
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != exitDone || errOut != "" {
		t.Fatalf("exit %d, %v: %s%s", code, err, out, errOut)
	}
	a := filepath.Join(dir, "a")
	if got.Schema != 1 || got.DryRun == nil || *got.DryRun || !got.Complete || len(got.Items) != 3 || len(got.Disks) != 1 || got.Disks[0].Free.Before == 0 {
		t.Errorf("%s", out)
	}
	if i := got.Items[0]; i.Given != "a" || i.Path != a || i.Kind != "folder" || i.Inodes.Min != 2 || i.Disk.Min < 100_000 || time.Since(i.Written) > time.Hour || i.Unread == nil || len(i.Programs) != 1 || i.Programs[0].PID != os.Getpid() {
		t.Errorf("%+v", i)
	}
	if i := got.Items[1]; i.In != a || i.Kind != "" {
		t.Errorf("%+v", i)
	}
	if i := got.Items[2]; i.Kind != "link" {
		t.Errorf("%+v", i)
	}
	if d := got.Deleted; d.Inodes != 3 || d.Disk != got.Freed.Min || d.Stopped == nil || d.Left == nil || len(d.Held) != 1 || d.Held[0].Path != a+"/file" || d.Held[0].By[0].PID != os.Getpid() {
		t.Errorf("%+v", d)
	}
}

// TestWhatStaysIsSaid is an ordinary user. What cannot be deleted is told with the reason, at
// most a few, and all with --errors. It is told before the question as well, and nobody is asked
// with --yes, so nothing goes then.
func TestWhatStaysIsSaid(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	for _, all := range []bool{false, true} {
		tr := fstree.New(t)
		for i := range 20 {
			tr.File(fmt.Sprintf("a/shut/file%02d", i), 1)
		}
		tr.File("a/fine", 1)
		tr.Mode("a/shut", 0o555)
		defer tr.Mode("a/shut", 0o755)
		said := "20 files and folders cannot be deleted, and stay with the folders they are in: " + tr.Path + "/a/shut\n"
		for _, how := range []string{"--yes", "-n"} {
			code, out, errOut := call(t, tr.Path, 0, "delete", how, "a")
			if code != exitIncomplete || !strings.Contains(out, said) || !strings.Contains(out, "free, and up to ") || strings.Contains(errOut, "--yes deletes only when all of it can go") != (how == "--yes") || left(t, filepath.Join(tr.Path, "a")) != "fine shut" {
				t.Errorf("%s: exit %d: %s%s", how, code, out, errOut)
			}
		}
		if _, out, _ := call(t, tr.Path, 0, "delete", "-n", "--json", "a"); !strings.Contains(out, `"complete":false`) || !strings.Contains(out, `"unread":0,"fixed":20,"fixed_at":"`+tr.Path+`/a/shut",`) || !strings.Contains(out, `"at_most":true`) {
			t.Errorf("%s", out)
		}
		args := []string{"a"}
		if all {
			args = append(args, "--errors")
		}
		code, out, errOut := answer(t, tr.Path, "yes\n", args...)
		if before, _, _ := strings.Cut(out, "Type yes"); !strings.Contains(before, said) {
			t.Errorf("nothing before the question: %s", out)
		}
		if code != exitIncomplete || errOut != "" || !strings.Contains(out, "Deleted 1 file or folder") || !strings.Contains(out, "Could not be deleted:\n") {
			t.Errorf("exit %d: %s%s", code, out, errOut)
		}
		if n := strings.Count(out, ": permission denied"); all && n != 20 || !all && (n != few || !strings.Contains(out, "... and 15 more\n")) {
			t.Errorf("all %v: %d told\n%s", all, n, out)
		}
	}
	// The folder that has it may not be written to.
	tr := fstree.New(t)
	tr.File("shut/in/file", 1)
	tr.Mode("shut", 0o555)
	defer tr.Mode("shut", 0o755)
	if code, out, _ := call(t, tr.Path, 0, "delete", "-n", "shut/in"); code != exitIncomplete || !strings.Contains(out, "in: cannot write to "+tr.Path+"/shut: permission denied") && !strings.Contains(out, "in: cannot write "+tr.Path+"/shut: permission denied") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// TestCtrlCAtTheQuestionDeletesNothing sends the signal while nothing is typed.
func TestCtrlCAtTheQuestionDeletesNothing(t *testing.T) {
	dir := folder(t)
	t.Chdir(dir)
	r, w := io.Pipe()
	defer w.Close()
	asked := &waiter{for_: "Type yes", found: make(chan struct{})}
	go func() {
		<-asked.found
		syscall.Kill(os.Getpid(), syscall.SIGINT)
	}()
	var e bytes.Buffer
	code := run([]string{"delete", "a"}, streams{out: asked, err: &e, in: r, outWidth: 100, outHeight: 24, screen: true})
	if code != exitIncomplete || left(t, dir) != "a b.txt link" || !strings.Contains(e.String(), "nothing was deleted") {
		t.Errorf("exit %d, left %q: %s", code, left(t, dir), e.String())
	}
}

// late is a context that was canceled in the moment the answer came: the answer is seen first.
type late struct{ context.Context }

func (late) Done() <-chan struct{} { return nil }
func (late) Err() error            { return context.Canceled }

// TestCtrlCWinsOverAnAnswer has both at once.
func TestCtrlCWinsOverAnAnswer(t *testing.T) {
	yes := func() streams { return streams{out: io.Discard, in: strings.NewReader("yes\n")} }
	if !confirmed(t.Context(), yes(), &remove.Plan{}) {
		t.Error("yes is no yes")
	}
	if confirmed(late{t.Context()}, yes(), &remove.Plan{}) {
		t.Error("a yes after Ctrl-C")
	}
}

// waiter closes found when a text was written.
type waiter struct {
	bytes.Buffer
	for_  string
	found chan struct{}
	done  bool
}

func (w *waiter) Write(b []byte) (int, error) {
	n, err := w.Buffer.Write(b)
	if !w.done && strings.Contains(w.String(), w.for_) {
		w.done = true
		close(w.found)
	}
	return n, err
}

// TestWhatWasTypedBeforeIsNoAnswer asks for what was typed to be dropped, before the question
// and after the table.
func TestWhatWasTypedBeforeIsNoAnswer(t *testing.T) {
	dir := folder(t)
	t.Chdir(dir)
	var o, e bytes.Buffer
	in := strings.NewReader("yes\n")
	run([]string{"delete", "a"}, streams{out: &o, err: &e, in: in, outWidth: 100, outHeight: 24, screen: true, forget: func() {
		if !strings.Contains(o.String(), "LAST WRITTEN") || strings.Contains(o.String(), "Type yes") {
			t.Errorf("dropped too early or too late:\n%s", o.String())
		}
		in.Seek(0, io.SeekEnd)
	}})
	if left(t, dir) != "a b.txt link" {
		t.Error("an answer from before the question was taken")
	}
}

// TestDeleteSpeaksKorean deletes in Korean.
func TestDeleteSpeaksKorean(t *testing.T) {
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	dir := folder(t)
	code, out, errOut := answer(t, dir, "yes\n", "a", "/usr", "..")
	for _, want := range []string{"마지막 쓰기", "방금  ", "지울 수 없음:", "/usr: 시스템에 필요한 폴더", "..: 이름으로 적어야 함(예: ../app)", "영구히 지우려면 yes를 입력하세요: ", "파일과 폴더 2개", "남은 공간 "} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s%s", want, out, errOut)
		}
	}
	// One that was asked for is still there.
	if code != exitIncomplete || left(t, dir) != "b.txt link" {
		t.Errorf("exit %d, left %q", code, left(t, dir))
	}
}

// TestAFrameDeletesNothing presses the keys that delete in a frame of a real folder. There nobody
// reads the list before the next key.
func TestAFrameDeletesNothing(t *testing.T) {
	for _, args := range [][]string{{}, {"--read-only"}} {
		dir := folder(t)
		code, out, errOut := call(t, dir, 0, append([]string{"browse", "--snapshot", "100x24", "--keys", "d,c,y,e,s,enter", dir}, args...)...)
		if code != exitDone || left(t, dir) != "a b.txt link" || strings.Contains(out, "Deleted") || strings.Contains(out, "to delete") {
			t.Errorf("%v: exit %d, left %q\n%s%s", args, code, left(t, dir), out, errOut)
		}
	}
}

// TestPathsAreWhole deletes from folders with long names on a narrow terminal: two paths that
// differ in the middle have to look different. The space at the end of a name is seen.
func TestPathsAreWhole(t *testing.T) {
	tr := fstree.New(t)
	long := strings.Repeat("long name ", 12)
	tr.File(long+"one/in/file", 1)
	tr.File(long+"two/in/file", 1)
	tr.File("file  ", 1)
	t.Chdir(tr.Path)
	var o, e bytes.Buffer
	code := run([]string{"delete", "-n", long + "one/in", long + "two/in", "file  "}, streams{out: &o, err: &e, in: strings.NewReader(""), outWidth: 60, outHeight: 24, screen: true})
	for _, want := range []string{tr.Path + "/" + long + "one/in/\n", tr.Path + "/" + long + "two/in/\n", tr.Path + `/file\x20\x20` + "\n"} {
		if code != exitDone || !strings.Contains(o.String(), want) {
			t.Errorf("exit %d, and %q is missing:\n%s%s", code, want, o.String(), e.String())
		}
	}
}

// full is an output that takes so many writes, as a file on a disk that fills up does.
type full struct{ room int }

func (f *full) Write(b []byte) (int, error) {
	if f.room--; f.room < 0 {
		return 0, syscall.ENOSPC
	}
	return len(b), nil
}

// TestNothingGoesBeforeTheListIsWritten has an output that is full before the list, and after it.
func TestNothingGoesBeforeTheListIsWritten(t *testing.T) {
	for room, rest := range map[int]string{0: "a b.txt link", 1: "b.txt link"} {
		dir := folder(t)
		t.Chdir(dir)
		var e bytes.Buffer
		code := run([]string{"delete", "--yes", "a"}, streams{out: &full{room: room}, err: &e, in: strings.NewReader("")})
		if code == exitDone || left(t, dir) != rest || !strings.Contains(e.String(), "no space left") || strings.Contains(e.String(), "nothing was deleted") != (room == 0) {
			t.Errorf("room for %d: exit %d, left %q: %s", room, code, left(t, dir), e.String())
		}
	}
}
