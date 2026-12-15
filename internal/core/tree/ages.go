package tree

import "github.com/kanggu12/du-xt/internal/core/ledger"

// MaxSince is the most moments a tree takes. A period fits in a byte, and
// every folder with something new holds two numbers for each.
const MaxSince = 16

// age is where one file or folder falls among the moments of Options.Since.
// A period is counted from 1, after the first moment; 0 is before all of them.
type age struct {
	// born is the period it was made in, and touched the one it was made or
	// last written in, whichever is later. undated is touched for a file
	// whose birth the filesystem does not record, and 0 for others.
	born, touched, undated uint8
	// disk is its space. It is below zero where a file with several links is
	// taken away again.
	disk int64
}

// period is how many of the moments are at or before t.
func period(since []int64, t int64) uint8 {
	n := 0
	// There are few moments, and most files are older than all of them.
	for n < len(since) && since[n] <= t {
		n++
	}
	return uint8(n)
}

// age places an entry among the moments.
func (c *Contents) age(e Entry, disk int64) age {
	if len(c.since) == 0 {
		return age{}
	}
	a := age{touched: period(c.since, max(e.Born, e.Written)), disk: disk}
	// Without a birth time, a file written lately may be new or old.
	if e.Born == 0 {
		a.undated = a.touched
	} else {
		a.born = period(c.since, e.Born)
	}
	return a
}

// newer is the later of two ages of one file, which can change between two of
// its names being read.
func (a age) newer(b age) age {
	return age{max(a.born, b.born), max(a.touched, b.touched), max(a.undated, b.undated), max(a.disk, b.disk)}
}

// negated takes the space away instead of adding it.
func (a age) negated() age {
	a.disk = -a.disk
	return a
}

// counts are the ages of the files a reader adds up without keeping them.
type counts struct {
	// values are, for each period, the space made in it, and after those the
	// space made or written in it. nil until a file is newer than a moment.
	values  []int64
	used    bool
	undated uint8
	over    bool
}

// add counts one file. k is the number of moments.
func (c *counts) add(a age, k int) {
	// Older than every moment: nothing to count.
	if a.touched == 0 {
		return
	}
	if c.values == nil {
		c.values = make([]int64, 2*k)
	}
	c.used = true
	c.over = !addAge(c.values, a, k) || c.over
	c.undated = max(c.undated, a.undated)
}

// reset empties the counts and keeps their memory.
func (c *counts) reset() {
	if c.used {
		clear(c.values)
	}
	c.used, c.undated, c.over = false, 0, false
}

// addAge adds one age to the values of a folder. It returns false when a sum did
// not fit.
func addAge(values []int64, a age, k int) bool {
	fits := true
	if a.born > 0 {
		fits = plus(&values[a.born-1], a.disk)
	}
	return plus(&values[k+int(a.touched)-1], a.disk) && fits
}

// ages hold the counts of the folders that have anything newer than a moment.
// Most folders have nothing, and take no room here. Nearly all of the others
// have files of one period only, on a disk of unpacked layers 99.9% of them:
// those keep a pair, the space made and the space made or written in it.
type ages struct {
	// width is the number of values for each folder that has several periods.
	width int
	pages [][]int64
	n     int
	// pairs are the folders of one period, two values each.
	pairs [][]int64
	pairN int
}

// agesPerPage is how many folders a page of ages holds, and pairsPerPage how
// many a page of pairs does.
const (
	agesPerPage  = 256
	pairsPerPage = 1024
)

// get returns the values at a place counted from 1.
func (a *ages) get(at uint32) []int64 {
	i := int(at - 1)
	page := a.pages[i/agesPerPage]
	from := i % agesPerPage * a.width
	return page[from : from+a.width : from+a.width]
}

// pair returns the made and touched values at a place counted from 1.
func (a *ages) pair(at uint32) []int64 {
	i := int(at - 1)
	page := a.pairs[i/pairsPerPage]
	from := i % pairsPerPage * 2
	return page[from : from+2 : from+2]
}

