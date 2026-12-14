package report

import (
	"io"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
)

// Lines writes folders as du does: the size, a tab and the path.
type Lines struct {
	W io.Writer
	// Which picks the size to write.
	Which func(tree.Sizes) ledger.Bytes
	// Format writes a size.
	Format func(int64) string
	// Null ends each line with a zero byte, for paths with line breaks.
	Null bool
	// Terminal writes control characters in paths out. A program that reads the
	// lines needs the path as it is.
	Terminal bool
}

// Add writes one folder given and what is in it.
func (l Lines) Add(r *scan.Result, c Choice) {
	c.each(r.Tree, true, func(f row) { l.line(f.sizes, scan.Join(r.Path, f.path)) })
}

// Total writes the sum of all folders given.
func (l Lines) Total(s tree.Sizes) { l.line(s, "total") }

// line writes one line. A size that is not exact is the least it can be, as with
// du, and the exit code and stderr say so.
func (l Lines) line(s tree.Sizes, path string) {
	if l.Terminal && !l.Null {
		path = visible.Text(path)
	}
	end := "\n"
	if l.Null {
		end = "\x00"
	}
	io.WriteString(l.W, l.Format(least(l.Which(s)))+"\t"+path+end)
}

// Human writes sizes as du -h (base 1024) and du --si (base 1000) do.
func Human(base int64) func(int64) string {
	return func(n int64) string { return units.Human(n, base) }
}
