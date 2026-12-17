package cli

import (
	"strings"
	"testing"
)

// TestCheckComparesTheShareOnTape checks folders that are mostly on tape and not.
func TestCheckComparesTheShareOnTape(t *testing.T) {
	dir := archived(t)
	code, out, _ := call(t, dir, 0, "check", "--min-tape=80", "old")
	if code != 0 || !strings.Contains(out, "old: 100% on tape only (1.5G), at least 80%") {
		t.Errorf("%d %s", code, out)
	}
	code, out, _ = call(t, dir, 0, "check", "--min-tape=80%", "--max=100K", "new")
	if code != 3 || !strings.Contains(out, "new: 0% on tape only (0), below 80%\n") || !strings.Contains(out, "over the limit of 100K") {
		t.Errorf("%d %s", code, out)
	}
	code, out, _ = call(t, dir, 0, "check", "--min-tape=80", "--json", "new")
	if code != 3 || !strings.Contains(out, `"min_tape":80,"below":true,"folders"`) || strings.Contains(out, `"limit"`) {
		t.Errorf("%d %s", code, out)
	}
	for _, args := range [][]string{{"check", "."}, {"check", "--min-tape=101", "."}, {"check", "--min-tape=x", "."}} {
		if code, _, _ := call(t, dir, 0, args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}
