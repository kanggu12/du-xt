package hsm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fake is a program in place of mmlsattr. It writes a block for each file, with the attributes
// that are in it, and a complaint of a file that holds "denied", as mmlsattr does for a file
// that it may not read. Each run adds a line to calls.
const fake = `#!/bin/sh
echo "$#" >> "$(dirname "$0")/calls"
[ "$1" = -L ] || exit 2
shift
rc=0
for f; do
	a=$(cat "$f")
	if [ "$a" = denied ]; then
		echo "mmlsattr: Permission denied: $f" >&2
		rc=1
		continue
	fi
	printf 'file name:            %s\nmetadata replication: 1 max 2\nstorage pool name:    system\nWindows attributes:   %s\n' "$f" "$a"
done
exit $rc
`

// write puts a program into a folder.
func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestStatesAskInParts gives mmlsattr more files than one run takes, one that it may not read
// among them.
func TestStatesAskInParts(t *testing.T) {
	dir := t.TempDir()
	mmlsattr := write(t, t.TempDir(), "mmlsattr", fake)
	var files []string
	for i := range 2500 {
		path := filepath.Join(dir, strconv.Itoa(i))
		text := []string{"ARCHIVE", "ARCHIVE PREMIGRATED", "ARCHIVE OFFLINE"}[i%3]
		if i == 7 {
			text = "denied"
		}
		os.WriteFile(path, []byte(text), 0o644)
		files = append(files, path)
	}
	states, complaint, err := States(context.Background(), mmlsattr, files)
	if err != nil || len(states) != 2499 || states[files[0]] != Resident || states[files[1]] != Premigrated || states[files[2]] != Migrated {
		t.Fatalf("%d states, %v", len(states), err)
	}
	if _, ok := states[files[7]]; ok || !strings.Contains(complaint, "Permission denied") {
		t.Errorf("%q", complaint)
	}
	calls, _ := os.ReadFile(filepath.Join(filepath.Dir(mmlsattr), "calls"))
	if got := strings.Fields(string(calls)); !slices.Equal(got, []string{"1001", "1001", "501"}) {
		t.Errorf("runs with %v arguments", got)
	}
}

// TestALeftProgramDoesNotEndTheRuns has mmlsattr leave a program behind that holds its output:
// the run ended well, and the next ones are asked as well.
func TestALeftProgramDoesNotEndTheRuns(t *testing.T) {
	files := offline(t, 1500)
	mmlsattr := write(t, t.TempDir(), "mmlsattr", strings.Replace(fake, "exit $rc", "sleep 6.75 &\nexit $rc", 1))
	states, _, err := States(context.Background(), mmlsattr, files)
	if err != nil || len(states) != 1500 {
		t.Errorf("%d states, %v", len(states), err)
	}
	// What it left behind went with it.
	gone(t, "6.75")
}

// TestARunThatEndedPastTheLimitToldAll has mmlsattr end at once, with a program that it left
// behind holding the output past the limit: it told all, and the asking goes on.
func TestARunThatEndedPastTheLimitToldAll(t *testing.T) {
	saved := RunLimit
	RunLimit = 600 * time.Millisecond
	t.Cleanup(func() { RunLimit = saved })
	files := make([]string, 1500)
	for i := range files {
		files[i] = "/g/" + strconv.Itoa(i)
	}
	// It answers at once, with no program for each file, and leaves a sleep longer than the
	// limit and than the wait for the output.
	mmlsattr := write(t, t.TempDir(), "mmlsattr", `#!/bin/sh
shift
for f; do printf 'file name:            %s\nWindows attributes:   ARCHIVE OFFLINE\n' "$f"; done
sleep 3.25 &
exit 0
`)
	start := time.Now()
	states, _, err := States(context.Background(), mmlsattr, files)
	if time.Since(start) > 5*time.Second {
		t.Errorf("in %v", time.Since(start))
	}
	if err != nil || len(states) != 1500 {
		t.Errorf("%d states, %v", len(states), err)
	}
	gone(t, "3.25")
}

// offline makes n files that the fake mmlsattr tells are on tape alone.
func offline(t *testing.T, n int) []string {
	dir := t.TempDir()
	var files []string
	for i := range n {
		path := filepath.Join(dir, strconv.Itoa(i))
		os.WriteFile(path, []byte("ARCHIVE OFFLINE"), 0o644)
		files = append(files, path)
	}
	return files
}

