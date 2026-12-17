package cli

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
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
		Use:     "grew [folder ...]",
		Short:   i18n.T("help.grew.short"),
		Long:    i18n.T("help.grew.long"),
		Example: i18n.T("help.grew.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&since, "since", i18n.T("help.grew.since"))
	o.ownFlags(f)
	f.VarP(&d, "max-depth", "d", i18n.T("help.grew.depth"))
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json-each"))
	f.BoolVar(&asCSV, "csv", false, i18n.T("help.csv"))
	c.RunE = func(c *cobra.Command, args []string) error {
		paths, err := given(args)
		if err != nil {
			return err
		}
		if asJSON && asCSV {
			return usage(i18n.T("usage.formats", "--json, --csv"))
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
			w := report.GrewTable{W: out, Width: s.outWidth, Rows: s.rows(12), Period: p}
			// As many as it shows, the new ones first and then those written to.
			if o.FilesTo = 1; w.Rows > 0 {
				o.FilesMost, o.Files = w.Rows+2, true
				since := from.UnixNano()
				o.Rank = func(e tree.Entry) int64 {
					switch {
					// Nothing grew with these.
					case e.Disk <= 0:
					case e.Born >= since:
						return e.Disk + 1<<60
					case e.Written >= since:
						return e.Disk
					}
					return 0
				}
			}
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

// olderValue is --older-than: a time as --since takes it, or a number alone, which is days
// as other tools take it.
type olderValue sinceValue

func (v *olderValue) Set(s string) error {
	if _, err := strconv.ParseUint(s, 10, 32); err == nil {
		s += "d"
	}
	return (*sinceValue)(v).Set(s)
}

func (v *olderValue) String() string { return "" }
func (v *olderValue) Type() string   { return "time" }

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
		switch {
		case err == nil && n == 0:
			return time.Time{}, errors.New(i18n.T("usage.back-none"))
		case err != nil || n < 0 || n > 100*365 || back <= 0:
			return time.Time{}, errors.New(i18n.T("usage.back"))
		// As for a date.
		case now.Add(-back).Unix() < 0:
			return time.Time{}, errors.New(i18n.T("usage.1970"))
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
		return time.Time{}, errors.New(i18n.T("usage.time"))
	case t.After(now):
		return time.Time{}, errors.New(i18n.T("usage.future"))
	// The scan counts from 1970, and a much older time does not fit at all.
	case t.Unix() < 0:
		return time.Time{}, errors.New(i18n.T("usage.1970"))
	}
	return t, nil
}
