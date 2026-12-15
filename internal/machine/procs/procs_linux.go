package procs

import (
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Scanner looks at the open files of all programs, again and again.
type Scanner struct {
	// keep says which mounts have files of interest.
	keep func(mounts.Mount) bool
	// tables are the mounts of the programs by their mount namespace: a
	// container's are its own, and most programs share one table.
	tables map[string]map[int]mounts.Mount
	// self is the root and the mount namespace of this program.
	self view
}

// view is what makes the paths of two programs mean the same file.
type view struct {
	root  unix.Stat_t
	space string
}

// NewScanner makes a Scanner for the files on the mounts that keep accepts.
func NewScanner(keep func(mounts.Mount) bool) *Scanner {
	return &Scanner{keep: keep, tables: map[string]map[int]mounts.Mount{}, self: viewOf("/proc/self")}
}

// viewOf looks up the root and the mounts of a program. What cannot be seen stays empty.
func viewOf(proc string) (v view) {
	_ = unix.Stat(proc+"/root", &v.root)
	v.space, _ = os.Readlink(proc + "/ns/mnt")
	return v
}

// Scan lists the regular files open in every program that can be looked at, on the
// mounts of interest. refused is how many programs could not be looked at: those of
// other users, without root.
//
// Files on other mounts are passed over by the number of their mount. Nothing is asked
// about them, as the server of a network filesystem may not answer.
func (s *Scanner) Scan() (opens []Open, refused int, err error) {
	pids, err := list("/proc")
	if err != nil {
		return nil, 0, err
	}
	// A table is read once more when it lacks a mount, and once at most in one
	// look, so that new mounts are seen.
	read := map[string]bool{}
	for _, name := range pids {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		proc := "/proc/" + name
		fds, err := list(proc + "/fd")
		if err != nil && !holdsNothing(proc) {
			// A program that is just being started is refused for a moment.
			fds, err = list(proc + "/fd")
		}
		switch {
		// It ended in the meantime.
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			// The kernel refuses these as well when they are the user's own.
			if !holdsNothing(proc) {
				refused++
			}
			continue
		}
		var v *view
		for _, fd := range fds {
			// The link says what it is without asking the filesystem: pipes,
			// sockets and the like have no path, and are most of what
			// programs hold open.
			path, err := os.Readlink(proc + "/fd/" + fd)
			if err != nil || !strings.HasPrefix(path, "/") {
				continue
			}
			id, writing, ok := fdinfo(proc + "/fdinfo/" + fd)
			if !ok {
				continue
			}
			// Only for programs with files open, as many have none.
			if v == nil {
				seen := viewOf(proc)
				v = &seen
			}
			m, known := s.tables[v.space][id]
			if !known && !read[v.space] {
				read[v.space] = true
				s.tables[v.space] = tableOf(name)
				m, known = s.tables[v.space][id]
			}
			if !known || !s.keep(m) {
				continue
			}
			if o, ok := open(proc+"/fd/"+fd, path); ok {
				o.PID, o.Writing, o.Mount = pid, writing, m
				// A root or a table that could not be seen is taken as ours.
				o.Contained = v.root.Ino != 0 && (v.root.Dev != s.self.root.Dev || v.root.Ino != s.self.root.Ino)
				o.Apart = o.Contained || v.space != s.self.space && v.space != ""
				opens = append(opens, o)
			}
		}
	}
	return opens, refused, nil
}

// tableOf is the mount table of a program by the numbers of the mounts.
func tableOf(pid string) map[int]mounts.Mount {
	lines, _ := mounts.Table(pid)
	table := make(map[int]mounts.Mount, len(lines))
	for _, m := range lines {
		table[m.ID] = m
	}
	return table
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

// Flags in /proc/PID/stat for a program that is ending, and for a thread of the kernel.
const (
	ending         = 0x00000004
	threadOfKernel = 0x00200000
)

// holdsNothing reports whether a program has no open files by what it is: one that is
// ending, or has ended and waits for its parent to ask how, or a thread of the kernel.
func holdsNothing(proc string) bool {
	b, err := os.ReadFile(proc + "/stat")
	if err != nil {
		// It is gone by now.
		return errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ESRCH)
	}
	// "1234 (name) S 1 ...": the name can have anything in it, a ")" as well.
	fields := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:]))
	if len(fields) < 7 {
		return false
	}
	flags, _ := strconv.ParseUint(fields[6], 10, 64)
	return fields[0] == "Z" || fields[0] == "X" || flags&(ending|threadOfKernel) != 0
}

// fdinfo reads the mount of an open file, and whether it was opened for writing.
func fdinfo(path string) (mount int, writing, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false, false
	}
	for line := range strings.Lines(string(b)) {
		name, value, _ := strings.Cut(line, ":")
		switch value = strings.TrimSpace(value); name {
		case "flags":
			flags, _ := strconv.ParseUint(value, 8, 64)
			writing = flags&unix.O_ACCMODE != unix.O_RDONLY
		case "mnt_id":
			mount, err = strconv.Atoi(value)
			ok = err == nil
		}
	}
	return mount, writing, ok
}

// open asks about one open file by its link in /proc. ok is false for what is no
// regular file, and for what went away.
func open(link, path string) (o Open, ok bool) {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, link, 0, unix.STATX_TYPE|unix.STATX_INO|unix.STATX_NLINK|unix.STATX_BLOCKS|unix.STATX_BTIME, &st) != nil {
		return Open{}, false
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return Open{}, false
	}
	o = Open{Path: path, Dev: unix.Mkdev(st.Dev_major, st.Dev_minor), Ino: st.Ino, Links: uint64(st.Nlink), Disk: int64(st.Blocks) * 512}
	if st.Mask&unix.STATX_BTIME != 0 {
		o.Born = st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
	}
	// The kernel adds this to a path whose name was deleted. The file can still
	// have another name. One that is called so and is there keeps it.
	if cut, marked := strings.CutSuffix(path, " (deleted)"); marked {
		if o.Links == 0 || unix.Access(path, unix.F_OK) != nil {
			o.Path, o.Unnamed = cut, true
		}
	}
	return o, true
}

// Name is a program's name, or "" when it has ended.
func Name(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}