// gone waits a little for a sleep of so many seconds to be gone, and fails when it is not.
func gone(t *testing.T, seconds string) {
	t.Helper()
	for wait := time.Now(); sleeping(seconds); time.Sleep(20 * time.Millisecond) {
		if time.Since(wait) > 2*time.Second {
			t.Fatalf("sleep %s still runs", seconds)
		}
	}
}

// TestAHangingRunEndsTheAsking gives mmlsattr that hangs: the run is stopped at the limit, with
// what it started, and the files of the next run are not asked about.
func TestAHangingRunEndsTheAsking(t *testing.T) {
	saved := RunLimit
	RunLimit = 300 * time.Millisecond
	t.Cleanup(func() { RunLimit = saved })
	// The sleep is started by the program, and not the program itself.
	mmlsattr := write(t, t.TempDir(), "mmlsattr", strings.Replace(fake, "rc=0", "sleep 31.25 &\nwait", 1))
	files := make([]string, 1500)
	for i := range files {
		files[i] = "/g/" + strconv.Itoa(i)
	}
	start := time.Now()
	states, _, err := States(context.Background(), mmlsattr, files)
	if !errors.Is(err, ErrSlow) || len(states) != 0 || time.Since(start) > 5*time.Second {
		t.Errorf("%d states, %v, in %v", len(states), err, time.Since(start))
	}
	calls, _ := os.ReadFile(filepath.Join(filepath.Dir(mmlsattr), "calls"))
	if got := strings.Fields(string(calls)); len(got) != 1 {
		t.Errorf("runs with %v arguments", got)
	}
	gone(t, "31.25")
}

// TestASampleLooksAtSoManyNames leaves out all files but one, which is in a folder after many
// that are left out: a sample of one finds it after a few of them, and not after many.
func TestASampleLooksAtSoManyNames(t *testing.T) {
	for _, c := range []struct {
		out  int
		want int
	}{{50, 1}, {1000, 0}} {
		dir := t.TempDir()
		for i := range c.out {
			os.WriteFile(filepath.Join(dir, "out"+strconv.Itoa(i)), nil, 0o644)
		}
		os.MkdirAll(filepath.Join(dir, "z"), 0o755)
		os.WriteFile(filepath.Join(dir, "z", "in"), nil, 0o644)
		keep := func(path string, info fs.FileInfo) bool { return !strings.Contains(path, "/out") }
		if got := Sample(context.Background(), dir, 1, keep); len(got) != c.want {
			t.Errorf("%d left out: %v", c.out, got)
		}
	}
}

// TestNoMmlsattrIsAnError runs a program that is not there.
func TestNoMmlsattrIsAnError(t *testing.T) {
	if _, _, err := States(context.Background(), "/nothing/mmlsattr", []string{"/a"}); err == nil {
		t.Error("no error")
	}
}

// TestTheSampleIsTheFirstFilesFound takes files from a tree with folders inside, a link, an
// empty folder and a name with a line break.
func TestTheSampleIsTheFirstFilesFound(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a/b/c/one", "a/b/two", "a/three", "d/four"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	os.Symlink("/etc/passwd", filepath.Join(dir, "a", "link"))
	os.Mkdir(filepath.Join(dir, "a", "empty"), 0o755)
	os.WriteFile(filepath.Join(dir, "a", "two\nlines"), nil, 0o644)
	for n, want := range map[int]int{0: 0, 1: 1, 3: 3, 10: 4} {
		got := Sample(context.Background(), dir+"/", n, nil)
		if len(got) != want {
			t.Errorf("%d: %v", n, got)
		}
		for _, f := range got {
			if st, err := os.Lstat(f); err != nil || !st.Mode().IsRegular() {
				t.Errorf("%s: %v", f, err)
			}
		}
	}
	// The files right in a folder come before those further down.
	if got := Sample(context.Background(), filepath.Join(dir, "a"), 1, nil); len(got) != 1 || filepath.Base(got[0]) != "three" {
		t.Errorf("%v", got)
	}
	if got := Sample(context.Background(), filepath.Join(dir, "none"), 5, nil); len(got) != 0 {
		t.Errorf("%v", got)
	}
	// What keep leaves out: a folder with what is in it, and a file. It is asked with what
	// Lstat says.
	asked := 0
	keep := func(path string, info fs.FileInfo) bool {
		asked++
		if info.Name() != filepath.Base(path) {
			t.Errorf("%s: %s", path, info.Name())
		}
		return info.Name() != "b" && info.Name() != "four"
	}
	if got := Sample(context.Background(), dir, 10, keep); len(got) != 1 || filepath.Base(got[0]) != "three" || asked == 0 {
		t.Errorf("%v", got)
	}
	// A folder with a line break in its path gives nothing.
	broken := filepath.Join(dir, "two\nlines-dir")
	os.Mkdir(broken, 0o755)
	os.WriteFile(filepath.Join(broken, "file"), nil, 0o644)
	if got := Sample(context.Background(), broken, 10, nil); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// TestALateListIsStoppedWithWhatItStarted gives a command that writes the heads of the list and
// then waits, in a program that sh starts: both stop when the time is up.
func TestALateListIsStoppedWithWhatItStarted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := TaskList(ctx, `printf 'TaskID Type Priority Status\n'; sleep 30.25; true`); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("took %v", took)
	}
	// What is gone does not show its command line any more.
	for wait := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if !sleeping("30.25") {
			break
		}
		if time.Since(wait) > 2*time.Second {
			t.Fatal("sleep 30.25 still runs")
		}
	}
}

