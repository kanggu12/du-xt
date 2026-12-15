package procs

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Scan lists the regular files open in every program that can be looked at, on
// the filesystems that keep accepts. refused is how many programs could not be
// looked at: those of other users, without root.
func Scan(keep func(dev uint64) bool) (opens []Open, refused int, err error) {
	pids, err := list("/proc")
	if err != nil {
		return nil, 0, err
	}
	var self *unix.Stat_t
	for _, name := range pids {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		fds, err := list("/proc/" + name + "/fd")
		switch {
		// It ended in the meantime.
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			refused++
			continue
		}
		var root *bool
		for _, fd := range fds {
			o, ok := open(pid, "/proc/"+name+"/fd/"+fd, keep)
			if !ok {
				continue
			}
			// Only for programs with files of interest, which are few.
			if root == nil {
				if self == nil {
					self = rootOf("/proc/self/root")
				}
				other := !same(self, rootOf("/proc/"+name+"/root"))
				root = &other
			}
			o.Contained = *root
			opens = append(opens, o)
		}
	}
	return opens, refused, nil
}

// list reads the names in a folder.
func list(path string) ([]string, error) {
	d, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return d.Readdirnames(-1)
}

// open looks at one open file of a program. ok is false for what is no regular
// file on a filesystem of interest, and for what went away.
func open(pid int, fd string, keep func(dev uint64) bool) (o Open, ok bool) {
	// The link says what it is without asking the filesystem: pipes, sockets
	// and the like have no path, and are most of what programs hold open.
	target, err := os.Readlink(fd)
	if err != nil || !strings.HasPrefix(target, "/") {
		return Open{}, false
	}
	// The mode of the link itself is how the file was opened.
	var link unix.Stat_t
	if unix.Lstat(fd, &link) != nil {
		return Open{}, false
	}
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, fd, 0, unix.STATX_TYPE|unix.STATX_INO|unix.STATX_NLINK|unix.STATX_BLOCKS|unix.STATX_BTIME, &st) != nil {
		return Open{}, false
	}
	dev := unix.Mkdev(st.Dev_major, st.Dev_minor)
	if st.Mode&unix.S_IFMT != unix.S_IFREG || !keep(dev) {
		return Open{}, false
	}
	o = Open{PID: pid, Path: target, Writing: link.Mode&unix.S_IWUSR != 0, Dev: dev, Ino: st.Ino, Links: uint64(st.Nlink), Disk: int64(st.Blocks) * 512}
	if st.Mask&unix.STATX_BTIME != 0 {
		o.Born = st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
	}
	// The kernel adds this to the path of a deleted file.
	if o.Links == 0 {
		o.Path = strings.TrimSuffix(o.Path, " (deleted)")
	}
	return o, true
}

// rootOf is the folder a program sees as /, or nil.
func rootOf(path string) *unix.Stat_t {
	var st unix.Stat_t
	if unix.Stat(path, &st) != nil {
		return nil
	}
	return &st
}

// same reports whether two roots are one folder. A root that could not be seen is
// taken as ours.
func same(a, b *unix.Stat_t) bool { return a == nil || b == nil || (a.Dev == b.Dev && a.Ino == b.Ino) }

// Name is a program's name, or "" when it has ended.
func Name(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}
