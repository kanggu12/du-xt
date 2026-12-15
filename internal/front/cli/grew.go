package cli

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// day is a day as people count it, which is enough for a period of growth.
const day = 24 * time.Hour

// timeline are the periods shown for a folder as a whole.
var timeline = []time.Duration{time.Hour, 6 * time.Hour, day, 3 * day, 7 * day, 30 * day, 90 * day, 365 * day}

// newGrew is `duxt grew`.
func newGrew(s streams) *cobra.Command {
	var o scanOptions
	var since sinceValue
	var asJSON, asCSV bool
	d := depth(report.NoLimit)
	c := &cobra.Command{
		Use:   "grew [folder ...]",
		Short: "Show what was made or written lately, without an earlier scan",
		Long: `Show what was made or written lately, without an earlier scan.

duxt reads when each file was made and last written. A file made in the period
counts in full. An older file written to in it grew by anything from nothing to
its whole size, and counts apart. What was deleted leaves nothing to count.`,
		Example: `  duxt grew /data              what grew in the last day
  duxt grew --since 7d /data
  duxt grew --since 2026-12-01 --json /data`,
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&since, "since", "the `time` to count from: 90m, 36h, 7d, 2w, 1y, or a date like 2026-12-01 (default 1d)")
	o.ownFlags(f)
	f.VarP(&d, "max-depth", "d", "with --json and --csv, show folders down to this `depth`")
	f.BoolVar(&asJSON, "json", false, "write JSON, one object for each folder given")
	f.BoolVar(&asCSV, "csv", false, "write CSV")
	c.RunE = func(c *cobra.Command, args []string) error {
		paths, err := given(args)
		if err != nil {
			return err
		}
		if asJSON && asCSV {
			return usagef("only one of --json and --csv")
		}
		if err := o.prepare(); err != nil {
			return err
		}
		if err := o.leftOut(paths); err != nil {
			return err
		}
		now := time.Now()
		from := now.Add(-day)
		if since.set {
			// Counted from the same moment as the timeline.
			if from, err = parseSince(since.text, now); err != nil {
				return usageError{err}
			}
		}
		var p report.Period
		o.Since, p = moments(now, from)
		choice := report.Choice{Depth: int(d)}

		out, flush := buffered(s)
		var add func(*scan.Result)
		failed := func(string, error) {}
		switch {
		case asJSON:
			add = func(r *scan.Result) { report.GrewJSON(out, r, choice, p) }
			failed = func(path string, err error) { report.JSONError(out, path, err) }
		case asCSV:
			w := report.NewGrewCSV(out)
			add = func(r *scan.Result) { w.Add(r, choice, p) }
		default:
			// The files directly in a folder are lines of the table.
			o.FilesTo = 1
			w := report.GrewTable{W: out, Width: s.outWidth, Rows: s.rows(12), Period: p}
			first := true
			add = func(r *scan.Result) {
				if !first {
					fmt.Fprintln(out)
				}
				first = false
				w.Add(r)
			}
		}
		err = o.each(c.Context(), paths, s, func(r *scan.Result) {
			add(r)
			if s.outWidth > 0 {
				_ = out.Flush()
			}
		}, failed)
		if err := flush(); err != nil {
			return err
		}
		return err
	}
	return c
}

// moments are the moments a scan counts from, oldest first: those of the timeline
// and the one asked about.
func moments(now, from time.Time) ([]int64, report.Period) {
	list := []int64{from.UnixNano()}
	for _, back := range timeline {
		list = append(list, now.Add(-back).UnixNano())
	}
	slices.Sort(list)
	list = slices.Compact(list)
	p := report.Period{Since: from, Now: now, At: slices.Index(list, from.UnixNano())}
	for _, back := range timeline {
		p.Timeline = append(p.Timeline, report.Moment{At: slices.Index(list, now.Add(-back).UnixNano()), Back: back})
	}
	return list, p
}

// sinceValue is the value of --since. It is read when the command starts, so that
// "1d" is a day before the scan.
type sinceValue struct {
	text string
	set  bool
}

func (v *sinceValue) Set(s string) error {
	if _, err := parseSince(s, time.Now()); err != nil {
		return err
	}
	v.text, v.set = s, true
	return nil
}

func (v *sinceValue) String() string { return "" }
func (v *sinceValue) Type() string   { return "time" }

// ago is a length of time back, like 36h or 1.5d.
var ago = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)(m|h|d|w|y)$`)

// agoUnits are the lengths of the letters in ago.
var agoUnits = map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": day, "w": 7 * day, "y": 365 * day}

// dates are the forms of a date or time that --since takes. Without a zone it is
// the local time.
var dates = []string{"2006-01-02", "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02T15:04:05"}

// parseSince reads a time back from now, or a date.
func parseSince(s string, now time.Time) (time.Time, error) {
	if m := ago.FindStringSubmatch(s); m != nil {
		n, err := strconv.ParseFloat(m[1], 64)
		back := time.Duration(n * float64(agoUnits[m[2]]))
		// More than a few centuries does not fit, and means nothing here.
		if err != nil || n <= 0 || n > 100*365 || back <= 0 {
			return time.Time{}, errors.New("not a length of time: use one like 90m, 36h, 7d, 2w or 1y")
		}
		return now.Add(-back), nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	for _, layout := range dates {
		if err == nil {
			break
		}
		t, err = time.ParseInLocation(layout, s, time.Local)
	}
	switch {
	case err != nil:
		return time.Time{}, errors.New("not a time: use one like 7d or 36h, or a date like 2026-12-01")
	case t.After(now):
		return time.Time{}, errors.New("is in the future")
	// The scan counts from 1970, and a much older time does not fit at all.
	case t.Unix() < 0:
		return time.Time{}, errors.New("is before 1970")
	}
	return t, nil
}