// newPair makes room for a folder of one period.
func (a *ages) newPair(s *spare) uint32 {
	if a.pairN%pairsPerPage == 0 {
		a.pairs = append(a.pairs, takeAges(s, 2*pairsPerPage))
	}
	a.pairN++
	return uint32(a.pairN)
}

// newWide makes room for a folder of several periods.
func (a *ages) newWide() uint32 {
	if a.n%agesPerPage == 0 {
		a.pages = append(a.pages, make([]int64, agesPerPage*a.width))
	}
	a.n++
	return uint32(a.n)
}

// wide returns the values of a node in all periods, and moves a pair there.
func (t *Tree) wide(n *node) []int64 {
	switch {
	case n.ages == 0:
		n.ages = t.ages.newWide()
	case n.period != 0:
		old, p := t.ages.pair(n.ages), int(n.period)
		made, touched := old[0], old[1]
		n.ages, n.period = t.ages.newWide(), 0
		values := t.ages.get(n.ages)
		values[p-1], values[len(t.since)+p-1] = made, touched
		return values
	}
	return t.ages.get(n.ages)
}

// addPair adds the space made and touched in one period to a node.
func (t *Tree) addPair(n *node, period uint8, made, touched int64) bool {
	if n.ages == 0 {
		n.ages, n.period = t.ages.newPair(t.spare), period
	}
	if n.period == period {
		pair := t.ages.pair(n.ages)
		fits := plus(&pair[0], made)
		return plus(&pair[1], touched) && fits
	}
	values := t.wide(n)
	fits := plus(&values[period-1], made)
	return plus(&values[len(t.since)+int(period)-1], touched) && fits
}

// age adds one file or folder to the ages of a node.
func (t *Tree) age(id ID, a age) {
	if a.touched == 0 {
		return
	}
	n := t.at(id)
	fits := false
	switch a.born {
	case 0:
		fits = t.addPair(n, a.touched, 0, a.disk)
	case a.touched:
		fits = t.addPair(n, a.touched, a.disk, a.disk)
	default:
		// Made in one period and written in a later one.
		fits = addAge(t.wide(n), a, len(t.since))
	}
	if !fits {
		n.over |= overAges
	}
	n.undated = max(n.undated, a.undated)
}

// addAges adds what a reader counted in a folder.
func (t *Tree) addAges(id ID, c *counts) {
	if !c.used {
		return
	}
	n := t.at(id)
	if t.addValues(n, c.values) || c.over {
		n.over |= overAges
	}
	n.undated = max(n.undated, c.undated)
}

// addValues adds the values of all periods to a node. It returns true when a
// sum did not fit.
func (t *Tree) addValues(n *node, values []int64) (over bool) {
	k := len(t.since)
	one := 0
	for j := range k {
		if values[j] != 0 || values[k+j] != 0 {
			if one != 0 {
				// Several periods.
				return sum(t.wide(n), values)
			}
			one = j + 1
		}
	}
	if one == 0 {
		return false
	}
	return !t.addPair(n, uint8(one), values[one-1], values[k+one-1])
}

// addUp adds the ages of a node to those of its parent.
func (t *Tree) addUp(n, p *node) {
	if n.ages != 0 {
		over := false
		if n.period != 0 {
			pair := t.ages.pair(n.ages)
			over = !t.addPair(p, n.period, pair[0], pair[1])
		} else {
			over = sum(t.wide(p), t.ages.get(n.ages))
		}
		if over {
			p.over |= overAges
		}
	}
	p.undated = max(p.undated, n.undated)
}

// subtract takes the ages of a node from values.
func (t *Tree) subtract(values []int64, n *node) {
	switch {
	case n.ages == 0:
	case n.period != 0:
		pair, p := t.ages.pair(n.ages), int(n.period)
		values[p-1] -= pair[0]
		values[len(t.since)+p-1] -= pair[1]
	default:
		for j, v := range t.ages.get(n.ages) {
			values[j] -= v
		}
	}
}

