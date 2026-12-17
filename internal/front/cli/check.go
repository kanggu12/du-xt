package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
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
	var minTape percentValue
	c := &cobra.Command{
		Use:     "check --max=SIZE | --min-tape=PERCENT [folder ...]",
		Short:   i18n.T("help.check.short"),
		Long:    i18n.T("help.check.long"),
		Example: i18n.T("help.check.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var(&limit, "max", i18n.T("help.check.max"))
	f.BoolVar(&apparent, "apparent-size", false, i18n.T("help.check.apparent"))
	f.Var(&minTape, "min-tape", i18n.T("help.check.min-tape"))
	o.ownFlags(f)
	o.ageFlag(f)
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json-each"))
	c.RunE = func(c *cobra.Command, args []string) error {
		if !limit.set && !minTape.set {
			return usage(i18n.T("usage.max"))
		}
		// The share on tape only is told of every folder it is asked for.
		if minTape.set {
			o.tape = choice{on: true, set: true}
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
			sizes := r.Tree.Sizes(tree.Top)
			size := sizes.Disk
			if apparent {
				size = sizes.Apparent
			}
			l := report.Limit{Max: -1, MinTape: -1}
			if limit.set {
				l.Max, l.Over = limit.n, isOver(size, limit.n)
				anyOver = anyOver || (l.Over != nil && *l.Over)
			}
			if minTape.set {
				l.MinTape, l.Below = minTape.n, isBelow(sizes, minTape.n)
				anyOver = anyOver || (l.Below != nil && *l.Below)
			}
			if asJSON {
				report.JSON(out, r, report.Choice{}, &l)
				return
			}
			path := visible.Text(r.Path)
			if minTape.set {
				tapeLine(out, path, sizes, l.Below, minTape.text, minTape.n)
			}
			if limit.set {
				limitLine(out, path, size, l.Over, limit)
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

// limitLine tells a person how a folder compares with the limit of --max.
func limitLine(w io.Writer, path string, size ledger.Bytes, over *bool, limit sizeValue) {
	found := report.Size(size)
	// Two that read the same and are not are told to the byte.
	if over != nil && *over && strings.TrimPrefix(found, "≥") == units.Show(limit.n) {
		found = report.Count(atLeast(size)) + " B"
	}
	switch {
	case over == nil:
		fmt.Fprintln(w, i18n.T("check.unknown", path, units.Show(atLeast(size)), limit.text))
	case *over:
		fmt.Fprintln(w, i18n.T("check.over", path, found, limit.text))
	default:
		fmt.Fprintln(w, i18n.T("check.within", path, found, limit.text))
	}
}

// isBelow compares the share of the length that is on tape only with a percent. It is nil
// when the part that was not read decides: that part can be on the disk or on tape.
func isBelow(s tree.Sizes, percent float64) *bool {
	_, exact := s.Apparent.Exact()
	if _, exactDisk := s.Disk.Exact(); !exact || !exactDisk {
		return nil
	}
	below := tapeShare(s) < percent
	return &below
}

// tapeShare is the share of the length that is on tape only, in percent. A folder of no
// length has nothing that is not on tape.
func tapeShare(s tree.Sizes) float64 {
	length := atLeast(s.Apparent)
	if length <= 0 {
		return 100
	}
	return float64(atLeast(report.Tape(s))) * 100 / float64(length)
}

// tapeLine tells a person how much of a folder is on tape only.
func tapeLine(w io.Writer, path string, s tree.Sizes, below *bool, asked string, least float64) {
	share := shareText(tapeShare(s), least) + "%"
	switch {
	case below == nil:
		fmt.Fprintln(w, i18n.T("check.tape-unknown", path, asked))
	// Nothing of it is on the disk only, which a share of nothing does not say well.
	case atLeast(s.Apparent) <= 0:
		fmt.Fprintln(w, i18n.T("check.tape-empty", path))
	case *below:
		fmt.Fprintln(w, i18n.T("check.tape-below", path, share, report.Size(report.Tape(s)), asked))
	default:
		fmt.Fprintln(w, i18n.T("check.tape-within", path, share, report.Size(report.Tape(s)), asked))
	}
}

// shareText writes a share in whole percent, or with as many decimals as it takes not to
// read as the other side of the least, nor as none or all where it is neither: 79.7 below
// 80 is not 80, and 99.97 is not 100.
func shareText(share, least float64) string {
	for decimals := range 7 {
		text := strconv.FormatFloat(share, 'f', decimals, 64)
		shown, _ := strconv.ParseFloat(text, 64)
		if (shown < least) == (share < least) && (shown == 0) == (share == 0) && (shown == 100) == (share == 100) {
			return text
		}
	}
	// All the digits there are, which read as the number itself.
	return strconv.FormatFloat(share, 'f', -1, 64)
}

// percentValue is a share in percent, like 80 or 80%. text is how it was written, with
// the sign.
type percentValue struct {
	n    float64
	text string
	set  bool
}

func (v *percentValue) Set(s string) error {
	n, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	// Written so that NaN is outside as well.
	if err != nil || !(n >= 0 && n <= 100) {
		return errors.New(i18n.T("usage.percent"))
	}
	v.n, v.text, v.set = n, strings.TrimSuffix(s, "%")+"%", true
	return nil
}

func (v *percentValue) String() string { return "" }
func (v *percentValue) Type() string   { return "percent" }

// atLeast is the least a size can be.
func atLeast(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}
