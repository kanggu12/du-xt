// Package ledger holds the sizes duxt reports and checks that they add up.
//
// Some sizes cannot be known exactly: a folder may not open, a scan may stop at
// its time limit, a log may have grown by an unknown part of its length. Such a
// size is a range with its reasons. Sums keep both, so the output can say "at
// least" where a single number would be wrong.
//
// The package does no I/O.
package ledger

import (
	"math"
	"strings"
)

// Reason says why a size is a range. Reasons are bits, so a sum keeps every
// reason of its parts. Saved scans have the bits, so each keeps its place: a new one
// goes at the end, and one that is not used any more stays.
type Reason uint16

const (
	// Unreadable: a folder or file could not be opened or measured.
	Unreadable Reason = 1 << iota
	// Interrupted: the scan stopped early, at a time limit or on request.
	Interrupted
	// Rewritten: an older file changed in the period asked about, so it grew
	// by anything from nothing to its whole size.
	Rewritten
	// Unflushed: data was written but has no place on the disk yet, where a
	// reader of the raw device cannot see it.
	Unflushed
	// Unwatched: part of the machine could not be observed, such as other
	// users' processes without root.
	Unwatched
	// TooLarge: a sum past what a number holds, as a few sparse files can be
	// long. It is left open instead of wrapping around to a wrong number.
	TooLarge
	// Undated: the filesystem does not record when a file was made. A file
	// written in the period asked about may be new as well.
	Undated
	// Impossible: a file says that it takes more space than any disk has, as a
	// damaged filesystem or a faulty driver can. The rest is counted without it.
	Impossible

	// reasonEnd is one past the last reason: the loops below stop at it.
	reasonEnd
)

// reasonNames are the words for the JSON output and the log. They are part of
// the output's format, so a name never changes once released.
var reasonNames = map[Reason]string{
	Unreadable:  "unreadable",
	Interrupted: "interrupted",
	Rewritten:   "rewritten",
	Unflushed:   "unflushed",
	Unwatched:   "unwatched",
	TooLarge:    "too-large",
	Undated:     "undated",
	Impossible:  "impossible",
}

// Unread are the reasons that mean a part was not read. For the others everything was,
// and a file did not say what it takes.
const Unread = Unreadable | Interrupted

// Names lists the reasons in r, always in the same order.
func (r Reason) Names() []string {
	var names []string
	// Walk the bits from the lowest: the order is the one declared above.
	for bit := Reason(1); bit < reasonEnd; bit <<= 1 {
		if r&bit != 0 {
			names = append(names, reasonNames[bit])
		}
	}
	return names
}

// String joins the names for messages: "unreadable, interrupted".
func (r Reason) String() string { return strings.Join(r.Names(), ", ") }

// The ends of an open range: "at least this much" has no highest value. They
// are ordinary int64 values, so a Bytes stays small enough to keep one for
// every folder.
const (
	noFloor   = math.MinInt64
	noCeiling = math.MaxInt64

	// limit is the largest size accepted, positive or negative. It keeps real
	// values apart from the two numbers that stand for open ends.
	limit = math.MaxInt64 - 1

	// Limit is the largest size that can be told. A sum of sizes that goes past
	// it is at least this much.
	Limit = limit
)

// Bytes is a size, or a change in size, as a range of bytes: the true value is
// never below Min or above Max. The zero value is exactly 0.
type Bytes struct {
	// min and max are the ends, both included. They are equal for an exact
	// value. Unexported, so only the functions below can make a range and
	// none is made without a reason.
	min, max int64
	// why is empty exactly when min equals max.
	why Reason
}

// Exactly is a measured size.
func Exactly(n int64) Bytes {
	switch {
	case n > limit:
		return Bytes{min: limit, max: noCeiling, why: TooLarge}
	case n < -limit:
		return Bytes{min: noFloor, max: -limit, why: TooLarge}
	}
	return Bytes{min: n, max: n}
}

// AtLeast is a size known only from below: what was counted when part of a
// folder could not be read.
func AtLeast(n int64, why Reason) Bytes { return Between(n, noCeiling, why) }

// Between is a size known to lie from low to high, both included. It panics
// without a reason: that is a bug in the caller, and the panic points at it
// before the range is added to others.
func Between(low, high int64, why Reason) Bytes {
	// Callers work the ends out from file times and sizes, in either order.
	if low > high {
		low, high = high, low
	}
	// A range of one value is exact, whatever made it: an appended file that
	// holds no blocks grew by exactly 0.
	if low == high {
		return Exactly(low)
	}
	if why == 0 {
		panic("ledger: a range with no reason")
	}
	return Bytes{min: low, max: high, why: why}
}

// Min is the lowest the size can be. ok is false when there is no lowest.
func (b Bytes) Min() (n int64, ok bool) { return b.min, b.min != noFloor }

// Max is the highest the size can be. ok is false when there is no highest.
func (b Bytes) Max() (n int64, ok bool) { return b.max, b.max != noCeiling }

// Exact returns the size when it is known exactly.
func (b Bytes) Exact() (n int64, ok bool) { return b.min, b.min == b.max }

// Why lists what keeps the size from being exact; 0 for an exact one.
func (b Bytes) Why() Reason { return b.why }

// Contains reports whether the true size could be n.
func (b Bytes) Contains(n int64) bool { return b.min <= n && n <= b.max }

// Plus adds two sizes. The ends add up separately and every reason is kept,
// so the true total is always inside the result.
func (b Bytes) Plus(c Bytes) Bytes {
	low, lowFits := addEnd(b.min, c.min, noFloor)
	high, highFits := addEnd(b.max, c.max, noCeiling)
	sum := Bytes{min: low, max: high, why: b.why | c.why}
	if !lowFits || !highFits {
		sum.why |= TooLarge
	}
	return sum
}

// Minus subtracts c from b. The lowest result takes away the most, so the ends
// of c change places.
func (b Bytes) Minus(c Bytes) Bytes { return b.Plus(c.negated()) }

// NotBelow is b with every value under n raised to n: a part that cannot be less than
// nothing, of a sum that can.
func (b Bytes) NotBelow(n int64) Bytes {
	if b.min >= n {
		return b
	}
	if b.max <= n {
		return Exactly(n)
	}
	b.min = n
	return b
}

// negated is -b: the ends change sign and places.
func (b Bytes) negated() Bytes { return Bytes{min: negEnd(b.max), max: negEnd(b.min), why: b.why} }

// addEnd adds two ends of a range. open is the value this end has when the
// range is open there: open plus anything stays open. For a sum past the limit
// fits is false. It opens an end on its own side: a highest value past the
// limit is none. The other end stays at the limit, which the sum is beyond.
func addEnd(a, b, open int64) (sum int64, fits bool) {
	if a == open || b == open {
		return open, true
	}
	// Both parts are within the limit, so these differences cannot overflow.
	switch {
	case b > 0 && a > limit-b:
		if open == noCeiling {
			return open, false
		}
		return limit, false
	case b < 0 && a < -limit-b:
		if open == noFloor {
			return open, false
		}
		return -limit, false
	}
	return a + b, true
}

// negEnd negates one end. An open floor becomes an open ceiling and back; the
// limit keeps every other value clear of both.
func negEnd(n int64) int64 {
	switch n {
	case noFloor:
		return noCeiling
	case noCeiling:
		return noFloor
	}
	return -n
}