// sum adds b to a, value by value. It returns true when a sum did not fit.
func sum(a, b []int64) (over bool) {
	for i, v := range b {
		over = !plus(&a[i], v) || over
	}
	return over
}

// Since are the moments the tree was made with.
func (t *Tree) Since() []int64 { return t.since }

// Growth is how much of a folder is newer than a moment.
type Growth struct {
	// New is the space of what was made after it.
	New ledger.Bytes
	// Written is the space of older files that were written after it. Each of
	// them grew by anything from nothing to its whole size.
	Written ledger.Bytes
	// Undated is set when the filesystem did not say when some of the written
	// files were made. They may be new.
	Undated bool
}

// Grew tells how much of a folder is newer than Options.Since[i]. Call it after
// Finish.
func (t *Tree) Grew(id ID, i int) Growth {
	n := t.at(id)
	var made, touched int64
	fits := true
	switch {
	case n.ages == 0:
	case n.period != 0:
		// A pair is newer than the moment when its period is.
		if int(n.period) > i {
			pair := t.ages.pair(n.ages)
			made, touched = pair[0], pair[1]
		}
	default:
		values, k := t.ages.get(n.ages), len(t.since)
		for j := i; j < k; j++ {
			fits = plus(&made, values[j]) && plus(&touched, values[k+j]) && fits
		}
	}
	size := func(v int64) ledger.Bytes {
		switch {
		case !fits || n.over&overAges != 0:
			return ledger.AtLeast(0, n.why|ledger.TooLarge)
		case n.why != 0:
			return ledger.AtLeast(v, n.why)
		}
		return ledger.Exactly(v)
	}
	return Growth{New: size(made), Written: size(touched - made), Undated: int(n.undated) > i}
}

// Range is how much the folder grew: at least New, and at most New and Written
// together. What was deleted is not in it: no file is left to show it.
func (g Growth) Range() ledger.Bytes {
	low, _ := g.New.Min()
	sum := g.New.Plus(g.Written)
	why := sum.Why()
	if w, _ := g.Written.Max(); w != 0 {
		why |= ledger.Rewritten
	}
	if g.Undated {
		why |= ledger.Undated
	}
	high, ok := sum.Max()
	if !ok {
		return ledger.AtLeast(low, why)
	}
	if why == 0 {
		return ledger.Exactly(low)
	}
	return ledger.Between(low, high, why)
}

// FilesGrew is Grew for the files directly in a folder, as Files tells them
// apart: what grew in it less what grew in its subfolders. The folder's
// files whose birth is not known are not told apart from its subfolders',
// so Undated is that of the whole folder.
func (t *Tree) FilesGrew(id ID, i int) Growth {
	n := t.at(id)
	k := len(t.since)
	// values are the folder's ages less those of each subfolder.
	values := make([]int64, 2*k)
	over := n.over & overAges
	// The folder's ages with the sign changed, then each subfolder's taken
	// away, then the sign changed back.
	t.subtract(values, n)
	for j := range values {
		values[j] = -values[j]
	}
	for c := range ID(n.count) {
		kid := t.at(n.first + c)
		over |= kid.over & overAges
		t.subtract(values, kid)
	}
	if m := t.meets[id]; m != nil {
		over |= m.over & overAges
		for j, v := range m.ages {
			values[j] += v
		}
	}
	var made, touched int64
	for j := i; j < k; j++ {
		made += values[j]
		touched += values[k+j]
	}
	size := func(v int64) ledger.Bytes {
		switch {
		case over != 0:
			return ledger.AtLeast(0, ledger.Reason(n.own)|ledger.TooLarge)
		case n.own != 0:
			return ledger.AtLeast(max(v, 0), ledger.Reason(n.own))
		}
		return ledger.Exactly(v)
	}
	return Growth{New: size(made), Written: size(touched - made), Undated: int(n.undated) > i}
}
