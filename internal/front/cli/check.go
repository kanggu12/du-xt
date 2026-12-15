package cli

import (
	"fmt"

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
		Use:   "check --max=SIZE [folder ...]",
		Short: "Compare folders with a limit, for scripts",
		Long: `Compare folders with a limit, for scripts.

The exit code is 0 when every folder is within the limit, 3 when one is over it,
and 1 when part of a folder could not be read and the rest is within the limit.`,
		Example: "  duxt check --max=500G /data || mail -s 'disk' admin < /dev/null",
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&limit, "max", "the limit, like 500G or 1.5T")
	f.BoolVar(&apparent, "apparent-size", false, "compare the length of the files, not the space on disk")
	o.ownFlags(f)
	f.BoolVar(&asJSON, "json", false, "write JSON, one object for each folder given")
	c.RunE = func(c *cobra.Command, args []string) error {
		if !limit.set {
			return usagef("check needs a limit: --max=SIZE")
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
			switch {
			case over == nil:
				fmt.Fprintln(out, i18n.T("check.unknown", path, units.Show(atLeast(size)), units.Show(limit.n)))
			case *over:
				fmt.Fprintln(out, i18n.T("check.over", path, report.Size(size), units.Show(limit.n)))
			default:
				fmt.Fprintln(out, i18n.T("check.within", path, report.Size(size), units.Show(limit.n)))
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

// sizeValue is an option that takes a size.
type sizeValue struct {
	n   int64
	set bool
}

func (v *sizeValue) Set(s string) (err error) {
	v.n, err = units.Parse(s)
	v.set = err == nil
	return err
}

func (v *sizeValue) String() string { return "" }
func (v *sizeValue) Type() string   { return "size" }
