package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/machine/hsm"
)

// fakeMmlsattr is mmlsattr for the tests: the states of the files are in a list beside it,
// and every other file is on the disk only.
const fakeMmlsattr = `#!/bin/sh
shift
for f; do
	a=$(grep -F "$f	" "$(dirname "$0")/states" | cut -f2)
	printf 'file name:            %s\nstorage pool name:    system\nWindows attributes:   %s\n\n' "$f" "${a:-ARCHIVE}"
done
`

// withMmlsattr puts mmlsattr in PATH, with the states of some files of a folder.
func withMmlsattr(t *testing.T, dir string, states map[string]string) {
	bin := t.TempDir()
	var list strings.Builder
	for path, s := range states {
		list.WriteString(filepath.Join(dir, path) + "\t" + s + "\n")
	}
	os.WriteFile(filepath.Join(bin, "states"), []byte(list.String()), 0o644)
	os.WriteFile(filepath.Join(bin, "mmlsattr"), []byte(fakeMmlsattr), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

// TestTapeTellsWhereTheFilesAre runs duxt tape with mmlsattr, and with a command for the tasks.
func TestTapeTellsWhereTheFilesAre(t *testing.T) {
	dir := archived(t)
	withMmlsattr(t, dir, map[string]string{
		"old/a.dat": "ARCHIVE OFFLINE", "old/deep/b.dat": "ARCHIVE OFFLINE", "mixed/stub.dat": "ARCHIVE MIGRATED",
		"mixed/resident.dat": "ARCHIVE PREMIGRATED", "single.bin": "ARCHIVE OFFLINE",
	})
	tasks := `printf 'TaskID Type Priority Status #DRV\n 7168 selective_recall H running 0\n 7169 migrate M waiting 0\n'`
	code, out, errOut := call(t, dir, 100, "tape", "--tasks-cmd", tasks, ".")
	want := []string{
		" M  P  R  NAME\n",
		"  4  1  1  .\n",
		"  1  1  0  mixed/\n",
		"  2  0  0  old/\n",
		"  0  0  1  new/\n",
		"  1  0  0  single.bin\n",
		"M, P and R count up to 10 files of each",
		"1 eeadm task runs: 7168\n",
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in %d %s %s", w, code, out, errOut)
		}
	}
	_, out, _ = call(t, dir, 100, "tape", "--resident", ".")
	if !strings.Contains(out, "  4  1  1  .\n") || !strings.Contains(out, "new/") || strings.Contains(out, "old/") {
		t.Errorf("%s", out)
	}
	_, out, _ = call(t, dir, 0, "tape", "--json", "--sample", "1", ".")
	all := folders(t, out)
	if m := all["old"]; m["migrated"] != 1.0 || m["resident"] != 0.0 || all["single.bin"]["file"] != true || !strings.Contains(out, `"sample":1,`) {
		t.Errorf("%s", out)
	}
	// A file given itself is asked about itself.
	_, out, _ = call(t, dir, 0, "tape", "--json", "single.bin")
	if m := folders(t, out)["."]; m["migrated"] != 1.0 || m["unknown"] != 0.0 || !strings.Contains(out, `"mmlsattr":true,"sample":10,`) {
		t.Errorf("%s", out)
	}
	// --sample 0 asks nothing, and says nothing of mmlsattr either.
	_, out, _ = call(t, dir, 100, "tape", "--sample", "0", ".")
	if strings.Contains(out, "mmlsattr") || strings.Contains(out, " M ") {
		t.Errorf("%s", out)
	}
	// In a narrow terminal what is on tape stays, and the legend goes with its columns.
	for width, want := range map[int][2]bool{36: {true, true}, 20: {false, false}} {
		_, out, _ = call(t, dir, width, "tape", ".")
		head, _, _ := strings.Cut(out, "\n")
		if strings.Contains(head, "LENGTH") || !strings.Contains(head, "ON TAPE") || strings.Contains(head, " R ") != want[0] || strings.Contains(out, "M, P and R") != want[1] {
			t.Errorf("%d: %s", width, out)
		}
	}
	for _, value := range []string{"abc", "-1"} {
		if code, _, errOut := call(t, dir, 0, "tape", "--sample", value, "."); code != 2 || !strings.Contains(errOut, "--sample takes a number of files, 0 or more") || strings.Contains(errOut, "strconv") {
			t.Errorf("%s: %d %s", value, code, errOut)
		}
	}
	_, out, _ = call(t, dir, 0, "tape", "--csv", ".")
	if !strings.HasPrefix(out, "path,path_base64,disk,apparent,tape,migrated,premigrated,resident,unknown\n") || !strings.Contains(out, "/old,,") {
		t.Errorf("%s", out)
	}
	DUXT := "DUXT_EE_TASKS_CMD"
	t.Setenv(DUXT, "exit 3")
	// What was asked is not all known.
	if code, out, _ = call(t, dir, 100, "tape", "--tasks", "."); code != 1 || !strings.Contains(out, "The eeadm tasks are not known: exit status 3.\n") {
		t.Errorf("%d %s", code, out)
	}
	t.Setenv(DUXT, "sleep 30")
	tasksTime = 300 * time.Millisecond
	defer func() { tasksTime = 10 * time.Second }()
	before := time.Now()
	if _, out, _ = call(t, dir, 0, "tape", "--tasks", "--json", "."); !strings.Contains(out, `"tasks_error":"eeadm task list did not end within 0.3 seconds"`) || time.Since(before) > 10*time.Second {
		t.Errorf("%v %s", time.Since(before), out)
	}
}

// TestTheSampleLeavesOutWhatTheScanDoes asks with a link, --exclude and --older-than: the files
// that the sizes leave out are not asked about either.
func TestTheSampleLeavesOutWhatTheScanDoes(t *testing.T) {
	dir := archived(t)
	os.Symlink("single.bin", filepath.Join(dir, "link.bin"))
	withMmlsattr(t, dir, map[string]string{
		"old/a.dat": "ARCHIVE OFFLINE", "mixed/stub.dat": "ARCHIVE MIGRATED", "mixed/resident.dat": "ARCHIVE PREMIGRATED",
		"single.bin": "ARCHIVE OFFLINE", "link.bin": "ARCHIVE OFFLINE",
	})
	// counts are the M, P and R of each row.
	counts := func(args ...string) map[string][3]float64 {
		_, out, _ := call(t, dir, 0, append(append([]string{"tape", "--json"}, args...), ".")...)
		rows := map[string][3]float64{}
		for path, f := range folders(t, out) {
			m, _ := f["migrated"].(float64)
			p, _ := f["premigrated"].(float64)
			r, _ := f["resident"].(float64)
			rows[path] = [3]float64{m, p, r}
		}
		return rows
	}
	// A link is no file of its own.
	if rows := counts(); rows["link.bin"] != [3]float64{} || rows["single.bin"] != [3]float64{1, 0, 0} {
		t.Errorf("%v", rows)
	}
	if rows := counts("--exclude", "stub.dat"); rows["mixed"] != [3]float64{0, 1, 0} {
		t.Errorf("%v", rows)
	}
	// Only the file not used for two years is asked about.
	long := time.Now().AddDate(-2, 0, 0)
	os.Chtimes(filepath.Join(dir, "mixed/resident.dat"), long, long)
	if rows := counts("--older-than", "30d"); rows["mixed"] != [3]float64{0, 1, 0} || rows["."] != [3]float64{0, 1, 0} {
		t.Errorf("%v", rows)
	}
}

// TestAClosedTerminalEndsInOrder sends the signal of a closed terminal while duxt tape waits
// for the tasks: it ends soon, with the program that the command started.
func TestAClosedTerminalEndsInOrder(t *testing.T) {
	dir := archived(t)
	t.Setenv("PATH", t.TempDir()+":"+os.Getenv("PATH"))
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	ended := make(chan int)
	go func() {
		ended <- run([]string{"tape", "--tasks-cmd", "sleep 30.75; true", "."}, streams{out: &out, err: &errOut})
	}()
	// Until the command runs.
	for wait := time.Now(); !sleeping("30.75"); time.Sleep(20 * time.Millisecond) {
		if time.Since(wait) > 5*time.Second {
			t.Fatal("the command did not start")
		}
	}
	syscall.Kill(os.Getpid(), syscall.SIGHUP)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("duxt did not end")
	}
	for wait := time.Now(); sleeping("30.75"); time.Sleep(20 * time.Millisecond) {
		if time.Since(wait) > 2*time.Second {
			t.Fatal("sleep 30.75 still runs")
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

// TestTheTimeLimitHoldsForMmlsattr gives mmlsattr that hangs: --time-limit ends the command,
// and the program with it.
func TestTheTimeLimitHoldsForMmlsattr(t *testing.T) {
	dir := archived(t)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "mmlsattr"), []byte("#!/bin/sh\nexec sleep 32.75\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	start := time.Now()
	code, out, _ := call(t, dir, 100, "tape", "--time-limit", "1s", ".")
	if code != 1 || time.Since(start) > 10*time.Second || !strings.Contains(out, "mmlsattr told nothing of 6 of the files: it was stopped before it answered.") || !strings.Contains(out, "  -  -  -  old/\n") {
		t.Errorf("%d in %v: %s", code, time.Since(start), out)
	}
	for wait := time.Now(); sleeping("32.75"); time.Sleep(20 * time.Millisecond) {
		if time.Since(wait) > 2*time.Second {
			t.Fatal("sleep 32.75 still runs")
		}
	}
	// Without a time limit, a run that does not end on its own is stopped, and said so.
	saved := hsm.RunLimit
	hsm.RunLimit = 500 * time.Millisecond
	defer func() { hsm.RunLimit = saved }()
	code, out, _ = call(t, dir, 100, "tape", ".")
	if code != 1 || !strings.Contains(out, "a run did not end within 0.5 seconds, and the files after it were not asked about.") {
		t.Errorf("%d: %s", code, out)
	}
	// eeadm task list as well, with what was asked before it.
	os.WriteFile(filepath.Join(bin, "mmlsattr"), []byte(fakeMmlsattr), 0o755)
	t.Setenv("DUXT_EE_TASKS_CMD", "exec sleep 33.25")
	code, out, _ = call(t, dir, 100, "tape", "--tasks", "--time-limit", "1s", ".")
	if code != 1 || !strings.Contains(out, "The eeadm tasks are not known: eeadm task list was stopped before it answered.") {
		t.Errorf("%d: %s", code, out)
	}
	for wait := time.Now(); sleeping("33.25"); time.Sleep(20 * time.Millisecond) {
		if time.Since(wait) > 2*time.Second {
			t.Fatal("sleep 33.25 still runs")
		}
	}
}

// TestTapeWithoutMmlsattr shows the space alone, and refuses what needs mmlsattr. Off GPFS
// what has no space on the disk is holes, and mmlsattr is not missed.
func TestTapeWithoutMmlsattr(t *testing.T) {
	dir := archived(t)
	t.Setenv("PATH", t.TempDir())
	code, out, _ := call(t, dir, 100, "tape", ".")
	if code != 0 || !strings.Contains(out, "Not on the disk, in the holes of sparse files: ") || strings.Contains(out, "mmlsattr") || strings.Contains(out, "On tape only") {
		t.Errorf("%d %s", code, out)
	}
	onGPFS(t)
	code, out, _ = call(t, dir, 100, "tape", ".")
	if head, _, _ := strings.Cut(out, "\n"); code != 0 || strings.Contains(head, " M ") || !strings.Contains(out, "needs mmlsattr of IBM Storage Scale") || !strings.Contains(out, "On tape only: ") {
		t.Errorf("%d %s", code, out)
	}
	if code, _, errOut := call(t, dir, 100, "tape", "--resident", "."); code != 2 || !strings.Contains(errOut, "--resident needs mmlsattr") {
		t.Errorf("%d %s", code, errOut)
	}
	if code, _, errOut := call(t, dir, 0, "tape", ".", "old"); code != 2 || !strings.Contains(errOut, "tape takes one folder") {
		t.Errorf("%d %s", code, errOut)
	}
}

// TestThePunchScriptGoesIntoANewFile writes the script, and does not write over a file.
func TestThePunchScriptGoesIntoANewFile(t *testing.T) {
	dir := archived(t)
	script := filepath.Join(t.TempDir(), "stub.sh")
	code, _, errOut := call(t, dir, 0, "tape", "--punch", script, "--pool", "pool1@lib1", "--older-than", "36h", "old")
	text, err := os.ReadFile(script)
	if code != 0 || err != nil || !strings.Contains(errOut, "wrote "+script+" for the pool pool1@lib1, for root") {
		t.Fatalf("%d %v %s", code, err, errOut)
	}
	for _, want := range []string{"OPTS '-p pool1@lib1'", "ACCESS_TIME) > INTERVAL '2' DAYS AND", "MODIFICATION_TIME) > INTERVAL '2' DAYS\n", "mmapplypolicy '" + filepath.Join(dir, "old") + "'"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if st, _ := os.Stat(script); st.Mode().Perm() != 0o755 {
		t.Errorf("%v", st.Mode())
	}
	// A file that is there is refused before the scan, which shows nothing then.
	os.WriteFile(script, []byte("mine"), 0o644)
	if code, out, errOut := call(t, dir, 0, "tape", "--punch", script, "--pool", "p", "old"); code != 1 || out != "" || !strings.Contains(errOut, "is there already") {
		t.Errorf("%d %s %s", code, out, errOut)
	}
	// A scan that was stopped still has the policy, which does not depend on it.
	stopped := script + "3"
	if code, _, errOut := call(t, dir, 0, "tape", "--time-limit", "1ns", "--punch", stopped, "--pool", "p,q", "old"); code != 1 || !strings.Contains(errOut, "for the pools p,q") {
		t.Errorf("%d %s", code, errOut)
	}
	if _, err := os.Stat(stopped); err != nil {
		t.Error(err)
	}
	// Ctrl-C stops all of it, and it says so.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var o, e bytes.Buffer
	args := []string{"tape", "--punch", script + "4", "--pool", "p", filepath.Join(dir, "old")}
	root := newRoot(streams{out: &o, err: &e}, args)
	root.SetArgs(args)
	root.SetOut(&o)
	root.SetErr(&e)
	if err := root.ExecuteContext(ctx); err == nil || !strings.Contains(e.String(), "stopped, so "+script+"4 was not written.") {
		t.Errorf("%v %s", err, e.String())
	}
	if _, err := os.Stat(script + "4"); err == nil {
		t.Error("a script was written after Ctrl-C")
	}
	if text, _ := os.ReadFile(script); string(text) != "mine" {
		t.Errorf("%q", text)
	}
	for _, args := range [][]string{{"--punch", script + "2"}, {"--punch", script + "2", "--pool", "a'b"}, {"--pool", "p"}, {"--sample", "-1"}, {"--punch", script + "2", "--pool", "p", "--exclude", "deep"}} {
		if code, _, _ := call(t, dir, 0, append(append([]string{"tape"}, args...), ".")...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
	if code, _, _ := call(t, dir, 0, "tape", "--punch", script+"2", "--pool", "p", "single.bin"); code != 2 {
		t.Errorf("a file: %d", code)
	}
	if _, err := os.Stat(script + "2"); err == nil {
		t.Error("a script was written without a pool")
	}
}
