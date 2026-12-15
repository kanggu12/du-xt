//go:build linux

package compare

import (
	"os"
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
)

// TestTheScreenStaysOnItsDisk opens the screen on a folder with filesystems
// mounted in it. Its header is about one disk, so the folders under it leave
// the others out unless asked.
func TestTheScreenStaysOnItsDisk(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	if !inside(t, mounter) {
		return
	}
	tr := fstree.New(t)
	withMount(t, tr)
	tr.Settle()
	for _, c := range []struct {
		name string
		args []string
		// mounted is whether the mounted folders are on the screen.
		mounted bool
	}{
		{"by itself", nil, false},
		{"with -x, as typed by habit", []string{"-x"}, false},
		{"across filesystems", []string{"--cross-file-system"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			// here, the larger folder, is selected, so its folders are on
			// the right.
			args := append([]string{"browse", "--snapshot", "120x30"}, c.args...)
			stdout, stderr, code := start(t, bin, tr.Path, append(args, ".")...)
			if code != exitDone {
				t.Fatalf("exit code %d\n%s%s", code, stdout, stderr)
			}
			if got := strings.Contains(stdout, "mounted"); got != c.mounted {
				t.Errorf("mounted folders shown: %v, want %v\n%s", got, c.mounted, stdout)
			}
		})
	}
	if _, stderr, code := start(t, bin, tr.Path, "browse", "-x", "--cross-file-system", "."); code != exitUsage || !strings.Contains(stderr, "opposite") {
		t.Errorf("-x with --cross-file-system: exit code %d, %s", code, stderr)
	}
}
