package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// newCheck is `duxt check`.
func newCheck(s streams) *cobra.Command {
	var o scanOptions
	var apparent, asJSON bool
	var limit sizeValue
	c := &cobra.Command{
		Use:     "check --max=SIZE [folder ...]",
		Short:   i18n.T("help.check.short"),
		Long:    i18n.T("help.check.long"),
		Example: i18n.T("help.check.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&limit, "max", i18n.T("help.check.max"))
	f.BoolVar(&apparent, "apparent-size", false, i18n.T("help.check.apparent"))
	o.ownFlags(f)
	o.ageFlag(f)
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json-each"))
	c.RunE = func(c *cobra.Command, args []string) error {
		if !limit.set {
			return usage(i18n.T("usage.max"))
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		if err := o.prepare(); err != nil {
			return err
		}
		if err := o.leftOut(paths); err != nil {
			return err
		}
		out, flush := buffered(s)
		anyOver := false
		err = o.each(c.Context(), paths, s, func(r *scan.Result) {
			size := r.Tree.Sizes(tree.Top).Disk
			if apparent {
				size = r.Tree.Sizes(tree.Top).Apparent
			}
			over := isOver(size, limit.n)
			anyOver = anyOver || (over != nil && *over)
			if asJSON {
				report.JSON(out, r, report.Choice{}, &report.Limit{Max: limit.n, Over: over})
				return
			}
			path := visible.Text(r.Path)
			found := report.Size(size)
			// Two that read the same and are not are told to the byte.
			if over != nil && *over && strings.TrimPrefix(found, "≥") == units.Show(limit.n) {
				found = report.Count(atLeast(size)) + " B"
			}
			switch {
			case over == nil:
				fmt.Fprintln(out, i18n.T("check.unknown", path, units.Show(atLeast(size)), limit.text))
			case *over:
				fmt.Fprintln(out, i18n.T("check.over", path, found, limit.text))
			default:
				fmt.Fprintln(out, i18n.T("check.within", path, found, limit.text))
			}
			// A person sees each folder as soon as it is ready.
			if s.outWidth > 0 {
				_ = out.Flush()
			}
		}, func(path string, err error) {
			if asJSON {
				report.JSONError(out, path, err)
			}
		})
		if err := flush(); err != nil {
			return err
		}
		// Over the limit is certain even if part was not read.
		if anyOver {
			return exitError(exitOver)
		}
		return err
	}
	return c
}

// isOver compares a size with the limit. It is nil when the part that was not read
// decides.
func isOver(size ledger.Bytes, limit int64) *bool {
	over := atLeast(size) > limit
	if high, ok := size.Max(); !over && (!ok || high > limit) {
		return nil
	}
	return &over
}

// atLeast is the least a size can be.
func atLeast(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}
