package ledger

import "testing"

func TestAnAccountShowsItsGap(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		name string
		a    Account
		gap  Bytes
	}{
		{
			"every byte found",
			Account{700 * mb, []Line{{Visible, Exactly(300 * mb)}, {DeletedOpen, Exactly(400 * mb)}}},
			Exactly(0),
		},
		// A walk alone misses what no path leads to, and says how much.
		{
			"deleted files not looked for",
			Account{900 * mb, []Line{{Visible, Exactly(500 * mb)}}},
			Exactly(400 * mb),
		},
		// Counting a file twice shows as a gap below zero.
		{
			"counted twice",
			Account{500 * mb, []Line{{Visible, Exactly(540 * mb)}}},
			Exactly(-40 * mb),
		},
		// The folder that did not open may hold the rest, so this can be right.
		{
			"a folder did not open",
			Account{900 * mb, []Line{{Visible, AtLeast(500*mb, Unreadable)}}},
			Bytes{min: noFloor, max: 400 * mb, why: Unreadable},
		},
		// More found than used is a mistake even when part of the disk was not
		// read.
		{
			"a folder did not open, and too much found",
			Account{400 * mb, []Line{{Visible, AtLeast(500*mb, Unreadable)}}},
			Bytes{min: noFloor, max: -100 * mb, why: Unreadable},
		},
		{"a filesystem in use moves a little", Account{900 * mb, []Line{{Visible, Exactly(900*mb - 4096)}}}, Exactly(4096)},
		{"nothing found", Account{Reported: 10}, Exactly(10)},
	}
	for _, c := range cases {
		if got := c.a.Unexplained(); got != c.gap {
			t.Errorf("%s: unexplained is %s, want %s", c.name, show(got), show(c.gap))
		}
	}
}
