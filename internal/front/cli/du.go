package cli

import (
	"errors"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// duOptions are the options of duxt itself: those of du that change its output, and
// the formats du does not have.
type duOptions struct {
	scanOptions
	all, summarize, total, null bool
	apparent, inodes            bool
	depth                       depth
	threshold                   threshold
	// format writes a size. Every option that sets it replaces the one before,
	// as in du: -m -h is -h. blocks is true for the ones that count in blocks.
	format func(int64) string
	blocks bool

	json, csv, prom bool
}

// lineOptions are the options that ask for du's lines in a terminal, where duxt
// shows a table without them.
var lineOptions = []string{"all", "summarize", "max-depth", "total", "null", "human-readable", "si", "kilobytes", "megabytes", "bytes",
	"block-size", "apparent-size", "inodes", "threshold"}

// flags adds the options to the command.
func (o *duOptions) flags(c *cobra.Command) {
	f := c.Flags()
	// In the order they are declared here: by what they are for.
	f.SortFlags = false
	// -h is du's. Declared first, because cobra would take it for help.
	f.Bool("help", false, i18n.T("help.flag"))
	f.BoolP("version", "v", false, i18n.T("help.version-flag"))
	f.BoolVarP(&o.all, "all", "a", false, i18n.T("help.all"))
	f.BoolVarP(&o.summarize, "summarize", "s", false, i18n.T("help.summarize"))
	o.depth = depth{n: report.NoLimit}
	f.VarP(&o.depth, "max-depth", "d", i18n.T("help.depth"))
	f.BoolVarP(&o.total, "total", "c", false, i18n.T("help.total"))
	o.inBlocks(units.Block{Size: 1 << 10})
	option := func(name, short, usage string, do func()) {
		f.VarPF(action(do), name, short, usage).NoOptDefVal = "true"
	}
	option("human-readable", "h", i18n.T("help.human"), func() { o.format, o.blocks = report.Human(1024), false })
	option("si", "", i18n.T("help.si"), func() { o.format, o.blocks = report.Human(1000), false })
	option("kilobytes", "k", i18n.T("help.kilobytes"), func() { o.inBlocks(units.Block{Size: 1 << 10}) })
	option("megabytes", "m", i18n.T("help.megabytes"), func() { o.inBlocks(units.Block{Size: 1 << 20}) })
	option("bytes", "b", i18n.T("help.bytes"), func() {
		o.apparent = true
		o.inBlocks(units.Block{Size: 1})
	})
	f.VarP(&blockSize{o}, "block-size", "B", i18n.T("help.block"))
	f.BoolVar(&o.apparent, "apparent-size", false, i18n.T("help.apparent"))
	f.BoolVar(&o.inodes, "inodes", false, i18n.T("help.inodes"))
	f.VarP(&o.threshold, "threshold", "t", i18n.T("help.threshold"))
	f.BoolVarP(&o.null, "null", "0", false, i18n.T("help.null"))
	o.scanOptions.flags(f)
	o.ageFlag(f)
	o.tapeFlag(f)
	f.BoolVar(&o.json, "json", false, i18n.T("help.json-each"))
	f.BoolVar(&o.csv, "csv", false, i18n.T("help.csv"))
	f.BoolVar(&o.prom, "prom", false, i18n.T("help.prom"))
}

// inBlocks writes sizes as a number of blocks.
func (o *duOptions) inBlocks(b units.Block) { o.format, o.blocks = b.Format, true }

// check looks for options that contradict each other.
func (o *duOptions) check() error {
	formats := 0
	for _, set := range []bool{o.json, o.csv, o.prom} {
		if set {
			formats++
		}
	}
	switch {
	case formats > 1:
		return usage(i18n.T("usage.formats", "--json, --csv, --prom"))
	case o.summarize && o.all:
		return usage(i18n.T("usage.summarize-all"))
	case o.summarize && o.depth.text != "" && o.depth.n != 0:
		return usage(i18n.T("usage.summarize-d", o.depth.text))
	case formats > 0 && o.total:
		return usage(i18n.T("usage.total"))
	}
	return nil
}

// screenOptions are the options of duxt that the screen takes as well. -x is what the screen
// does anyway.
var screenOptions = []string{"one-file-system", "exclude", "exclude-from", "dereference-args", "jobs", "time-limit", "gentle", "no-gentle", "older-than", "tape", "no-tape"}

// forScreen reports whether the options given are all ones that the screen takes. Any other
// is for lines.
func forScreen(f *pflag.FlagSet) bool {
	screen := true
	f.Visit(func(f *pflag.Flag) { screen = screen && slices.Contains(screenOptions, f.Name) })
	return screen
}

// which is the size that the lines show.
func (o *duOptions) which(s tree.Sizes) ledger.Bytes {
	switch {
	case o.inodes:
		return s.Inodes
	case o.apparent:
		return s.Apparent
	}
	return s.Disk
}

// run measures the folders given and writes them.
func (o *duOptions) run(c *cobra.Command, args []string, s streams) error {
	// duxt alone in a terminal is the screen, also with the options it takes.
	if len(args) == 0 && s.draws() && forScreen(c.Flags()) {
		if err := o.prepare(); err != nil {
			return err
		}
		return browse(c, s, ".", o.scanOptions, screenFlags{})
	}
	paths, err := given(args)
	if err := errors.Join(err, o.check()); err != nil {
		return err
	}
	if err := o.prepare(); err != nil {
		return err
	}
	choice := report.Choice{Depth: o.depth.n}
	switch {
	case o.summarize:
		choice.Depth = 0
	// A metric for every folder of a disk would swamp the server that reads
	// them.
	case o.prom && !c.Flags().Changed("max-depth"):
		choice.Depth = 0
	}
	if o.threshold.set {
		choice.Show = func(s tree.Sizes) bool { return o.threshold.shows(o.which(s)) }
	}
	if o.all {
		o.FilesTo = choice.Depth
	}
	if o.inodes && o.blocks {
		// A number of files has no blocks.
		o.inBlocks(units.Block{Size: 1})
	}
	lines := s.outWidth == 0
	for _, name := range lineOptions {
		lines = lines || c.Flags().Changed(name)
	}
	// The table is duxt's own. The formats for programs are measured as it is.
	if o.own = !lines || o.json || o.csv || o.prom; o.own {
		if err := o.leftOut(paths); err != nil {
			return err
		}
	}

	// The time limit holds from here, also for what is asked of the folders before they are read.
	ctx, cancel := o.timed(c.Context())
	defer cancel()
	out, flush := buffered(s)
	var add func(*scan.Result)
	failed := func(string, error) {}
	end := func() {}
	switch {
	case o.json:
		add = func(r *scan.Result) { report.JSON(out, r, choice, nil) }
		failed = func(path string, err error) { report.JSONError(out, path, err) }
	case o.csv:
		w := report.NewCSV(out, slices.ContainsFunc(paths, func(path string) bool { return o.tapeFor(ctx, path) }))
		add = func(r *scan.Result) { w.Add(r, choice) }
	case o.prom:
		var results []*scan.Result
		var missing []string
		add = func(r *scan.Result) { results = append(results, r) }
		failed = func(path string, _ error) { missing = append(missing, path) }
		end = func() { report.Prometheus(out, results, missing, choice) }
	case lines:
		w := report.Lines{W: out, Which: o.which, Format: o.format, Null: o.null, Terminal: s.outWidth > 0}
		add = func(r *scan.Result) { w.Add(r, choice) }
		if o.total {
			o.Others = o.others(ctx, paths)
			var results []*scan.Result
			add = func(r *scan.Result) {
				w.Add(r, choice)
				results = append(results, r)
			}
			end = func() { w.Total(scan.Total(results)) }
		}
	default:
		w := report.Table{W: out, Width: s.outWidth, Rows: s.rows(6)}
		// The files right in the folder are lines of the table: as many as it
		// shows, the largest of them.
		o.FilesTo, o.FilesMost, o.Files = 1, w.Rows+2, true
		o.Rank = func(e tree.Entry) int64 { return max(e.Disk, 0) + 1 }
		first := true
		add = func(r *scan.Result) {
			if !first {
				io.WriteString(out, "\n")
			}
			first = false
			w.Add(r)
		}
	}
	err = o.each(ctx, paths, s, func(r *scan.Result) {
		add(r)
		// A person sees each folder as soon as it is ready. An error shows up
		// again at the end.
		if s.outWidth > 0 {
			_ = out.Flush()
		}
	}, failed)
	end()
	// A failed write matters more than what was missing from the scan.
	if err := flush(); err != nil {
		return err
	}
	return err
}

// action is an option without a value that does something each time it is given.
type action func()

func (a action) Set(s string) error {
	if s != "true" {
		return errors.New(i18n.T("usage.no-value"))
	}
	a()
	return nil
}

func (a action) String() string { return "" }

// Type makes the help show it like any other option without a value.
func (a action) Type() string { return "bool" }

// depth is the value of -d, and how it was given: one that is too large for a number here
// is told as it was typed.
type depth struct {
	n    int
	text string
}

func (d *depth) Set(s string) error {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 64)
	if err != nil {
		return errors.New(i18n.T("usage.depth"))
	}
	// As du: a depth that no folder has is all of them.
	*d = depth{n: int(min(n, math.MaxInt32)), text: s}
	return nil
}

