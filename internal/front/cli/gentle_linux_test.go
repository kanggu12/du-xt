package cli

import (
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/machine/host"
)

// onGPFS has the folders taken for GPFS, and counts how often the program steps back.
func onGPFS(t *testing.T) *int {
	stepped := new(int)
	archive, stepBack = func(string) bool { return true }, func() { *stepped++ }
	t.Cleanup(func() { archive, stepBack = realArchive, realStepBack })
	return stepped
}

// The ones that the program has, put back after a test.
var realArchive, realStepBack = archive, stepBack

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
