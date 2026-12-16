package procs

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/testutil/apart"
)

// mine finds the files this test holds open below dir.
func mine(t *testing.T, dir string) map[string]Open {
	t.Helper()
	disk, err := mounts.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	opens, _, err := NewScanner(disk.Holds).Scan()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]Open{}
	for _, o := range opens {
		if o.PID == os.Getpid() && filepath.Dir(o.Path) == dir {
			found[filepath.Base(o.Path)] = o
		}
	}
	return found
}

func TestScanFindsWhatIsHeldOpen(t *testing.T) {
	dir := t.TempDir()
	open := func(name string, flag int) *os.File {
		f, err := os.OpenFile(filepath.Join(dir, name), flag, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	log := open("log", os.O_CREATE|os.O_WRONLY|os.O_APPEND)
	if _, err := log.Write(make([]byte, 100_000)); err != nil {
		t.Fatal(err)
	}
	open("read", os.O_CREATE|os.O_RDONLY)
	gone := open("gone", os.O_CREATE|os.O_RDWR)
	if _, err := gone.Write(make([]byte, 50_000)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone.Name()); err != nil {
		t.Fatal(err)
	}

	found := mine(t, dir)
	if o := found["log"]; !o.Writing || o.Links != 1 || o.Disk < 100_000 || o.Contained {
		t.Errorf("log: %+v", o)
	}
	if o, ok := found["read"]; !ok || o.Writing {
		t.Errorf("read: %+v", o)
	}
	// The kernel's " (deleted)" is not part of the path.
	if o := found["gone"]; !o.Writing || o.Links != 0 || o.Disk < 50_000 {
		t.Errorf("gone: %+v, all %v", o, found)
	}
	if Name(os.Getpid()) == "" {
		t.Error("no name for this program")
	}
}

// TestAFileFromBeforeItsOwnMounts starts a program with mounts of its own, and gives it a file that
// was opened before, as the output of a service is. Its table does not have the mount of that.
func TestAFileFromBeforeItsOwnMounts(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c := exec.Command("sleep", "60")
	c.Stdout = f
	c.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER, Unshareflags: syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}, GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}}
	if err := c.Start(); err != nil {
		t.Skipf("no namespace here: %v", err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	disk, err := mounts.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	opens, _, err := NewScanner(disk.Holds).Scan()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(opens, func(o Open) bool { return o.PID == c.Process.Pid && o.Path == f.Name() })
	if i < 0 || opens[i].Apart || opens[i].Contained || !opens[i].Writing {
		t.Errorf("%d: %+v", i, opens)
	}
}

// TestAFileFromMountsOfAnotherProgram has a program with mounts of its own that opens a file and
// hands it to one with others again. Neither this table nor that program's has the mount of it.
func TestAFileFromMountsOfAnotherProgram(t *testing.T) {
	if !apart.Mounter(t) {
		return
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	c := exec.Command("sh", "-c", `exec 3>"$1" && unshare -m sleep 60 & exec 3>"$1" && echo ready && wait`, "sh", log)
	c.SysProcAttr = &syscall.SysProcAttr{Unshareflags: syscall.CLONE_NEWNS, Setpgid: true}
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Skipf("no namespace here: %v", err)
	}
	t.Cleanup(func() { syscall.Kill(-c.Process.Pid, syscall.SIGKILL); c.Wait() })
	out.Read(make([]byte, 10))
	disk, err := mounts.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The sleep is there a moment later.
	var opens []Open
	for range 200 {
		if opens, _, err = NewScanner(disk.Holds).Scan(); err != nil {
			t.Fatal(err)
		}
		for _, o := range opens {
			name, _ := os.ReadFile("/proc/" + strconv.Itoa(o.PID) + "/comm")
			if o.Path == log && string(name) == "sleep\n" {
				if !o.Apart || !o.Writing {
					t.Errorf("%+v", o)
				}
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("not found: %+v", opens)
}

func TestScanLeavesOtherFilesystemsOut(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	opens, _, err := NewScanner(func(mounts.Mount) bool { return false }).Scan()
	if err != nil || len(opens) != 0 {
		t.Errorf("%d files, %v", len(opens), err)
	}
}

// TestAnEndedProgramHoldsNothing looks at a program that has ended and whose parent has
// not asked how. Without root the kernel refuses its folder, whoever it belongs to, and
// it would count as one of another user.
func TestAnEndedProgramHoldsNothing(t *testing.T) {
	ended := exec.Command("true")
	if err := ended.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ended.Wait() })
	proc := "/proc/" + strconv.Itoa(ended.Process.Pid)
	for wait := 0; !holdsNothing(proc); wait++ {
		if wait > 5000 {
			t.Fatal("an ended program may hold files")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := os.Stat(proc); err != nil {
		t.Fatalf("the program is gone, and not only ended: %v", err)
	}
	if holdsNothing("/proc/self") {
		t.Error("this program holds nothing")
	}
	if !holdsNothing("/proc/no-such-program") {
		t.Error("a program that is gone may hold files")
	}
}

// TestMappedFindsWhatRuns runs a program from a folder, and deletes it then.
func TestMappedFindsWhatRuns(t *testing.T) {
	dir := t.TempDir()
	// The shell runs by any name. Where one program is all of the small ones, sleep does not.
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	// The kernel writes a line break as \012 there, and nothing else.
	path := filepath.Join(dir, "it is\na program")
	if err := os.WriteFile(path, b, 0o700); err != nil {
		t.Fatal(err)
	}
	program := exec.Command(path, "-c", "read -r line")
	// It waits for a line that does not come.
	in, err := program.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := program.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { program.Process.Kill(); program.Wait() })
	disk, err := mounts.Find(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, links := range []uint64{1, 0} {
		s := NewScanner(disk.Holds)
		if _, _, err := s.Scan(); err != nil {
			t.Fatal(err)
		}
		var found []Open
		for _, o := range s.Mapped() {
			if o.PID == program.Process.Pid && filepath.Dir(o.Path) == dir {
				found = append(found, o)
			}
		}
		if len(found) != 1 || found[0].Path != path || found[0].Links != links || found[0].Disk < int64(len(b)) || found[0].Contained {
			t.Errorf("with %d names: %+v", links, found)
		}
		if links == 1 {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Others are left out.
	if list := NewScanner(func(mounts.Mount) bool { return false }).Mapped(); len(list) != 0 {
		t.Errorf("%d files of no filesystem", len(list))
	}
}

// TestLoopsAreTheFilesBehindDisks makes up a folder as the kernel has it.
func TestLoopsAreTheFilesBehindDisks(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"loop0/loop/backing_file": "/srv/disk image\n", "loop1/size": "0\n", "sda/loop/backing_file": "/no\n"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := loopsIn(dir); len(got) != 1 || got["loop0"] != "/srv/disk image" {
		t.Errorf("%q", got)
	}
	if got := loopsIn(filepath.Join(dir, "nothing")); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

// TestOneOfEachSetOfMounts runs as a user who may not see which set a program of root has.
func TestOneOfEachSetOfMounts(t *testing.T) {
	if !apart.Stranger(t) {
		return
	}
	own, err := mounts.Table("self")
	if err != nil || len(own) == 0 {
		t.Fatalf("%d mounts, %v", len(own), err)
	}
	seen := map[int]int{own[0].ID: os.Getpid()}
	for _, o := range Others() {
		if first := o.Mounts[0].ID; seen[first] != 0 {
			t.Errorf("%d has the mounts of %d", o.PID, seen[first])
		} else {
			seen[first] = o.PID
		}
	}
}
