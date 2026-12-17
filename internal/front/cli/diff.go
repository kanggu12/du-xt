package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// diffOptions say which two scans are compared: the files from and to, or the one saved before
// since and the folder as it is now.
type diffOptions struct {
	scanOptions
	since    sinceValue
	from, to string
}

// newDiff is `duxt diff`.
func newDiff(s streams) *cobra.Command {
	var o diffOptions
	var asJSON, asCSV bool
	c := &cobra.Command{
		Use:     "diff [folder]",
		Short:   i18n.T("help.diff.short"),
		Long:    i18n.T("help.diff.long"),
		Example: i18n.T("help.diff.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&o.since, "since", i18n.T("help.diff.since"))
	f.StringVar(&o.from, "from", "", i18n.T("help.diff.from"))
	f.StringVar(&o.to, "to", "", i18n.T("help.diff.to"))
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
		// A variable that is not set, most of the time.
		if f.Changed("from") && o.from == "" || f.Changed("to") && o.to == "" {
			return usage(i18n.T("usage.empty-file"))
		}
		if o.from != "" && o.since.set {
			return usage(i18n.T("usage.from-since"))
		}
		if o.to != "" && o.from == "" {
			return usage(i18n.T("usage.to"))
		}
		// Two saved scans say themselves what they are of.
		if o.to != "" && len(args) > 0 {
			return usage(i18n.T("usage.to-folder"))
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		given := paths[0]
		cmp, whole, err := o.compare(c.Context(), s, f, paths, len(args) > 0)
		if err != nil {
			// What is wrong with the command line is for the one who wrote it.
			if wrong := (usageError{}); asJSON && !errors.As(err, &wrong) {
				out, flush := buffered(s)
				// A file given alone tells the folder it is of once it is read, and one that
				// could not be read does not.
				top := paths[0]
				if o.from != "" && len(args) == 0 && top == given {
					top = ""
				}
				report.JSONError(out, top, err)
				if err := flush(); err != nil {
					return err
				}
			}
			// What a scan could not do was said as it ended.
			if whole != nil {
				return whole
			}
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

// compare makes the comparison, and named is set when a folder was given. whole is what the
// command ends with when part of the folder could not be measured. With an error as well, none
// of it could.
func (o *diffOptions) compare(ctx context.Context, s streams, f *pflag.FlagSet, paths []string, named bool) (cmp *report.Compared, whole, err error) {
	now := time.Now()
	top, err := mounts.Absolute(paths[0])
	if err != nil {
		return nil, nil, err
	}
	// The earlier scan: the file given, or one saved of the folder.
	var passed snap.Saved
	name := o.from
	if name == "" {
		at := now
		if o.since.set {
			if at, err = parseSince(o.since.text, now); err != nil {
				return nil, nil, usageError{err}
			}
		}
		// A folder that is not there has no scan to offer either.
		if _, err := os.Stat(paths[0]); err != nil {
			return nil, nil, err
		}
		if name, passed, err = savedScan(top, at); err != nil {
			return nil, nil, err
		}
	}
	before, err := openScan(name)
	if err != nil {
		return nil, nil, err
	}
	// A file given without a folder is compared with the folder it is of, and
	// not with the one this runs in.
	if h := before.Header(); o.from != "" && !named {
		top, paths[0] = h.Top, h.Top
	}
	cmp = &report.Compared{Path: paths[0], Before: before.Header(), Passed: passed.At, PassedDamaged: passed.Damaged, Now: now}
	// The later scan: the file given, or the folder now.
	var after snap.Source
	if o.to != "" {
		later, err := openScan(o.to)
		if err != nil {
			return nil, nil, err
		}
		cmp.After, after = later.Header(), later
	} else {
		// Version 0.1.0 measured a link that it was given, and not what the link
		// leads to.
		if i, err := os.Lstat(top); err == nil && i.Mode()&fs.ModeSymlink != 0 && !cmp.Before.Options.Follow && ofOneFile(name) {
			return nil, nil, i18n.E("error.link", visible.Text(top), quoted(top))
		}
		o.sameAs(f, cmp.Before.Options)
		if err := o.prepare(); err != nil {
			return nil, nil, err
		}
		if err := o.leftOut(paths); err != nil {
			return nil, nil, err
		}
		o.Identity = true
		var r *scan.Result
		failed := i18n.E("error.stopped")
		whole = o.each(ctx, paths[:1], s, func(got *scan.Result) { r = got }, func(_ string, err error) { failed = err })
		if r == nil {
			return nil, whole, failed
		}
		cmp.After, cmp.AfterNow, after = header(top, now, r, o.scanOptions), true, snap.Walk(r.Tree)
	}
	if cmp.Changes, err = snap.Diff(before, after); err != nil {
		return nil, nil, err
	}
	return cmp, whole, nil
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
		return "", passed, i18n.E("error.no-saved", top, quoted(top))
	}
	found, passed, ok := snap.Choose(saved, at)
	if !ok {
		return "", passed, i18n.E("error.no-earlier", top,
			at.Format("2006-01-02 15:04"), saved[0].At.Local().Format("2006-01-02 15:04"))
	}
	return found.Path, passed, nil
}

// ofOneFile reports whether a saved scan is of a file or a link, and not of a folder.
func ofOneFile(name string) bool {
	s, err := openScan(name)
	if err != nil {
		return false
	}
	first, ok := s.Next()
	n, _ := first.Inodes.Exact()
	_, more := s.Next()
	// An empty folder has its own space, and a link the length of what it says.
	return ok && !more && n == 1 && first.Apparent != ledger.Exactly(0)
}

// openedScan is a saved scan being read.
type openedScan struct {
	*snap.Reader
	name string
}

// openScan opens a saved scan. It is taken into memory whole: the scan to compare with can take
// minutes, and another program that saves into the same file meanwhile is not to wait for that,
// nor to change what is read here.
func openScan(name string) (*openedScan, error) {
	f, err := os.Open(name)
	// The file, and what is wrong with it: "open" says nothing more.
	if at := (*fs.PathError)(nil); errors.As(err, &at) {
		return nil, fmt.Errorf("%s: %w", name, at.Err)
	}
	if err != nil {
		return nil, err
	}
	// This ends the lock as well.
	defer f.Close()
	if err := files.Lock(f, false); err != nil {
		return nil, err
	}
	// Not all of a large file that is something else.
	b := make([]byte, snap.Head)
	if n, err := io.ReadFull(f, b); err != nil || !snap.Is(b) {
		b = b[:n]
	} else if b, err = io.ReadAll(io.MultiReader(bytes.NewReader(b), f)); err != nil {
		return nil, err
	}
	r, err := snap.Open(bytes.NewReader(b))
	if err != nil {
		return nil, unusable(name, err)
	}
	return &openedScan{r, name}, nil
}

// Err names the file of a scan that failed its check.
func (o *openedScan) Err() error {
	if err := o.Reader.Err(); err != nil {
		return unusable(o.name, err)
	}
	return nil
}
