//go:build linux

package compare

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/engine/now"
)

// envBtrfs names two places of one Btrfs disk, with a ":" between them: where the disk is
// mounted, and where a subvolume of it is mounted on its own. Making one takes a loop
// device, so CI does and the tests do not.
const envBtrfs = "DUXT_BTRFS"

// TestDuxtTakesSubvolumesForOneDisk watches a Btrfs disk while a file grows in another
// subvolume. stat gives the files there another device, and they take the same space.
func TestDuxtTakesSubvolumesForOneDisk(t *testing.T) {
	disk, home, ok := strings.Cut(os.Getenv(envBtrfs), ":")
	if !ok {
		t.Skipf("%s names no Btrfs disk: CI makes one", envBtrfs)
	}
	log := openToWrite(t, filepath.Join(home, "log"))
	log.add(t, 100_000)
	for _, o := range []now.Options{{}, {OpenOnly: true}} {
		for _, dir := range []string{disk, home} {
			r := watchWhile(t, dir, o, func() { log.add(t, 4_000_000) })
			if r.Disk.Type != "btrfs" || r.Disk.Mount != dir {
				t.Errorf("%s is on %+v", dir, r.Disk)
			}
			found := false
			for _, f := range r.Files {
				low, _ := f.Grew.Min()
				// The last block of what was there before had room for a part.
				found = found || f.Path == filepath.Join(home, "log") && low > 3_900_000
			}
			if !found {
				t.Errorf("watching %s: the file that grew is not among %+v", dir, r.Files)
			}
			t.Logf("%s: fanotify %v, grew %d", dir, r.NoEvents, r.After.Used-r.Before.Used)
		}
	}
}
