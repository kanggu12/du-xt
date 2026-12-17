package ledger

import (
	"math"
	"math/big"
	"slices"
	"testing"
)

// show writes a range for a failure message, with open ends as such.
func show(b Bytes) string {
	end := func(n int64, ok bool) string {
		if !ok {
			return "open"
		}
		return big.NewInt(n).String()
	}
	return "[" + end(b.Min()) + " .. " + end(b.Max()) + "] (" + b.why.String() + ")"
}

func TestMakingARange(t *testing.T) {
	cases := []struct {
		name string
		got  Bytes
		want Bytes
	}{
		{"exact", Exactly(7), Bytes{min: 7, max: 7}},
		{"at least", AtLeast(7, Unreadable), Bytes{min: 7, max: noCeiling, why: Unreadable}},
		{"between", Between(0, 9, Rewritten), Bytes{min: 0, max: 9, why: Rewritten}},
		// Worked out from two file times, the ends can come the wrong way round.
		{"ends in the wrong order", Between(9, 0, Rewritten), Bytes{min: 0, max: 9, why: Rewritten}},
		// An appended file without blocks grew by exactly nothing.
		{"a range of one value is exact", Between(4, 4, Rewritten), Bytes{min: 4, max: 4}},
		{"nothing known", Between(noFloor, noCeiling, Unwatched), Bytes{min: noFloor, max: noCeiling, why: Unwatched}},
		// A damaged filesystem can report sizes like these.
		{"past any disk", Exactly(math.MaxInt64), Bytes{min: limit, max: noCeiling, why: TooLarge}},
		{"past any disk, down", Exactly(math.MinInt64), Bytes{min: noFloor, max: -limit, why: TooLarge}},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, show(c.got), show(c.want))
		}
	}
}

func TestARangeNeedsAReason(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("a range without a reason was made")
		}
	}()
	Between(0, 1, 0)
}

func TestAddingKeepsWhatIsUncertain(t *testing.T) {
	cases := []struct {
		name string
		got  Bytes
		want Bytes
	}{
		{"exact and exact", Exactly(3).Plus(Exactly(4)), Exactly(7)},
		// One folder that did not open leaves the whole total open above.
		{"a folder that did not open", Exactly(3).Plus(AtLeast(4, Unreadable)), AtLeast(7, Unreadable)},
		{"reasons add up", Between(0, 5, Rewritten).Plus(AtLeast(0, Interrupted)), AtLeast(0, Rewritten|Interrupted)},
		{"taking away an exact size", Exactly(9).Minus(Exactly(4)), Exactly(5)},
		// Taking away "0 to 5" leaves "4 to 9": the ends change places.
		{"taking away a range", Exactly(9).Minus(Between(0, 5, Rewritten)), Between(4, 9, Rewritten)},
		// "At least 4" taken away leaves "at most 5", open below.
		{"taking away an open range", Exactly(9).Minus(AtLeast(4, Unreadable)), Bytes{min: noFloor, max: 5, why: Unreadable}},
		// Sums past the limit open up on that side, instead of wrapping to a
		// negative size, and are at least the limit.
		{"too large a sum", Exactly(limit).Plus(Exactly(1)), Bytes{min: limit, max: noCeiling, why: TooLarge}},
		{"too large downwards", Exactly(-limit).Minus(Exactly(1)), Bytes{min: noFloor, max: -limit, why: TooLarge}},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, show(c.got), show(c.want))
		}
	}
}

func TestARangeIsRaisedToAFloor(t *testing.T) {
	for _, c := range []struct{ b, want Bytes }{
		{Exactly(5), Exactly(5)},
		{Exactly(-5), Exactly(0)},
		{Between(-5, 7, Unread), Between(0, 7, Unread)},
		{Between(-9, -2, Unread), Exactly(0)},
		{AtLeast(3, Unread), AtLeast(3, Unread)},
		{AtLeast(3, Unread).Minus(AtLeast(9, Unread)), AtLeast(0, Unread)},
	} {
		if got := c.b.NotBelow(0); got != c.want {
			t.Errorf("%+v: %+v, want %+v", c.b, got, c.want)
		}
	}
}

