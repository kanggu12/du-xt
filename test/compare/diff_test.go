//go:build linux

package compare

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// sizes are a folder's four sizes in duxt's JSON.
type sizes struct {
	Disk, Apparent, Freed, Inodes size
}

// exact turns them into the reference's, or fails.
func (s sizes) exact(t *testing.T, what string) reference.Sizes {
	t.Helper()
	var r reference.Sizes
	for _, f := range []struct {
		s  size
		to *int64
	}{{s.Disk, &r.Disk}, {s.Apparent, &r.Apparent}, {s.Freed, &r.Freed}, {s.Inodes, &r.Inodes}} {
		n, err := f.s.check()
		if err != nil || f.s.Why != nil {
			t.Errorf("%s: not exact: %+v", what, f.s)
		}
		*f.to = n
	}
	return r
}

// diffReport is duxt diff's JSON, as far as the comparison reads it.
type diffReport struct {
	Complete bool `json:"complete"`
	Folders  []struct {
		Path       string `json:"path"`
		PathBase64 []byte `json:"path_base64"`
		From       string `json:"from"`
		FromBase64 []byte `json:"from_base64"`
		Was        bool   `json:"was"`
		Is         bool   `json:"is"`
		Before     sizes  `json:"before"`
		After      sizes  `json:"after"`
	} `json:"folders"`
}

func TestDuxtDiffAgreesWithTheReference(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	for seed := range uint64(8) {
		t.Run(fmt.Sprintf("random tree %d", seed), func(t *testing.T) {
			tr := fstree.New(t)
			saved := filepath.Join(t.TempDir(), "before.duxt")
			var before reference.Result
			tr.RandomSplit(seed, 160, 80, func() {
				var err error
				if before, err = reference.Measure(tr.Path, reference.Options{}, reference.Faults{}); err != nil {
					t.Fatal(err)
				}
				if _, stderr, code := start(t, bin, filepath.Dir(tr.Path), "save", "-o", saved, "--", tr.Path); code != exitDone {
					t.Fatalf("save: exit code %d: %s", code, stderr)
				}
			})
			after, err := reference.Measure(tr.Path, reference.Options{}, reference.Faults{})
			if err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := start(t, bin, filepath.Dir(tr.Path), "diff", "--json", "--from", saved, "--", tr.Path)
			var r diffReport
			if err := json.Unmarshal([]byte(stdout), &r); err != nil {
				t.Fatalf("no JSON: %v\nexit code %d, stderr: %s", err, code, stderr)
			}
			if !r.Complete || code != exitDone {
				t.Errorf("complete %v and exit code %d", r.Complete, code)
			}
			// listed are the folders duxt says changed, by path now, and moved
			// those that were somewhere else.
			listed, moved := map[string]bool{}, map[string]bool{}
			for _, f := range r.Folders {
				p, from := f.Path, f.From
				if f.PathBase64 != nil {
					p = string(f.PathBase64)
				}
				if f.FromBase64 != nil {
					from = string(f.FromBase64)
				}
				listed[p] = true
				// What it was is the folder it came from, when it moved.
				was := p
				if from != "" {
					was, moved[from] = from, true
					if _, ok := before.Folders[from]; !ok || !f.Was || !f.Is {
						t.Errorf("%s: moved from %s, which was not there", short(p), short(from))
					}
				}
				if b, ok := before.Folders[was]; ok != f.Was || ok && f.Before.exact(t, p+" before") != b {
					t.Errorf("%s: before %v %+v, want %v %+v", short(p), f.Was, f.Before, ok, b)
				}
				if a, ok := after.Folders[p]; ok != f.Is || ok && f.After.exact(t, p+" after") != a {
					t.Errorf("%s: after %v %+v, want %v %+v", short(p), f.Is, f.After, ok, a)
				}
			}
			// What is not listed did not change.
			for p, b := range before.Folders {
				if a, ok := after.Folders[p]; !listed[p] && !moved[p] && (!ok || a != b) {
					t.Errorf("%s: changed from %+v to %+v, and is not listed", short(p), b, a)
				}
			}
			for p := range after.Folders {
				if _, ok := before.Folders[p]; !ok && !listed[p] {
					t.Errorf("%s: new, and not listed", short(p))
				}
			}
			if len(r.Folders) < 3 {
				t.Errorf("only %d folders changed: the case tests little", len(r.Folders))
			}
		})
	}
}
