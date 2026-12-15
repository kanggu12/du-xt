package cli

import (
	"errors"
	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// newDiff is `duxt diff`.
func newDiff(s streams) *cobra.Command {
	var o scanOptions
	var since sinceValue
	var from, to string
	var asJSON, asCSV bool
	c := &cobra.Command{
		Use:     "diff [folder]",
		Short:   i18n.T("help.diff.short"),
		Long:    i18n.T("help.diff.long"),
		Example: i18n.T("help.diff.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&since, "since", i18n.T("help.diff.since"))
	f.StringVar(&from, "from", "", i18n.T("help.diff.from"))
	f.StringVar(&to, "to", "", i18n.T("help.diff.to"))
	o.ownFlags(f)
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json"))
	f.BoolVar(&asCSV, "csv", false, i18n.T("help.csv"))
	c.RunE = func(c *cobra.Command, args []string) error {
		if asJSON && asCSV {
			return usage(i18n.T("usage.formats", "--json, --csv"))
		}
		if len(args) > 1 {
			return usage(i18n.T("usage.one-folder", "diff"))
		}
		if from != "" && since.set {
			return usage(i18n.T("usage.from-since"))
		}
		if to != "" && from == "" {
			return usage(i18n.T("usage.to"))
		}
		// Two saved scans say themselves what they are of.
		if to != "" && len(args) > 0 {
			return usage(i18n.T("usage.to-folder"))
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
			// A folder that is not there has no scan to offer either.
			if _, err := os.Stat(paths[0]); err != nil {
				return err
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
			// Version 0.1.0 measured a link that it was given, and not what the link
			// leads to.
			if i, err := os.Lstat(top); err == nil && i.Mode()&fs.ModeSymlink != 0 && !cmp.Before.Options.Follow && ofOneFile(name) {
				return errors.New(i18n.T("error.link", visible.Text(top), quoted(top)))
			}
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
		return "", passed, errors.New(i18n.T("error.no-saved", top, quoted(top)))
	}
	found, passed, ok := snap.Choose(saved, at)
	if !ok {
		return "", passed, errors.New(i18n.T("error.no-earlier", top,
			at.Format("2006-01-02 15:04"), saved[0].At.Local().Format("2006-01-02 15:04")))
	}
	return found.Path, passed, nil
}

// ofOneFile reports whether a saved scan is of a file or a link, and not of a folder.
func ofOneFile(name string) bool {
	s, err := openScan(name)
	if err != nil {
		return false
	}
	defer s.close()
	first, ok := s.Next()
	n, _ := first.Inodes.Exact()
	_, more := s.Next()
	// An empty folder has its own space, and a link the length of what it says.
	return ok && !more && n == 1 && first.Apparent != ledger.Exactly(0)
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
		return nil, unusable(name, err)
	}
	return &openedScan{r, f, name}, nil
}

// Err names the file of a scan that failed its check.
func (o *openedScan) Err() error {
	if err := o.Reader.Err(); err != nil {
		return unusable(o.name, err)
	}
	return nil
}

func (o *openedScan) close() { o.file.Close() }
