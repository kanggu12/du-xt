package scan

import (
	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Total adds several folders up. What two of them share counts once: a file with
// links in both, a folder that is inside another one, and a folder given twice.
// The results have to come from scans that had Options.Others set.
//
// Freed is not added up and stays 0.
func Total(results []*Result) tree.Sizes {
	// holds says of two results whether the first has the second inside.
	type pair struct{ outer, inner tree.File }
	holds := map[pair]bool{}
	for _, r := range results {
		for _, f := range r.Met {
			holds[pair{r.File, f}] = true
		}
	}
	// inside reports whether a result is left out for one that has it. Through a
	// mount, two folders can have each other. The first given stands for both.
	inside := func(i int) bool {
		for j, r := range results {
			if holds[pair{r.File, results[i].File}] && (j < i || !holds[pair{results[i].File, r.File}]) {
				return true
			}
		}
		return false
	}
	var sum tree.Sizes
	counted := map[tree.File]bool{}
	for i, r := range results {
		if inside(i) || counted[r.File] {
			continue
		}
		counted[r.File] = true
		s := r.Tree.Sizes(tree.Top)
		sum.Disk = sum.Disk.Plus(s.Disk)
		sum.Apparent = sum.Apparent.Plus(s.Apparent)
		sum.Inodes = sum.Inodes.Plus(s.Inodes)
		for _, l := range r.Tree.Linked() {
			// A file given on its own is its own top, which is counted above.
			if l.File == r.File {
				continue
			}
			if counted[l.File] {
				sum.Disk = sum.Disk.Minus(ledger.Exactly(l.Disk))
				sum.Apparent = sum.Apparent.Minus(ledger.Exactly(l.Length))
				sum.Inodes = sum.Inodes.Minus(ledger.Exactly(1))
			}
			counted[l.File] = true
		}
	}
	return sum
}
