package units

import (
	"math"
	"testing"
)

func TestShow(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0", 1023: "1023", 1536: "1.5K", 5 << 20: "5.0M", 612 << 30: "612G", 3 << 40: "3.0T",
		// From 999.5 of a unit up, the next unit says it in fewer digits.
		1000 << 20: "1.0G", 1021 << 20: "1.0G", 999 << 20: "999M",
		// 99.97 rounds to 100 at one decimal, and 99.949 does not.
		102_370 << 20: "100G", 102_348 << 20: "99.9G",
		math.MaxInt64: "8.0E",
	} {
		if got := Show(n); got != want {
			t.Errorf("Show(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestHumanRoundsUpAsDuDoes(t *testing.T) {
	// Every value here was printed by GNU du for a sparse file of that length.
	// test/compare asks the machine's own du again.
	for _, c := range []struct {
		n       int64
		iec, si string
	}{
		{0, "0", "0"},
		{999, "999", "999"},
		{1000, "1000", "1.0k"},
		{1023, "1023", "1.1k"},
		{1024, "1.0K", "1.1k"},
		{1025, "1.1K", "1.1k"},
		{10139, "10K", "11k"},
		{10240, "10K", "11k"},
		{10241, "11K", "11k"},
		{1047553, "1.0M", "1.1M"},
		{1 << 20, "1.0M", "1.1M"},
		{1<<20 + 1, "1.1M", "1.1M"},
		{1 << 40, "1.0T", "1.1T"},
		{9<<40 + 1, "9.1T", "9.9T"},
		{math.MaxInt64, "8.0E", "9.3E"},
	} {
		if got := Human(c.n, 1024); got != c.iec {
			t.Errorf("Human(%d, 1024) = %q, want %q", c.n, got, c.iec)
		}
		if got := Human(c.n, 1000); got != c.si {
			t.Errorf("Human(%d, 1000) = %q, want %q", c.n, got, c.si)
		}
	}
}

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true},
		{"1048576", 1 << 20, true},
		{"100K", 100 << 10, true},
		{"100k", 100 << 10, true},
		{"1.5T", 3 << 39, true},
		{"20GB", 20e9, true},
		{"20GiB", 20 << 30, true},
		{"+20K", 20 << 10, true},
		{"7B", 7, true},
		// More digits than a float keeps.
		{"9007199254740993", 9007199254740993, true},
		{"", 0, false},
		{"K", 0, false},
		{"lots", 0, false},
		{"-5", 0, false},
		{"1.2.3", 0, false},
		{"5X", 0, false},
		{"5KBB", 0, false},
		{"1e3", 0, false},
		// Past the largest size.
		{"8E", 0, false},
		{"9223372036854775808", 0, false},
	} {
		got, err := Parse(c.in)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("Parse(%q) = %d, %v, want %d, ok %v", c.in, got, err, c.want, c.ok)
		}
	}
}

func TestBlocksAsDuWritesThem(t *testing.T) {
	// The second column is what `du -s -B` prints for 16384 bytes.
	for in, want := range map[string]string{
		"1": "16384", "4096": "4", "1K": "16", "K": "16K", "M": "1M", "1M": "1",
		"KB": "17kB", "1KB": "17", "MiB": "1MiB", "kib": "16KiB",
	} {
		b, err := ParseBlock(in)
		if err != nil {
			t.Errorf("ParseBlock(%q): %v", in, err)
			continue
		}
		if got := b.Format(16384); got != want {
			t.Errorf("-B %s: %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"", "0", "lots", "-1"} {
		if b, err := ParseBlock(in); err == nil {
			t.Errorf("ParseBlock(%q) = %v, want an error", in, b)
		}
	}
}
