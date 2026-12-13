package ledger

import "testing"

func TestAnAccountShowsItsGap(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		name  string
		a     Account
		gap   Bytes
		slack int64
		ok    bool
	}{
		{
			"every byte found",
			Account{900 * mb, []Line{{Visible, Exactly(300 * mb)}, {UnderMounts, Exactly(200 * mb)}, {DeletedOpen, Exactly(400 * mb)}}},
			Exactly(0), 0, true,
		},
		// A walk alone misses what no path leads to, and says how much.
		{
			"deleted files not looked for",
			Account{900 * mb, []Line{{Visible, Exactly(500 * mb)}}},
			Exactly(400 * mb), mb, false,
		},
		// Counting a file twice shows as a gap below zero.
		{
			"counted twice",
			Account{500 * mb, []Line{{Visible, Exactly(540 * mb)}}},
			Exactly(-40 * mb), mb, false,
		},
		// The folder that did not open may hold the rest, so this can be right.
		{
			"a folder did not open",
			Account{900 * mb, []Line{{Visible, AtLeast(500*mb, Unreadable)}}},
			Bytes{min: noFloor, max: 400 * mb, why: Unreadable}, 0, true,
		},
		// More found than used is a mistake even when part of the disk was not
		// read.
		{
			"a folder did not open, and too much found",
			Account{400 * mb, []Line{{Visible, AtLeast(500*mb, Unreadable)}}},
			Bytes{min: noFloor, max: -100 * mb, why: Unreadable}, mb, false,
		},
		{"a filesystem in use moves a little", Account{900 * mb, []Line{{Visible, Exactly(900*mb - 4096)}}}, Exactly(4096), mb, true},
		{"nothing found", Account{Reported: 10}, Exactly(10), 0, false},
	}
	for _, c := range cases {
		if got := c.a.Unexplained(); got != c.gap {
			t.Errorf("%s: unexplained is %s, want %s", c.name, show(got), show(c.gap))
		}
		if got := c.a.Balances(c.slack); got != c.ok {
			t.Errorf("%s: balances is %v, want %v", c.name, got, c.ok)
		}
	}
}
