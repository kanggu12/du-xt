package procs

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Mapped lists the files that programs run from, and have in their memory: the program itself,
// its libraries, and what it mapped. They are closed after that, so Scan does not have them, and
// a deleted one takes its space until the program ends all the same.
//
// Who has no right to look into a program gets nothing of it. Scan counts those.
func (s *Scanner) Mapped() (used []Open) {
	pids, err := list("/proc")
	if err != nil {
		return nil
	}
	start, read := time.Now(), map[string]bool{}
	for _, name := range pids {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		proc := "/proc/" + name
		text, err := os.ReadFile(proc + "/maps")
		if err != nil || len(text) == 0 {
			continue
		}
		v := viewOf(proc)
		seen := s.tables[v.space]
		if seen.mounts == nil || start.Sub(seen.at) > tableFor && !read[v.space] {
			read[v.space] = true
			seen = table{tableOf(name), start}
			s.tables[v.space] = seen
		}
		self, _ := os.Readlink(proc + "/exe")
		known := map[string]bool{}
		for line := range bytes.Lines(text) {
			// The addresses, the rights, the place in the file, the device, the inode number and,
			// behind some spaces, the path, which can have spaces too.
			f := bytes.SplitN(bytes.TrimSuffix(line, []byte("\n")), []byte(" "), 6)
			if len(f) < 6 {
				continue
			}
			// A file has a part for its code, one for its data, and so on.
			path, file := strings.TrimLeft(string(f[5]), " "), string(f[3])+" "+string(f[4])
			if !strings.HasPrefix(path, "/") || known[file] {
				continue
			}
			known[file] = true
			// The only letter that is written in another way, as each file has a line.
			path = strings.ReplaceAll(path, `\012`, "\n")
			m, ok := holding(seen.mounts, path)
			if !ok || !s.keep(m) {
				continue
			}
			o, ok := mapped(proc, string(f[0]), path, path == self)
			if !ok {
				continue
			}
			o.PID, o.Mount = pid, m
			o.Contained = v.root.Ino != 0 && (v.root.Dev != s.self.root.Dev || v.root.Ino != s.self.root.Ino)
			o.Apart = o.Contained || v.space != s.self.space && v.space != ""
			used = append(used, o)
		}
	}
	return used
}

// mapped asks about a file in the memory of a program. area are its addresses there, and self
// is set for the program itself.
func mapped(proc, area, path string, self bool) (Open, bool) {
	// The link of the addresses leads to the file even when it was deleted. It is for root.
	from, to, _ := strings.Cut(area, "-")
	link := proc + "/map_files/" + strings.TrimLeft(from, "0") + "-" + strings.TrimLeft(to, "0")
	if o, ok := open(unix.AT_FDCWD, link, path); ok {
		return o, true
	}
	if self {
		return open(unix.AT_FDCWD, proc+"/exe", path)
	}
	// By its path, as the program sees it. One that was deleted has none.
	return open(unix.AT_FDCWD, proc+"/root"+path, path)
}

// holding is the mount that has a path: the one mounted deepest.
func holding(table map[int]mounts.Mount, path string) (found mounts.Mount, ok bool) {
	for _, m := range table {
		if m.Holds(path) && (!ok || len(m.Point) > len(found.Point) || len(m.Point) == len(found.Point) && m.ID > found.ID) {
			found, ok = m, true
		}
	}
	return found, ok
}

// Loops are the files that are used as disks: an image that is mounted, such as each snap. The
// kernel holds them open, and no program. The key is the name of the disk.
func Loops() map[string]string { return loopsIn("/sys/block") }

// loopsIn looks in the folder with the disks.
func loopsIn(dir string) map[string]string {
	found := map[string]string{}
	names, _ := list(dir)
	for _, name := range names {
		if !strings.HasPrefix(name, "loop") {
			continue
		}
		if b, err := os.ReadFile(dir + "/" + name + "/loop/backing_file"); err == nil {
			found[name] = strings.TrimSuffix(string(b), "\n")
		}
	}
	return found
}
