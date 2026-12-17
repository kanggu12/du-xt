package cli

import (
	"strings"
	"testing"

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

// TestTapeIsTheLengthWithoutBlocks asks for what is on tape only in each format, and without.
func TestTapeIsTheLengthWithoutBlocks(t *testing.T) {
	dir := archived(t)
	code, out, errOut := call(t, dir, 0, "--tape", "--json", "-d", "1", ".")
	if code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	all := folders(t, out)
	for path, f := range all {
		if want := max(least(f, "apparent")-least(f, "disk"), 0); least(f, "tape") != want {
			t.Errorf("%s: tape %d, want %d", path, least(f, "tape"), want)
		}
	}
	if least(all["old"], "tape") < 3<<29-1<<20 || least(all["new"], "tape") != 0 {
		t.Errorf("old %d, new %d", least(all["old"], "tape"), least(all["new"], "tape"))
	}
	_, out, _ = call(t, dir, 100, "--tape", ".")
	head, _, _ := strings.Cut(out, "\n")
	if !strings.Contains(head, "LENGTH  ON TAPE") || !strings.Contains(out, "On tape only: 1.8G, 100% of the length.") {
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
