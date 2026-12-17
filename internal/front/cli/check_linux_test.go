package cli

import (
	"strconv"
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
	// A folder of no length has nothing on the disk only.
	code, out, _ = call(t, dir, 0, "check", "--min-tape=80", "--older-than", "1d", "new")
	if code != 0 || out != "new: no length, so nothing of it is on the disk only\n" {
		t.Errorf("%d %q", code, out)
	}
	if code, _, errOut := call(t, dir, 0, "check", "--min-tape=", "."); code != 2 || !strings.Contains(errOut, "duxt: --min-tape: not a share") {
		t.Errorf("%d %s", code, errOut)
	}
	for _, args := range [][]string{{"check", "."}, {"check", "--min-tape=101", "."}, {"check", "--min-tape=x", "."}, {"check", "--min-tape=NaN", "."}, {"check", "--min-tape=-Inf", "."}} {
		if code, _, _ := call(t, dir, 0, args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

// TestAShareReadsOnTheSideItIs writes shares near the least with the decimals they need.
func TestAShareReadsOnTheSideItIs(t *testing.T) {
	for _, c := range []struct {
		share, least float64
		want         string
	}{{79.7, 80, "79.7"}, {79.96, 80, "79.96"}, {80, 80, "80"}, {80.4, 80, "80"}, {97, 80, "97"}, {0.2, 0.5, "0.2"}, {99.97, 80, "99.97"}, {100, 100, "100"}, {79.9999999999, 80, "79.9999999999"}, {0, 0, "0"}} {
		if got := shareText(c.share, c.least); got != c.want {
			t.Errorf("%v of %v: %s, want %s", c.share, c.least, got, c.want)
		}
	}
}

// TestTheShareAndTheVerdictAgree asks near the share of a folder: what is written of the share
// is never on the other side of the least from the verdict.
func TestTheShareAndTheVerdictAgree(t *testing.T) {
	dir := archived(t)
	for _, least := range []string{"99.8", "99.85", "99.9", "99.95"} {
		_, out, _ := call(t, dir, 0, "check", "--min-tape="+least, "mixed")
		_, rest, _ := strings.Cut(out, "mixed: ")
		share, _, ok := strings.Cut(rest, "% on tape only")
		n, err := strconv.ParseFloat(share, 64)
		want, _ := strconv.ParseFloat(least, 64)
		if below := strings.Contains(out, "below"); !ok || err != nil || (n < want) != below {
			t.Errorf("--min-tape=%s: %s", least, out)
		}
	}
}
