//go:build unix

package snap

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/machine/files"
)

// replace puts a whole draft in the place of the file that is there, at once, when nothing of
// that file is lost by it: it has no other names, it is the program's own, it has no extended
// attributes such as an ACL, and the draft is in its folder. It reports whether it did.
func (d *Draft) replace() bool {
	// A link to the file stays a link to it.
	path, err := filepath.EvalSymlinks(d.path)
	if err != nil {
		return false
	}
	var old unix.Stat_t
	if unix.Stat(path, &old) != nil || old.Mode&unix.S_IFMT != unix.S_IFREG || old.Nlink != 1 || int(old.Uid) != os.Geteuid() {
		return false
	}
	if n, err := unix.Listxattr(path, nil); err != nil || n > 0 {
		return false
	}
	// The file's rights and group, and what was written on the disk before it has the name.
	fd := int(d.Fd())
	if unix.Fchmod(fd, uint32(old.Mode&0o7777)) != nil || unix.Fchown(fd, -1, int(old.Gid)) != nil || d.Sync() != nil {
		return false
	}
	// A draft without a name gets one beside the file first.
	draft := d.Name()
	if !d.temp {
		draft = filepath.Join(filepath.Dir(path), fmt.Sprintf("%s%d-%d", drafting, os.Getpid(), time.Now().UnixNano()))
		if files.Name(d.File, draft) != nil {
			return false
		}
	} else if filepath.Dir(draft) != filepath.Dir(path) {
		return false
	}
	if os.Rename(draft, path) != nil {
		// One that was named here goes, and Drop takes the other.
		if !d.temp {
			os.Remove(draft)
		}
		return false
	}
	return true
}
