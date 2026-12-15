//go:build linux

package compare

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// byReport is duxt by's JSON, as far as the comparison reads it.
type byReport struct {
	Complete bool   `json:"complete"`
	By       string `json:"by"`
	Owners   []struct {
		ID       uint32  `json:"id"`
		Name     *string `json:"name"`
		Disk     size    `json:"disk"`
		Apparent size    `json:"apparent"`
		Inodes   size    `json:"inodes"`
	} `json:"owners"`
}

// spread gives the files and folders of a tree a few owners and groups, from
// their paths. Only root can; the tree then has the test's owner alone.
func spread(t *testing.T, top string) {
	t.Helper()
	if os.Geteuid() != 0 {
		return
	}
	err := filepath.WalkDir(top, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		h := fnv.New32a()
		h.Write([]byte(p))
		n := int(h.Sum32() % 12)
		return os.Lchown(p, 3000+n%4, 4000+n%3)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDuxtByAgreesWithTheReference(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	for seed := range uint64(6) {
		tr := fstree.New(t)
		tr.Random(seed, 160)
		spread(t, tr.Path)
		for _, by := range []string{"owner", "group"} {
			t.Run(fmt.Sprintf("random tree %d by %s", seed, by), func(t *testing.T) {
				want, complete, err := reference.Owners(tr.Path, reference.Options{}, by == "group")
				if err != nil {
					t.Fatal(err)
				}
				stdout, stderr, code := start(t, bin, filepath.Dir(tr.Path), "by", by, "--json", "--", tr.Path)
				var r byReport
				if err := json.Unmarshal([]byte(stdout), &r); err != nil {
					t.Fatalf("no JSON: %v\nexit code %d, stderr: %s", err, code, stderr)
				}
				if r.Complete != complete || code != exitDone || r.By != by {
					t.Errorf("complete %v, by %q and exit code %d, want %v", r.Complete, r.By, code, complete)
				}
				got := map[uint32]reference.Sizes{}
				for _, o := range r.Owners {
					var s reference.Sizes
					var err error
					if s.Disk, err = o.Disk.check(); err != nil {
						t.Errorf("%d: disk %v", o.ID, err)
					}
					if s.Apparent, err = o.Apparent.check(); err != nil {
						t.Errorf("%d: length %v", o.ID, err)
					}
					if s.Inodes, err = o.Inodes.check(); err != nil {
						t.Errorf("%d: items %v", o.ID, err)
					}
					got[o.ID] = s
				}
				if len(got) != len(want) {
					t.Errorf("%d owners, want %d", len(got), len(want))
				}
				for id, w := range want {
					if got[id] != w {
						t.Errorf("%d: %+v, want %+v", id, got[id], w)
					}
				}
				if os.Geteuid() == 0 && len(want) < 3 {
					t.Errorf("only %d owners: the case tests little", len(want))
				}
			})
		}
	}
}
