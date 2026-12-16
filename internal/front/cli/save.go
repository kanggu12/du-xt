package cli

import (
	"cmp"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// newSave is `duxt save`.
func newSave(s streams) *cobra.Command {
	var o scanOptions
	var out string
	c := &cobra.Command{
		Use:     "save [folder]",
		Short:   i18n.T("help.save.short"),
		Long:    i18n.T("help.save.long"),
		Example: i18n.T("help.save.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.StringVarP(&out, "output", "o", "", i18n.T("help.save.output"))
	o.ownFlags(f)
	c.RunE = func(c *cobra.Command, args []string) error {
		paths, err := given(args)
		if err != nil {
			return err
		}
		if len(paths) > 1 {
			return usage(i18n.T("usage.one-folder", "save"))
		}
		// A variable that is not set, most of the time.
		if f.Changed("output") && out == "" {
			return usage(i18n.T("usage.empty-file"))
		}
		if err := o.prepare(); err != nil {
			return err
		}
		if err := o.leftOut(paths); err != nil {
			return err
		}
		o.Identity = true
		top, err := mounts.Absolute(paths[0])
		if err != nil {
			return err
		}
		at := time.Now()
		var saveErr error
		err = o.each(c.Context(), paths, s, func(r *scan.Result) {
			saveErr = save(s, r, header(top, at, r, o), out)
		}, func(string, error) {})
		// A scan that missed a part has said so. A save that failed has not.
		if saveErr != nil {
			return saveErr
		}
		return err
	}
	return c
}

// header is what a saved scan says about itself.
func header(top string, at time.Time, r *scan.Result, o scanOptions) snap.Header {
	return snap.Header{Top: top, At: at, Complete: report.Complete(r), Options: snap.Options{
		OneFilesystem: o.OneFilesystem, Follow: true, Exclude: o.patterns,
	}.With(cmp.Or(o.As, r.Path))}
}

// save writes a scan to a file, or to the store when the name is empty.
func save(s streams, r *scan.Result, h snap.Header, name string) error {
	var f *snap.Draft
	var err error
	if name != "" {
		f, err = snap.CreateAt(name)
	} else {
		var store snap.Store
		if store, err = snap.DefaultStore(); err == nil {
			f, err = store.Create(h.Top, h.At)
		}
	}
	if err != nil {
		return err
	}
	n, err := snap.Write(f, h, snap.Walk(r.Tree))
	if err != nil {
		f.Drop()
		return err
	}
	where, err := f.Keep()
	if err != nil {
		return err
	}
	if r.Tree.IsFile(tree.Top) {
		fmt.Fprintln(s.out, i18n.T("save.saved-file", visible.Text(r.Path), report.Size(r.Tree.Sizes(tree.Top).Disk), visible.Text(where)))
		return nil
	}
	fmt.Fprintln(s.out, i18n.TN("save.saved", n, visible.Text(r.Path), report.Count(int64(n)), report.Size(r.Tree.Sizes(tree.Top).Disk), visible.Text(where)))
	return nil
}

// counting are the options that change what a scan counts.
var counting = []string{"one-file-system", "exclude", "exclude-from"}

// sameAs sets the options that change what is counted to those of a saved scan,
// unless the command line gave any of them. The patterns see the path that they saw then.
func (o *scanOptions) sameAs(f *pflag.FlagSet, saved snap.Options) {
	for _, name := range counting {
		if f.Changed(name) {
			return
		}
	}
	o.OneFilesystem, o.exclude, o.As = saved.OneFilesystem, saved.Exclude, saved.As
}
