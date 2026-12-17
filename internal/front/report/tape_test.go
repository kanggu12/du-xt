package report

import (
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/hsm"
)

// TestTheUnknownFilesAreThoseOfTheFolder writes a table that shows one row of three, as
// --resident does: the files that mmlsattr told nothing of are counted for the whole folder,
// as its own row and JSON have them.
func TestTheUnknownFilesAreThoseOfTheFolder(t *testing.T) {
	r := sample("/g", "big", "closed", "file")
	first, _ := r.Tree.Children(tree.Top)
	taped := &Taped{Result: r, Sample: 10, Rows: []TapedRow{
		{ID: tree.Top, States: [4]int{hsm.Unknown: 3, hsm.Resident: 1}},
		{ID: first, States: [4]int{hsm.Resident: 1}},
	}}
	var b strings.Builder
	TapedTable{W: &b, Width: 100}.Add(taped)
	if !strings.Contains(b.String(), "mmlsattr told nothing of 3 of the files.\n") {
		t.Errorf("%s", b.String())
	}
	taped.Complaint = "/g/x: Permission denied"
	b.Reset()
	TapedTable{W: &b, Width: 100}.Add(taped)
	if !strings.Contains(b.String(), "mmlsattr told nothing of 3 of the files: /g/x: Permission denied\n") {
		t.Errorf("%s", b.String())
	}
}
