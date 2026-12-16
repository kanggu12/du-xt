package procs

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Scanner looks at the open files of all programs, again and again.
type Scanner struct {
	// keep says which mounts have files of interest.
	keep func(mounts.Mount) bool
	// tables are the mounts of the programs by their mount namespace: a
	// container's are its own, and most programs share one table. The number of a
	// mount that went is given to another one, so a table is read again after a while.
	tables map[string]table
	// self is the root and the mount namespace of this program.
	self view
	// buf receives names, links and the texts of /proc. A server can have tens of
	// thousands of files open, and each is looked at every second.
	buf []byte
}

// table is the mounts of a mount namespace by their numbers, and when they were read.
type table struct {
	mounts map[int]mounts.Mount
	at     time.Time
}

// tableFor is how long a table is taken for true. There can be hundreds of containers, and
// a look at all open files every second.
const tableFor = 5 * time.Second

// view is what makes the paths of two programs mean the same file.
type view struct {
	root  unix.Stat_t
	space string
}

// NewScanner makes a Scanner for the files on the mounts that keep accepts.
func NewScanner(keep func(mounts.Mount) bool) *Scanner {
	return &Scanner{keep: keep, tables: map[string]table{}, self: viewOf("/proc/self"), buf: make([]byte, 32<<10)}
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
	start, read, used := time.Now(), map[string]bool{}, map[string]bool{}
	find := func(id int, space, pid string) (mounts.Mount, bool) {
		used[space] = true
		seen := s.tables[space]
		m, known := seen.mounts[id]
		if (!known || start.Sub(seen.at) > tableFor) && !read[space] {
			read[space] = true
			s.tables[space] = table{tableOf(pid), start}
			m, known = s.tables[space].mounts[id]
		}
		return m, known
	}
	for _, name := range pids {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		proc := "/proc/" + name
		// Opened once, and asked by short names from here: the kernel would look
		// the program up again for each whole path.
		dir, fds, err := s.files(proc + "/fd")
		if err != nil && !holdsNothing(proc) {
			// A program that is just being started is refused for a moment.
			dir, fds, err = s.files(proc + "/fd")
		}
		switch {
		// It ended in the meantime.
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, unix.ESRCH):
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
			path, ok := s.link(dir, fd)
			if !ok {
				continue
			}
			id, writing, ok := s.fdinfo(dir, fd)
			if !ok {
				continue
			}
			// Only for programs with files open, as many have none.
			if v == nil {
				seen := viewOf(proc)
				v = &seen
			}
			m, known := find(id, v.space, name)
			ours := false
			if !known && v.space != s.self.space {
				// It was opened before the program got mounts of its own, as the output of a
				// service is. The path that the kernel tells is right here then.
				m, ours = find(id, s.self.space, "self")
				known = ours
			}
			if !known {
				m, known = s.elsewhere(id)
			}
			if !known || !s.keep(m) {
				continue
			}
			if o, ok := open(dir, fd, path); ok {
				o.PID, o.Writing, o.Mount = pid, writing, m
				// A root or a table that could not be seen is taken as ours.
				o.Contained = !ours && v.root.Ino != 0 && (v.root.Dev != s.self.root.Dev || v.root.Ino != s.self.root.Ino)
				o.Apart = o.Contained || !ours && v.space != s.self.space && v.space != ""
				opens = append(opens, o)
			}
		}
		unix.Close(dir)
	}
	// The programs of the others are gone, and the numbers of their mounts are given again.
	maps.DeleteFunc(s.tables, func(space string, _ table) bool { return !used[space] })
	return opens, refused, nil
}

// elsewhere finds a mount in the tables of the other programs that were read: one that was passed
// on from a program with mounts of its own to one with others. All mounts have numbers of their own.
func (s *Scanner) elsewhere(id int) (m mounts.Mount, ok bool) {
	for _, t := range s.tables {
		if m, ok = t.mounts[id]; ok {
			return m, true
		}
	}
	return m, false
}

