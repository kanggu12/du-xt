package cli

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// archived is a folder as GPFS with Storage Archive would have it: stubs of files on tape only,
// which have a length and no blocks, files on the disk, and one file right in it.
func archived(t *testing.T) string {
	tr := fstree.New(t)
	tr.Dir("old/deep")
	tr.Dir("mixed")
	tr.Resize("old/a.dat", 1<<30)
	tr.Resize("old/deep/b.dat", 1<<29)
	tr.Resize("mixed/stub.dat", 1<<28)
	tr.File("mixed/resident.dat", 300_000)
	tr.File("new/fresh.dat", 200_000)
	tr.Resize("single.bin", 10<<20)
	tr.Settle()
	return tr.Path
}

// TestTheScreenShowsWhatIsOnTape shows the length without blocks beside the length, of a
// folder and of a file, only where it is counted.
func TestTheScreenShowsWhatIsOnTape(t *testing.T) {
	dir := archived(t)
	code, out, errOut := call(t, dir, 0, "browse", "--snapshot", "120x30", "--tape", ".")
	if out = ansi.Strip(out); code != 0 || !regexp.MustCompile(`length +256M +\n.*tape only +256M +\n`).MatchString(out) {
		t.Errorf("%d %s\n%s", code, errOut, out)
	}
	// The row of the files right in it, and the file opened from there.
	for _, keys := range []string{"end", "end,right"} {
		_, out, _ = call(t, dir, 0, "browse", "--snapshot", "120x30", "--tape", "--keys", keys, ".")
		if !regexp.MustCompile(`tape only +10\.0M +\n`).MatchString(ansi.Strip(out)) {
			t.Errorf("%s: %s", keys, ansi.Strip(out))
		}
	}
	_, out, _ = call(t, dir, 0, "browse", "--snapshot", "120x30", "--keys", "right", "mixed")
	if out = ansi.Strip(out); strings.Contains(out, "tape only") || !strings.Contains(out, "length") {
		t.Errorf("without --tape: %s", out)
	}
	// The files left out are left out of the screen as well.
	code, out, _ = call(t, dir, 0, "browse", "--snapshot", "120x30", "--older-than", "1d", ".")
	if out = ansi.Strip(out); code != 0 || strings.Contains(out, "300K") || !strings.Contains(out, "mixed/") {
		t.Errorf("--older-than: %d %s", code, out)
	}
}

// TestSmallFilesDoNotHideWhatIsOnTape has one file on tape only among many small ones, each
// of which takes a block for a byte: what is on tape is that file, all of it.
func TestSmallFilesDoNotHideWhatIsOnTape(t *testing.T) {
	tr := fstree.New(t)
	tr.Dir("a")
	tr.Resize("a/stub", 1<<20)
	for i := range 300 {
		tr.File(fmt.Sprintf("a/small%d", i), 1)
	}
	tr.Settle()
	code, out, errOut := call(t, tr.Path, 0, "--tape", "--json", "-s", ".")
	if got := least(folders(t, out)["."], "tape"); code != 0 || got != 1<<20 {
		t.Errorf("%d, want %d (%d %s)", got, 1<<20, code, errOut)
	}
}

// TestTapeIsTheLengthWithoutBlocks asks for what is on tape only in each format, and without.
func TestTapeIsTheLengthWithoutBlocks(t *testing.T) {
	dir := archived(t)
	code, out, errOut := call(t, dir, 0, "--tape", "--json", "-d", "1", ".")
	if code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	// The files of no blocks are on tape only, all of their length; the others have none of it
	// there, though their blocks take more than their length.
	for path, want := range map[string]int64{".": 3<<29 + 1<<28 + 10<<20, "old": 3 << 29, "mixed": 1 << 28, "new": 0} {
		if got := least(folders(t, out)[path], "tape"); got != want {
			t.Errorf("%s: tape %d, want %d", path, got, want)
		}
	}
	_, out, _ = call(t, dir, 100, "--tape", ".")
	head, _, _ := strings.Cut(out, "\n")
	if !strings.Contains(head, "LENGTH  ON TAPE") || !strings.Contains(out, "On tape only: 1.8G, 99.97% of the length.") {
		t.Errorf("%s", out)
	}
	// In a narrow terminal it stays after the others are gone.
	_, out, _ = call(t, dir, 28, "--tape", ".")
	if head, _, _ := strings.Cut(out, "\n"); !strings.Contains(head, "ON TAPE") || strings.Contains(head, "LENGTH") {
		t.Errorf("%s", out)
	}
	_, out, _ = call(t, dir, 0, "--tape", "--csv", "-d", "1", ".")
	if !strings.HasPrefix(out, "path,path_base64,disk,apparent,freed,inodes,at_least_because,tape\n") || !strings.Contains(out, "/new,,") {
		t.Errorf("%s", out)
	}
	_, out, _ = call(t, dir, 0, "--tape", "--prom", ".")
	if !strings.Contains(out, "# TYPE duxt_tape_bytes gauge\nduxt_tape_bytes{path=\".\"} ") {
		t.Errorf("%s", out)
	}
	// Nothing of it without the option, on a filesystem without tape.
	for _, args := range [][]string{{"--json", "."}, {"--csv", "."}, {"--prom", "."}} {
		if _, out, _ = call(t, dir, 0, args...); strings.Contains(out, "tape") {
			t.Errorf("%v: %s", args, out)
		}
	}
	if _, out, _ = call(t, dir, 100, "."); strings.Contains(out, "TAPE") || strings.Contains(out, "tape") {
		t.Errorf("%s", out)
	}
}
