package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
)

// folder makes a folder with n files in it.
func folder(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range n {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d", i)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestAFolderIsLookedAt looks at a folder with saved scans of it.
func TestAFolderIsLookedAt(t *testing.T) {
	dir := folder(t, 5)
	store := snap.Store{Dir: t.TempDir()}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	// Two saved scans, made out of order.
	for _, when := range []time.Time{at.Add(time.Hour), at} {
		f, keep, err := store.Create(dir, when)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("anything")
		if _, err := keep(); err != nil {
			t.Fatal(err)
		}
	}
	r := Run(dir, store, nil)
	for name, err := range map[string]error{"disk": r.DiskErr, "usage": r.UsageErr, "dated": r.DatedErr, "store": r.StoreErr, "probe": r.ProbeErr} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if r.Disk.Mount == "" || r.Usage.Used+r.Usage.Free <= 0 {
		t.Errorf("the filesystem: %+v, %+v", r.Disk, r.Usage)
	}
	if len(r.Saved) != 2 || !r.Saved[0].Equal(at) || !r.Saved[1].Equal(at.Add(time.Hour)) {
		t.Errorf("saved %v", r.Saved)
	}
	if len(r.Probe.Asks) != 5 || r.Probe.List <= 0 {
		t.Errorf("asked %d names, listed in %v", len(r.Probe.Asks), r.Probe.List)
	}
}

// TestDatedAgreesWithGrew checks the answer about birth times against what a
// scan of the same folder finds: grew counts the new files as written where
// the filesystem has no birth times.
func TestDatedAgreesWithGrew(t *testing.T) {
	dir := folder(t, 3)
	r := Run(dir, snap.Store{Dir: t.TempDir()}, nil)
	res, err := scan.Run(context.Background(), dir, scan.Options{Since: []int64{time.Now().Add(-time.Hour).UnixNano()}}, &scan.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	if g := res.Tree.Grew(tree.Top, 0); g.Undated == r.Dated {
		t.Errorf("dated %v, and the scan's growth undated %v", r.Dated, g.Undated)
	}
}

// TestAskTakesAtMostSoMany asks about a folder larger than the questions.
func TestAskTakesAtMostSoMany(t *testing.T) {
	r := Run(folder(t, Asks+20), snap.Store{Dir: t.TempDir()}, nil)
	if len(r.Probe.Asks) != Asks {
		t.Errorf("%d asked", len(r.Probe.Asks))
	}
	empty := Run(t.TempDir(), snap.Store{Dir: t.TempDir()}, nil)
	if empty.ProbeErr != nil || len(empty.Probe.Asks) != 0 {
		t.Errorf("an empty folder: %v, %d asked", empty.ProbeErr, len(empty.Probe.Asks))
	}
}

// TestWhatCannotBeFoundIsSaid looks at a folder that is not there, with a
// store that could not be found.
func TestWhatCannotBeFoundIsSaid(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	r := Run(missing, snap.Store{}, errors.New("no home"))
	if r.ProbeErr == nil || r.DatedErr == nil || r.StoreErr == nil {
		t.Errorf("probe %v, dated %v, store %v", r.ProbeErr, r.DatedErr, r.StoreErr)
	}
}

// TestSpread takes the time half answered within, the time 99 in 100 did and
// the slowest from a known list, in any order: of 200, the 100th and 198th.
func TestSpread(t *testing.T) {
	r := &Report{}
	for i := 200; i >= 1; i-- {
		r.Probe.Asks = append(r.Probe.Asks, time.Duration(i)*time.Microsecond)
	}
	middle, p99, slowest := r.Spread()
	if middle != 100*time.Microsecond || p99 != 198*time.Microsecond || slowest != 200*time.Microsecond {
		t.Errorf("%v %v %v", middle, p99, slowest)
	}
	if r.Probe.Asks[0] != 200*time.Microsecond {
		t.Error("the list was sorted in place")
	}
	if a, b, c := (&Report{}).Spread(); a+b+c != 0 {
		t.Error("an empty list has times")
	}
}
