package tui

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// TestTheDemoToTryGoesWithTheClock reads the clock of the demo that --demo opens: it goes on
// as this computer's does, however often it is read, and the disk fills with it.
func TestTheDemoToTryGoesWithTheClock(t *testing.T) {
	d := NewLiveDemo()
	first := d.Now()
	before, _ := d.Usage(mounts.Disk{})
	// Read many times, as the screen does: a frame's demo would be a second later at each.
	for range 50 {
		d.Now()
	}
	time.Sleep(1100 * time.Millisecond)
	if gone := d.Now().Sub(first); gone < time.Second || gone > 3*time.Second {
		t.Errorf("%v on the clock after 1.1 seconds", gone)
	}
	after, _ := d.Usage(mounts.Disk{})
	if grew := after.Used - before.Used; grew != 2*mb {
		t.Errorf("the disk filled by %d in a second", grew)
	}
}

// TestALookOfTheDemoTakesItsTime has the now screen of the demo to try look: it takes as long
// as it says, and ends at once when the screen leaves.
func TestALookOfTheDemoTakesItsTime(t *testing.T) {
	d := NewLiveDemo()
	start := time.Now()
	r, err := d.Watch(t.Context(), "/srv", now.Options{For: 300 * time.Millisecond})
	if took := time.Since(start); err != nil || took < 300*time.Millisecond || len(r.Files) == 0 {
		t.Errorf("%v after %v: %+v", err, took, r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start = time.Now()
	if _, err := d.Watch(ctx, "/srv", now.Options{For: time.Minute}); err == nil || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

// TestTheDemoTakesCallsAtOnce calls the demo to try from several goroutines, as the screen
// does: with -race, what they share has to be kept apart.
func TestTheDemoTakesCallsAtOnce(t *testing.T) {
	d := NewLiveDemo()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				d.Now()
				d.Usage(mounts.Disk{})
				d.Files(t.Context(), "/srv", 3)
				d.Scan(t.Context(), "/srv", scan.Options{}, nil)
				d.Watch(t.Context(), "/srv", now.Options{For: time.Millisecond})
			}
		})
	}
	wg.Go(func() {
		plan, err := d.Look(t.Context(), "/srv", []string{"/srv/tmp"}, nil)
		if err == nil {
			d.Delete(t.Context(), plan, &remove.Progress{})
		}
	})
	wg.Wait()
}
