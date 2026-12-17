package cli

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/host"
)

// onGPFS has the folders taken for GPFS, and counts how often the program steps back.
func onGPFS(t *testing.T) *int {
	stepped := new(int)
	archive, stepBack = func(string) bool { return true }, func() { *stepped++ }
	t.Cleanup(func() {
		archive, archiveBelow, archives, stepBack = realArchive, realArchiveBelow, realArchives, realStepBack
	})
	return stepped
}

// The ones that the program has, put back after a test.
var realArchive, realArchiveBelow, realArchives, realStepBack = archive, archiveBelow, archives, stepBack

// TestTapeByItselfIsForGPFSAlone has GPFS below the folder given, on another filesystem than
// the sparse files: they are not on tape, unless --tape asks for them.
func TestTapeByItselfIsForGPFSAlone(t *testing.T) {
	dir := archived(t)
	onGPFS(t)
	archive, archiveBelow = func(string) bool { return false }, func(string) bool { return true }
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	here := files.Device(info)
	for _, c := range []struct {
		on   []uint64
		args string
		want int64
	}{{[]uint64{here + 1}, "", 0}, {[]uint64{here + 1}, "--tape", 3<<29 + 1<<28 + 10<<20}, {[]uint64{here}, "", 3<<29 + 1<<28 + 10<<20}, {nil, "", 3<<29 + 1<<28 + 10<<20}} {
		archives = func() []uint64 { return c.on }
		_, out, errOut := call(t, dir, 0, append(strings.Fields(c.args), "--json", "-s", ".")...)
		if got := least(folders(t, out)["."], "tape"); got != c.want {
			t.Errorf("%v %q: %v, want %v (%s)", c.on, c.args, got, c.want, errOut)
		}
	}
}

// TestGPFSBelowCountsAsWell has GPFS mounted below the folder given: a scan that goes on to
// other filesystems is as one of GPFS, and one that stays on one is not. A folder after it
// is read with as few readers.
func TestGPFSBelowCountsAsWell(t *testing.T) {
	dir := archived(t)
	stepped := onGPFS(t)
	archive, archiveBelow = func(string) bool { return false }, func(string) bool { return true }
	if _, out, _ := call(t, dir, 0, "--json", "."); !strings.Contains(out, `"tape":`) || *stepped != 1 {
		t.Errorf("%d: %s", *stepped, out)
	}
	if _, out, _ := call(t, dir, 0, "--json", "-x", "."); strings.Contains(out, `"tape":`) || *stepped != 1 {
		t.Errorf("%d: %s", *stepped, out)
	}
	// The table for programs has the column of what is on tape only as well.
	if _, out, _ := call(t, dir, 0, "--csv", "-s", "."); !strings.HasPrefix(out, "path,path_base64,disk,apparent,freed,inodes,at_least_because,tape\n") {
		t.Errorf("%s", out)
	}
	if _, out, _ := call(t, dir, 0, "--csv", "-x", "-s", "."); strings.Contains(strings.SplitN(out, "\n", 2)[0], "tape") {
		t.Errorf("%s", out)
	}
	var o scanOptions
	first := o.following(dir)
	archiveBelow = func(string) bool { return false }
	if then := o.following(dir); first.Readers == 0 || then.Readers != first.Readers || then.Tape {
		t.Errorf("%+v, then %+v", first, then)
	}
}

// TestGPFSShowsTapeAndStepsBackByItself measures a folder that is taken for GPFS, with and
// without the options that it sets.
func TestGPFSShowsTapeAndStepsBackByItself(t *testing.T) {
	dir := archived(t)
	stepped := onGPFS(t)
	if _, out, _ := call(t, dir, 0, "--json", "."); !strings.Contains(out, `"tape":`) || *stepped != 1 {
		t.Errorf("%d: %s", *stepped, out)
	}
	if _, out, _ := call(t, dir, 0, "--json", "--no-tape", "--no-gentle", "."); strings.Contains(out, `"tape":`) || *stepped != 1 {
		t.Errorf("%d: %s", *stepped, out)
	}
	// The last one given counts.
	if _, out, _ := call(t, dir, 0, "--json", "--no-tape", "--tape", "--gentle", "--no-gentle", "."); !strings.Contains(out, `"tape":`) || *stepped != 1 {
		t.Errorf("%d: %s", *stepped, out)
	}
	if code, _, errOut := call(t, dir, 0, "--gentle=false", "."); code != 2 || !strings.Contains(errOut, "takes no value") {
		t.Errorf("%d %s", code, errOut)
	}
	// The readers of a gentle scan are those that the computer can spare, unless -j says.
	var o scanOptions
	opts := o.following(dir)
	if want := host.Readers(host.Now()); opts.Readers < 1 || opts.Readers > host.Most || opts.Readers != want && opts.Readers != want-1 && opts.Readers != want+1 {
		t.Errorf("%d readers, want %d", opts.Readers, want)
	}
	o.Readers = 3
	if opts := o.following(dir); opts.Readers != 3 || !opts.Tape {
		t.Errorf("%+v", opts)
	}
	// On another filesystem only when it is asked for.
	archive = realArchive
	*stepped = 0
	call(t, dir, 0, "-s", ".")
	call(t, dir, 0, "-s", "--gentle", ".")
	if *stepped != 1 {
		t.Errorf("stepped back %d times", *stepped)
	}
}

// TestOneThatHangsIsNotWaitedFor asks what does not answer, as a filesystem that a server far
// away has can leave a call: the answer is not waited for past the end of ctx.
func TestOneThatHangsIsNotWaitedFor(t *testing.T) {
	never := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, ok := inTime(ctx, func() bool { <-never; return true }); ok || time.Since(start) > 2*time.Second {
		t.Errorf("answered %v after %v", ok, time.Since(start))
	}
	if v, ok := inTime(t.Context(), func() int { return 7 }); v != 7 || !ok {
		t.Errorf("%d, %v", v, ok)
	}
	// One that answers soon after counts.
	if v, ok := inTime(ctx, func() int { return 7 }); v != 7 || !ok {
		t.Errorf("late: %d, %v", v, ok)
	}
	if found := (&scanOptions{}).others(ctx, []string{t.TempDir()}); len(found) != 1 {
		t.Errorf("%v", found)
	}
}
