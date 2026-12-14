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
	inside := map[tree.File]bool{}
	for _, r := range results {
		for _, f := range r.Met {
			inside[f] = true
		}
	}
	var sum tree.Sizes
	counted := map[tree.File]bool{}
	for _, r := range results {
		if inside[r.File] || counted[r.File] {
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
