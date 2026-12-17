package hsm

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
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
		got := Sample(context.Background(), dir+"/", n)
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
	if got := Sample(context.Background(), filepath.Join(dir, "a"), 1); len(got) != 1 || filepath.Base(got[0]) != "three" {
		t.Errorf("%v", got)
	}
	if got := Sample(context.Background(), filepath.Join(dir, "none"), 5); len(got) != 0 {
		t.Errorf("%v", got)
	}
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
	t.Setenv("PATH", t.TempDir())
	if Eeadm() == "" {
		if _, err := TaskList(context.Background(), ""); err != ErrNoEeadm {
			t.Error(err)
		}
	}
}
