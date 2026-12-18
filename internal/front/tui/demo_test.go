package tui

import (
	"context"
	"strings"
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
	if grew := after.Used - before.Used; grew < 2*mb || grew > 6*mb {
		t.Errorf("the disk filled by %d in 1.1 seconds", grew)
	}
	// Left open for hours, the disk keeps 1 GB.
	d.start = d.start.Add(-100 * time.Hour)
	if u, _ := d.Usage(mounts.Disk{}); u.Free != gb {
		t.Errorf("%d free after 100 hours", u.Free)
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
// does: one deletes again and again while the others read what that changes. With -race,
// what they share has to be kept apart.
func TestTheDemoTakesCallsAtOnce(t *testing.T) {
	d := NewLiveDemo()
	var wg sync.WaitGroup
	wg.Go(func() {
		for _, path := range []string{"/srv/tmp", "/srv/cache", "/srv/mail", "/srv/www/logs/error.log", "/srv/README"} {
			if plan, err := d.Look(t.Context(), "/srv", []string{path}, nil); err == nil {
				d.Delete(t.Context(), plan, &remove.Progress{})
			}
		}
	})
	for _, read := range []func(){
		func() { d.Now() },
		func() { d.Usage(mounts.Disk{}) },
		func() { d.Files(t.Context(), "/srv", 3) },
		func() { d.Scan(t.Context(), "/srv", scan.Options{}, nil) },
		func() { d.Watch(t.Context(), "/srv", now.Options{For: time.Millisecond}) },
	} {
		wg.Go(func() {
			for range 50 {
				read()
			}
		})
	}
	wg.Wait()
}

// TestTheDemoKeepsWhatAProgramHolds deletes java's log, then the folder it was in: the log's
// space is held once, and the folder gives back the rest of it.
func TestTheDemoKeepsWhatAProgramHolds(t *testing.T) {
	d := NewDemo()
	del := func(path string) (*remove.Plan, *remove.Result, int64) {
		t.Helper()
		before, _ := d.Usage(mounts.Disk{})
		plan, err := d.Look(t.Context(), "/srv", []string{path}, nil)
		if err != nil {
			t.Fatal(err)
		}
		r := d.Delete(t.Context(), plan, &remove.Progress{})
		after, _ := d.Usage(mounts.Disk{})
		return plan, r, after.Free - before.Free
	}
	plan, r, back := del(demoLog)
	if len(plan.Items[0].Programs) != 1 || len(r.Held) != 1 || r.Held[0].Disk != 2*gb || back != 0 {
		t.Errorf("the log: programs %v, held %v, %d back", plan.Items[0].Programs, r.Held, back)
	}
	plan, r, back = del("/srv/www")
	if len(plan.Items[0].Programs) != 0 || len(r.Held) != 0 || back != least(plan.Freed()) || back <= 0 {
		t.Errorf("/srv/www after it: programs %v, held %v, %d back of %d", plan.Items[0].Programs, r.Held, back, least(plan.Freed()))
	}
	// The now screen sees the log written to as deleted, and held with the file before it.
	w, err := d.Watch(t.Context(), "/srv", now.Options{For: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	var deleted, held bool
	for _, f := range w.Files {
		deleted = deleted || f.Path == demoLog && f.Deleted
	}
	for _, f := range w.Held {
		held = held || f.Path == demoLog && f.Disk == 2*gb
	}
	if !deleted || !held || w.Held[0].Path != demoLog {
		t.Errorf("the now screen: log deleted %v, held %v, largest first: %+v", deleted, held, w.Held)
	}
}

// TestTheDemoKeepsTheUploadApart deletes the folder that git-lfs uploads into: the upload is
// held, though it was never measured and so never counted as freed. Before it began, it does
// not begin in the deleted folder.
func TestTheDemoKeepsTheUploadApart(t *testing.T) {
	look := func(d *Demo) *now.Result {
		t.Helper()
		w, err := d.Watch(t.Context(), "/srv", now.Options{For: 3 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	d := NewDemo()
	look(d)
	before, _ := d.Usage(mounts.Disk{})
	plan, err := d.Look(t.Context(), "/srv", []string{"/srv/git"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := d.Delete(t.Context(), plan, &remove.Progress{})
	after, _ := d.Usage(mounts.Disk{})
	if len(r.Held) != 1 || r.Held[0].Path != demoUpload || after.Free-before.Free != least(plan.Freed()) {
		t.Errorf("held %v, %d back of %d", r.Held, after.Free-before.Free, least(plan.Freed()))
	}
	// Deleted before the now screen was opened, it has no upload.
	d = NewDemo()
	plan, _ = d.Look(t.Context(), "/srv", []string{"/srv/git"}, nil)
	d.Delete(t.Context(), plan, &remove.Progress{})
	for _, f := range look(d).Files {
		if f.Path == demoUpload {
			t.Errorf("an upload began in a deleted folder: %+v", f)
		}
	}
}

// TestTheDemoWritesNothingInADeletedFolder deletes the backups: the backup cannot make its next
// part, and the disk grows by what the files that are left wrote.
func TestTheDemoWritesNothingInADeletedFolder(t *testing.T) {
	d := NewDemo()
	plan, err := d.Look(t.Context(), "/srv", []string{"/srv/backup"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.Delete(t.Context(), plan, &remove.Progress{})
	w, err := d.Watch(t.Context(), "/srv", now.Options{For: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	var all int64
	for _, f := range w.Files {
		if strings.HasPrefix(f.Path, "/srv/backup/") {
			t.Errorf("%s written in a deleted folder", f.Path)
		}
		all += least(f.Grew)
	}
	if grew := w.After.Used - w.Before.Used; grew != all || grew <= 0 {
		t.Errorf("the disk grew %d, its files %d", grew, all)
	}
}
