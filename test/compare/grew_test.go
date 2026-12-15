//go:build linux

package compare

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// mark waits until the filesystem's clock has passed a moment, and returns it.
// File times come from a clock that can be a few milliseconds behind.
func mark() time.Time {
	time.Sleep(30 * time.Millisecond)
	at := time.Now()
	time.Sleep(30 * time.Millisecond)
	return at
}

// onDisk is the space a file or folder takes.
func onDisk(t *testing.T, p string) int64 {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Stat_t).Blocks * 512
}

func TestTheReferenceTellsNewFromWritten(t *testing.T) {
	tr := fstree.New(t)
	tr.File("old/kept", 50_000)
	tr.File("old/log", 20_000)
	tr.File("old/mode", 10_000)
	tr.File("old/gone", 10_000)
	tr.Settle()
	since := mark()
	tr.File("fresh/new", 70_000)
	tr.Append("old/log", 30_000)
	tr.Mode("old/mode", 0o600)
	tr.File("unpacked/set", 60_000)
	tr.Touch("unpacked/set", time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC))
	tr.Link("old/kept", "linked/kept")
	if err := os.Remove(filepath.Join(tr.Path, "old/gone")); err != nil {
		t.Fatal(err)
	}
	tr.Settle()
	got, complete, err := reference.Grew(tr.Path, reference.Options{}, since)
	if err != nil || !complete {
		t.Fatal(complete, err)
	}
	d := func(p string) int64 { return onDisk(t, filepath.Join(tr.Path, p)) }
	for p, want := range map[string]reference.Growth{
		// Made after the moment, folder and file.
		"fresh": {New: d("fresh") + d("fresh/new")},
		// The folder changed when a file went, and the log was written to.
		// A new mode changes neither.
		"old": {Written: d("old") + d("old/log")},
		// Unpacked: an old time of writing, and new all the same.
		"unpacked": {New: d("unpacked") + d("unpacked/set")},
		// A new name for an old file takes no new space.
		"linked": {New: d("linked")},
		// The top changed when the new folders came.
		".": {
			New:     d("fresh") + d("fresh/new") + d("unpacked") + d("unpacked/set") + d("linked"),
			Written: d(".") + d("old") + d("old/log"),
		},
	} {
		if got[p] != want {
			t.Errorf("%s: %+v, want %+v", p, got[p], want)
		}
	}
}

// grewReport is the --json output of `duxt grew`, as far as the comparison reads
// it.
type grewReport struct {
	Complete bool `json:"complete"`
	Folders  []struct {
		Path       string `json:"path"`
		PathBase64 []byte `json:"path_base64"`
		New        size   `json:"new"`
		Written    size   `json:"written"`
	} `json:"folders"`
}

func TestDuxtGrewAgreesWithTheReference(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	for seed := range uint64(8) {
		t.Run(fmt.Sprintf("random tree %d", seed), func(t *testing.T) {
			tr := fstree.New(t)
			var since time.Time
			tr.RandomSplit(seed, 160, 100, func() { since = mark() })
			want, complete, err := reference.Grew(tr.Path, reference.Options{}, since)
			if err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := start(t, bin, filepath.Dir(tr.Path), "grew", "--json", "--since", since.Format(time.RFC3339Nano), "--", tr.Path)
			var r grewReport
			if err := json.Unmarshal([]byte(stdout), &r); err != nil {
				t.Fatalf("no JSON: %v\nexit code %d, stderr: %s", err, code, stderr)
			}
			if r.Complete != complete || code != exitDone {
				t.Errorf("complete %v and exit code %d, want %v", r.Complete, code, complete)
			}
			got := map[string]reference.Growth{}
			for _, f := range r.Folders {
				p := f.Path
				if f.PathBase64 != nil {
					p = string(f.PathBase64)
				}
				var g reference.Growth
				var err error
				if g.New, err = f.New.check(); err != nil {
					t.Errorf("%s: new %v", short(p), err)
				}
				if g.Written, err = f.Written.check(); err != nil {
					t.Errorf("%s: written %v", short(p), err)
				}
				got[p] = g
			}
			// duxt leaves out what did not grow.
			for p, w := range want {
				if g, ok := got[p]; (ok || w != reference.Growth{}) && g != w {
					t.Errorf("%s: %+v, want %+v", short(p), g, w)
				}
			}
			for p := range got {
				if _, ok := want[p]; !ok {
					t.Errorf("%s: there is no such folder", short(p))
				}
			}
			if len(got) < 2 {
				t.Errorf("only %d folders grew: the case tests little", len(got))
			}
		})
	}
}