// sleeping reports whether a program sleep runs for so many seconds.
func sleeping(seconds string) bool {
	lines, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, l := range lines {
		if b, err := os.ReadFile(l); err == nil && string(b) == "sleep\x00"+seconds+"\x00" {
			return true
		}
	}
	return false
}

// TestTasksRunACommand runs a command in place of eeadm, as one that asks another computer.
func TestTasksRunACommand(t *testing.T) {
	tasks, err := TaskList(context.Background(), `printf 'TaskID Type Priority Status\n 12 migrate M running\n 13 recall H waiting\n'`)
	if err != nil || tasks.Running != 1 || tasks.IDs[0] != "12" {
		t.Errorf("%+v %v", tasks, err)
	}
	if _, err := TaskList(context.Background(), "exit 3"); err == nil {
		t.Error("no error")
	}
	// A list that ends in a failure is no list, with what it said of why: to its errors, or
	// else in its output, where eeadm writes its own.
	for _, command := range []string{
		`printf 'TaskID Type Priority Status\n'; echo 'GLESL700E: no such pool' >&2; exit 1`,
		`printf 'TaskID Type Priority Status\nGLESL700E: no such pool\n'; exit 1`,
		`echo 'Warning: Permanently added tape1' >&2; echo 'GLESL700E: no such pool' >&2; exit 1`,
	} {
		if _, err := TaskList(context.Background(), command); err == nil || !strings.HasSuffix(err.Error(), ": GLESL700E: no such pool") {
			t.Errorf("%s: %v", command, err)
		}
	}
	// The line of heads says nothing of why.
	if _, err := TaskList(context.Background(), `printf 'TaskID Type Priority Status\n'; exit 1`); err == nil || err.Error() != "exit status 1" {
		t.Errorf("%v", err)
	}
	// A list that ended well is a list, though a program that it left behind holds on to it.
	tasks, err = TaskList(context.Background(), `printf 'TaskID Type Priority Status\n 12 migrate M running\n'; sleep 6.25 & exit 0`)
	if err != nil || tasks.Running != 1 {
		t.Errorf("%+v %v", tasks, err)
	}
	gone(t, "6.25")
	// Also when the time is over meanwhile.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	tasks, err = TaskList(ctx, `printf 'TaskID Type Priority Status\n 12 migrate M running\n'; sleep 3.75 & exit 0`)
	if err != nil || tasks.Running != 1 {
		t.Errorf("past the time: %+v %v", tasks, err)
	}
	gone(t, "3.75")
	// One that ended with an error says why, though the time was over while what it left
	// behind held on to the output.
	ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = TaskList(ctx, `printf 'TaskID Type Priority Status\n'; echo 'GLESL700E: no such pool' >&2; sleep 4.75 & exit 1`)
	if err == nil || err.Error() != "exit status 1: GLESL700E: no such pool" {
		t.Errorf("%v", err)
	}
	gone(t, "4.75")
	t.Setenv("PATH", t.TempDir())
	if Eeadm() == "" {
		if _, err := TaskList(context.Background(), ""); err != ErrNoEeadm {
			t.Error(err)
		}
	}
}