func TestReasonsHaveFixedNames(t *testing.T) {
	// Every reason has a word: one added without it would print as an empty
	// string in the JSON output.
	for bit := Reason(1); bit < reasonEnd; bit <<= 1 {
		if reasonNames[bit] == "" {
			t.Errorf("reason %#x has no name", uint16(bit))
		}
	}
	if len(reasonNames) != len((reasonEnd - 1).Names()) {
		t.Errorf("%d names for %d reasons", len(reasonNames), len((reasonEnd - 1).Names()))
	}
	// Saved scans have the numbers.
	for r, want := range map[Reason]uint16{Unreadable: 1, Interrupted: 2, Rewritten: 4, TooLarge: 32, Undated: 64, Impossible: 128} {
		if uint16(r) != want {
			t.Errorf("%v is %d, want %d", r, uint16(r), want)
		}
	}
	// The order does not depend on how the reasons came together.
	want := []string{"unreadable", "rewritten"}
	if got := (Rewritten | Unreadable).Names(); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := Reason(0).String(); got != "" {
		t.Errorf("no reason prints %q", got)
	}
}

// FuzzSumsContainTheTrueValue takes a value from each of two ranges and checks
// that their sum and difference lie inside the results. The expected values are
// computed with big integers, which cannot overflow.
func FuzzSumsContainTheTrueValue(f *testing.F) {
	f.Add(int64(0), uint64(0), uint64(0), int64(0), uint64(0), uint64(0))
	f.Add(int64(5), uint64(10), uint64(3), int64(-7), uint64(1), uint64(1))
	f.Add(int64(limit), uint64(0), uint64(0), int64(limit), uint64(9), uint64(9))
	f.Add(int64(math.MinInt64), uint64(math.MaxUint64), uint64(1), int64(1), uint64(0), uint64(0))
	f.Fuzz(func(t *testing.T, low1 int64, width1, at1 uint64, low2 int64, width2, at2 uint64) {
		a, x := hidden(low1, width1, at1)
		b, y := hidden(low2, width2, at2)
		for _, c := range []struct {
			op    string
			got   Bytes
			truth *big.Int
		}{
			{"plus", a.Plus(b), new(big.Int).Add(x, y)},
			{"minus", a.Minus(b), new(big.Int).Sub(x, y)},
		} {
			if !holds(c.got, c.truth) {
				t.Errorf("%s %s %s = %s leaves out %s", show(a), c.op, show(b), show(c.got), c.truth)
			}
			// Exact results have no reason, and ranges have one.
			if _, exact := c.got.Exact(); exact != (c.got.Why() == 0) {
				t.Errorf("%s %s %s = %s: the reason and the range disagree", show(a), c.op, show(b), show(c.got))
			}
		}
	})
}

// hidden makes a range and a true value inside it: the range starts at low
// and is width wide, and the value lies at that far into it.
func hidden(low int64, width, at uint64) (Bytes, *big.Int) {
	if width == 0 {
		return Exactly(low), big.NewInt(low)
	}
	high := new(big.Int).Add(big.NewInt(low), new(big.Int).SetUint64(width))
	b := AtLeast(low, Unreadable)
	if high.IsInt64() {
		b = Between(low, high.Int64(), Rewritten)
	}
	// at wraps to stay within the range.
	if width != math.MaxUint64 {
		at %= width + 1
	}
	return b, new(big.Int).Add(big.NewInt(low), new(big.Int).SetUint64(at))
}

// holds is Contains for a value that may not fit an int64. One that does not
// fit is inside only when that end is open.
func holds(b Bytes, truth *big.Int) bool {
	low, hasLow := b.Min()
	high, hasHigh := b.Max()
	return (!hasLow || truth.Cmp(big.NewInt(low)) >= 0) && (!hasHigh || truth.Cmp(big.NewInt(high)) <= 0)
}