func (d *depth) String() string { return "" }
func (d *depth) Type() string   { return "depth" }

// blockSize is the value of -B.
type blockSize struct{ o *duOptions }

func (b *blockSize) Set(s string) error {
	// du takes these two by their names as well.
	switch s {
	case "human-readable":
		b.o.format, b.o.blocks = report.Human(1024), false
		return nil
	case "si":
		b.o.format, b.o.blocks = report.Human(1000), false
		return nil
	}
	block, err := units.ParseBlock(s)
	if err != nil {
		return wrongSize(err)
	}
	b.o.inBlocks(block)
	return nil
}

func (b *blockSize) String() string { return "" }
func (b *blockSize) Type() string   { return "size" }

// threshold is the value of -t.
type threshold struct {
	size   int64
	atMost bool
	set    bool
}

func (t *threshold) Set(s string) error {
	s, t.atMost = strings.CutPrefix(s, "-")
	n, err := units.Parse(s)
	if err != nil {
		return wrongSize(err)
	}
	// du refuses -0 as well: nothing is below it.
	if n == 0 && t.atMost {
		return errors.New(i18n.T("usage.minus-zero"))
	}
	t.size, t.set = n, true
	return nil
}

func (t *threshold) String() string { return "" }
func (t *threshold) Type() string   { return "size" }

// shows reports whether a folder of this size is shown.
func (t *threshold) shows(b ledger.Bytes) bool {
	n, _ := b.Min()
	if t.atMost {
		return n <= t.size
	}
	return n >= t.size
}