// files opens a program's folder of open files, and lists them. The folder is open only
// without an error.
func (s *Scanner) files(path string) (dir int, names []string, err error) {
	dir, err = unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, nil, err
	}
	for {
		n, err := unix.ReadDirent(dir, s.buf)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			unix.Close(dir)
			return -1, nil, err
		}
		if n == 0 {
			return dir, names, nil
		}
		// "." and ".." are left out by this.
		_, _, names = unix.ParseDirent(s.buf[:n], -1, names)
	}
}

// link reads what an open file is. ok is false for what has no path.
func (s *Scanner) link(dir int, fd string) (path string, ok bool) {
	for {
		n, err := unix.Readlinkat(dir, fd, s.buf)
		switch {
		case err == unix.EINTR:
		// A path of more than 4096 bytes cannot be told, and its file grows as any
		// other.
		case err == unix.ENAMETOOLONG:
			return "", true
		case err != nil || n == 0 || s.buf[0] != '/':
			return "", false
		default:
			return string(s.buf[:n]), true
		}
	}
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

// Others are the programs that have mounts of their own, one for each set of them: those of
// containers, and of services that see some folders only.
func Others() (found []Apart) {
	names, _ := list("/proc")
	var pids []int
	for _, name := range names {
		if pid, err := strconv.Atoi(name); err == nil {
			pids = append(pids, pid)
		}
	}
	// The first program of a container is the one that it is known by.
	slices.Sort(pids)
	seen := map[string]bool{viewOf("/proc/self").space: true, firstMount("self"): true}
	for _, pid := range pids {
		name := strconv.Itoa(pid)
		// Who may not see which set a program of another user has can still read what is in it.
		// There can be thousands with the same one, so only its first line is read each time.
		space, _ := os.Readlink("/proc/" + name + "/ns/mnt")
		if space == "" {
			space = firstMount(name)
		}
		if space == "" || seen[space] {
			continue
		}
		// One that ended by now has none.
		if table, err := mounts.Table(name); err == nil && len(table) > 0 {
			seen[space] = true
			found = append(found, Apart{pid, table})
		}
	}
	return found
}

// firstMount is the number of the first mount in a program's table, which no other set has.
func firstMount(pid string) string {
	f, err := os.Open("/proc/" + pid + "/mountinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, 64)
	n, _ := f.Read(b)
	id, _, _ := strings.Cut(string(b[:n]), " ")
	return id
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

// fdinfo reads the mount of an open file, and whether it was opened for writing. dir is
// the folder of the open files, beside which the one with their texts is.
func (s *Scanner) fdinfo(dir int, fd string) (mount int, writing, ok bool) {
	f, err := unix.Openat(dir, "../fdinfo/"+fd, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, false, false
	}
	defer unix.Close(f)
	// What is asked for is in the first lines. The text of an eventpoll can be long.
	n, err := unix.Read(f, s.buf)
	if err != nil || n <= 0 {
		return 0, false, false
	}
	for line := range bytes.Lines(s.buf[:n]) {
		name, value, _ := bytes.Cut(line, []byte(":"))
		switch value = bytes.TrimSpace(value); string(name) {
		case "flags":
			flags, _ := strconv.ParseUint(string(value), 8, 64)
			writing = flags&unix.O_ACCMODE != unix.O_RDONLY
		case "mnt_id":
			mount, err = strconv.Atoi(string(value))
			return mount, writing, err == nil
		}
	}
	return 0, false, false
}

// open asks about one open file by its link in the folder of them. ok is false for what is
// no regular file, and for what went away.
func open(dir int, fd, path string) (o Open, ok bool) {
	var st unix.Statx_t
	if unix.Statx(dir, fd, 0, unix.STATX_TYPE|unix.STATX_INO|unix.STATX_NLINK|unix.STATX_BLOCKS|unix.STATX_BTIME, &st) != nil {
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
	o.Unnamed = path == ""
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
