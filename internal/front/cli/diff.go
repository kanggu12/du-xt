package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// newDiff is `duxt diff`.
func newDiff(s streams) *cobra.Command {
	var o scanOptions
	var since sinceValue
	var from, to string
	var asJSON, asCSV bool
	c := &cobra.Command{
		Use:   "diff [folder]",
		Short: "Compare a saved scan with the folder now, or with another saved scan",
		Long: `Compare a saved scan with the folder now, or with another saved scan.

duxt diff takes the newest scan of the folder that duxt save kept, or the newest
from --since or before, scans the folder now and shows every folder that changed.
A folder that was moved or renamed is told apart where the filesystem records when
folders were made. The scan now counts as the saved one did: with its -x,
and --exclude, unless the command line gives any of them.`,
		Example: `  duxt diff /data                      since the last saved scan
  duxt diff --since 7d /data           since the scan saved a week ago, or before
  duxt diff --from root.duxt           the folder that scan is of, now
  duxt diff --from old.duxt --to new.duxt`,
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&since, "since", "take the newest saved scan from this `time` or before: 7d, 2w, or a date like 2026-12-01")
	f.StringVar(&from, "from", "", "compare from this saved `file`")
	f.StringVar(&to, "to", "", "compare to this saved `file`, not to the folder now")
	o.ownFlags(f)
	f.BoolVar(&asJSON, "json", false, "write JSON")
	f.BoolVar(&asCSV, "csv", false, "write CSV")
	c.RunE = func(c *cobra.Command, args []string) error {
		if asJSON && asCSV {
			return usagef("only one of --json and --csv")
		}
		if len(args) > 1 {
			return usagef("diff takes one folder")
		}
		if from != "" && since.set {
			return usagef("only one of --from and --since")
		}
		if to != "" && from == "" {
			return usagef("--to needs --from")
		}
		// Two saved scans say themselves what they are of.
		if to != "" && len(args) > 0 {
			return usagef("--to compares two saved scans and takes no folder")
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		now := time.Now()
		top, err := filepath.Abs(paths[0])
		if err != nil {
			return err
		}
		// The earlier scan: the file given, or one saved of the folder.
		var passed snap.Saved
		name := from
		if name == "" {
			at := now
			if since.set {
				if at, err = parseSince(since.text, now); err != nil {
					return usageError{err}
				}
			}
			if name, passed, err = savedScan(top, at); err != nil {
				return err
			}
		}
		before, err := openScan(name)
		if err != nil {
			return err
		}
		defer before.close()
		// A file given without a folder is compared with the folder it is of, and
		// not with the one this runs in.
		if h := before.Header(); from != "" && len(args) == 0 {
			top, paths[0] = h.Top, h.Top
		}
		cmp := &report.Compared{Path: paths[0], Before: before.Header(), Passed: passed.At, Now: now}
		// The later scan: the file given, or the folder now.
		var after snap.Source
		var whole error
		if to != "" {
			later, err := openScan(to)
			if err != nil {
				return err
			}
			defer later.close()
			cmp.After, after = later.Header(), later
		} else {
			o.sameAs(f, cmp.Before.Options)
			if err := o.prepare(); err != nil {
				return err
			}
			if err := o.leftOut(paths); err != nil {
				return err
			}
			o.Identity = true
			var r *scan.Result
			whole = o.each(c.Context(), paths[:1], s, func(got *scan.Result) { r = got }, func(string, error) {})
			if r == nil {
				return whole
			}
			cmp.After, cmp.AfterNow, after = header(top, now, r, o), true, snap.Walk(r.Tree)
		}
		if cmp.Changes, err = snap.Diff(before, after); err != nil {
			return err
		}
		out, flush := buffered(s)
		switch {
		case asJSON:
			report.DiffJSON(out, cmp)
		case asCSV:
			report.DiffCSV(out, cmp)
		default:
			report.DiffTable{W: out, Width: s.outWidth, Rows: s.rows(8)}.Add(cmp)
		}
		if err := flush(); err != nil {
			return err
		}
		if whole == nil && !report.DiffComplete(cmp) {
			return exitError(exitIncomplete)
		}
		return whole
	}
	return c
}

// savedScan is the file of the scan of top in the store to compare with, from at
// or before, and the newer scan that was passed over for it, if any.
func savedScan(top string, at time.Time) (name string, passed snap.Saved, err error) {
	store, err := snap.DefaultStore()
	if err != nil {
		return "", passed, err
	}
	saved, err := store.List(top)
	if err != nil {
		return "", passed, err
	}
	if len(saved) == 0 {
		return "", passed, fmt.Errorf("no saved scan of %s; duxt save %s makes one", top, top)
	}
	found, passed, ok := snap.Choose(saved, at)
	if !ok {
		return "", passed, fmt.Errorf("no scan of %s saved at %s or before; the oldest is from %s", top,
			at.Format("2006-01-02 15:04"), saved[0].At.Local().Format("2006-01-02 15:04"))
	}
	return found.Path, passed, nil
}

// openedScan is a saved scan being read, with its file.
type openedScan struct {
	*snap.Reader
	file *os.File
	name string
}

// openScan opens a saved scan.
func openScan(name string) (*openedScan, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	r, err := snap.Open(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &openedScan{r, f, name}, nil
}

// Err names the file of a scan that failed its check.
func (o *openedScan) Err() error {
	if err := o.Reader.Err(); err != nil {
		return fmt.Errorf("%s: %w", o.name, err)
	}
	return nil
}

func (o *openedScan) close() { o.file.Close() }
