//go:build linux

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

func TestSinceTakesLengthsAndDates(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	for _, c := range []struct {
		in   string
		want time.Time
	}{
		{"90m", now.Add(-90 * time.Minute)},
		{"36h", now.Add(-36 * time.Hour)},
		{"1.5d", now.Add(-36 * time.Hour)},
		{"2w", now.Add(-14 * day)},
		{"1y", now.Add(-365 * day)},
		{"2026-12-01", time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)},
		{"2026-12-01 14:30", time.Date(2026, 12, 1, 14, 30, 0, 0, time.Local)},
		{"2026-12-01T14:30:05", time.Date(2026, 12, 1, 14, 30, 5, 0, time.Local)},
		{"2026-12-01T14:30:05Z", time.Date(2026, 12, 1, 14, 30, 5, 0, time.UTC)},
	} {
		got, err := parseSince(c.in, now)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("%q: %v, %v, want %v", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"", "7", "d", "0d", "-1d", "7x", "1e3d", "999999y", "yesterday", "2026-12-16", "2026-13-01"} {
		if got, err := parseSince(in, now); err == nil {
			t.Errorf("%q: %v, want an error", in, got)
		}
	}
	// Before 1970, as a length or as a date.
	for _, in := range []string{"100y", "1960-01-01"} {
		if _, err := parseSince(in, now); err == nil || !strings.Contains(err.Error(), "1970") {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestTheMomentAskedForJoinsTheTimeline(t *testing.T) {
	now := time.Now()
	// A day back is on the timeline already.
	list, p := moments(now, now.Add(-day))
	if len(list) != len(timeline) || list[p.At] != now.Add(-day).UnixNano() || !slices.IsSorted(list) {
		t.Errorf("%d moments, the one asked at %d", len(list), p.At)
	}
	// Two days back is not.
	list, p = moments(now, now.Add(-2*day))
	if len(list) != len(timeline)+1 || list[p.At] != now.Add(-2*day).UnixNano() || !slices.IsSorted(list) {
		t.Errorf("%d moments, the one asked at %d", len(list), p.At)
	}
	for i, m := range p.Timeline {
		if list[m.At] != now.Add(-timeline[i]).UnixNano() {
			t.Errorf("%s is at %d", timeline[i], m.At)
		}
	}
}

func TestGrewShowsWhereItGrew(t *testing.T) {
	tr := fstree.New(t)
	tr.File("old/file", 10_000)
	tr.Settle()
	time.Sleep(30 * time.Millisecond)
	since := time.Now()
	time.Sleep(30 * time.Millisecond)
	tr.File("backup/day/db/dump", 400_000)
	tr.File("backup/day/db/small", 4_000)
	tr.Append("old/file", 5_000)
	tr.Settle()
	code, out, errOut := call(t, tr.Path, 100, "grew", "--since", since.Format(time.RFC3339Nano))
	if code != exitDone || errOut != "" {
		t.Fatalf("exit code %d, stderr %q", code, errOut)
	}
	// The folder that holds nearly all of it is named in one line, and the
	// file that was written to is apart from what is new.
	for _, want := range []string{"backup/day/db/\n", "old/\n", "WRITTEN is the size"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	code, out, _ = call(t, tr.Path, 100, "grew", "--since", time.Now().Format(time.RFC3339Nano))
	if code != exitDone || !strings.Contains(out, "Nothing in . was made or written since") {
		t.Errorf("exit code %d:\n%s", code, out)
	}
}
