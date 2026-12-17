package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// folders reads the folders of duxt --json, by path.
func folders(t *testing.T, out string) map[string]map[string]any {
	t.Helper()
	var doc struct {
		Folders []map[string]any `json:"folders"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	byPath := map[string]map[string]any{}
	for _, f := range doc.Folders {
		byPath[f["path"].(string)] = f
	}
	return byPath
}

// least is the lower end of a size in JSON.
func least(f map[string]any, field string) int64 {
	r, ok := f[field].(map[string]any)
	if !ok {
		return -1
	}
	return int64(r["min"].(float64))
}

// TestOlderThanCountsTheFilesNotUsedSince leaves out a file that was read lately.
func TestOlderThanCountsTheFilesNotUsedSince(t *testing.T) {
	tr := fstree.New(t)
	tr.File("a/old", 100_000)
	tr.File("a/new", 50_000)
	tr.File("b/old", 7)
	long := time.Now().AddDate(-2, 0, 0)
	tr.Touch("a/old", long)
	tr.Touch("b/old", long)
	tr.Settle()
	// Read and not written, a year later.
	os.Chtimes(filepath.Join(tr.Path, "b/old"), time.Now().AddDate(-1, 0, 0), long)
	for _, c := range []struct {
		since string
		want  int64
	}{{"30d", 100_007}, {"500d", 100_000}, {"2000-01-01", 0}} {
		code, out, errOut := call(t, tr.Path, 0, "--json", "-s", "--older-than", c.since, ".")
		if got := least(folders(t, out)["."], "apparent"); code != 0 || got != c.want {
			t.Errorf("%s: %d, want %d (%d %s)", c.since, got, c.want, code, errOut)
		}
	}
	// A file given itself counts as one in a folder does: one left out is no item and has no
	// owner.
	for file, want := range map[string][2]int64{"a/new": {0, 0}, "a/old": {100_000, 1}} {
		code, out, errOut := call(t, tr.Path, 0, "--json", "-s", "--older-than", "30d", file)
		f := folders(t, out)["."]
		if got := [2]int64{least(f, "apparent"), least(f, "inodes")}; code != 0 || got != want {
			t.Errorf("%s: %d, want %d (%d %s)", file, got, want, code, errOut)
		}
		_, out, _ = call(t, tr.Path, 0, "by", "owner", "--json", "--older-than", "30d", file)
		if owned := strings.Contains(out, `"id":`); owned != (want[1] == 1) {
			t.Errorf("%s: %s", file, out)
		}
	}
	for _, args := range [][]string{{"by", "owner", "--older-than", "30d", "."}, {"check", "--max=1G", "--older-than", "30d", "."}} {
		if code, _, errOut := call(t, tr.Path, 0, args...); code != 0 {
			t.Errorf("%v: %d %s", args, code, errOut)
		}
	}
	for since, want := range map[string]string{"2999-01-01": "in the future", "soon": "--older-than soon: ", "0d": "--older-than 0d: a length of time above 0", "0": "--older-than 0: a length"} {
		if code, _, errOut := call(t, tr.Path, 0, "--older-than", since, "."); code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("%s: %d %s", since, code, errOut)
		}
	}
	// A number alone is days.
	code, out, errOut := call(t, tr.Path, 0, "--json", "-s", "--older-than", "30", ".")
	if got := least(folders(t, out)["."], "apparent"); code != 0 || got != 100_007 {
		t.Errorf("%d (%d %s)", got, code, errOut)
	}
}
