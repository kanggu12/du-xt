//go:build linux

// Package reference measures folders in a slow and simple way, for the tests to
// compare duxt with. It lists every file first and computes each folder from
// the whole list. It shares no code with duxt, and its results are checked
// against GNU du.
//
// It can also make the mistakes that disk usage tools have made, which shows
// whether a test would notice them.
package reference

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Options are what can be asked for, the same for every tool compared.
type Options struct {
	// OneFilesystem leaves out what other filesystems mounted inside hold.
	OneFilesystem bool
	// Exclude leaves out files and folders that match a shell pattern: the whole
	// path as it was given, or any part of it after a slash.
	Exclude []string
}

// Faults are mistakes to make on purpose.
type Faults struct {
	// SkipTopFiles forgets the files that sit directly in the folder asked
	// about, as a tool that only starts one scan per subfolder does.
	SkipTopFiles bool
	// LinksPerChild remembers hard links within each subfolder only, so a file
	// linked from two of them counts twice.
	LinksPerChild bool
	// CrossMounts goes into other filesystems although told not to.
	CrossMounts bool
	// CrossTopMounts does so only for a mount right below the top. A tool that
	// starts one scan per subfolder makes this mistake, because each scan stays
	// on the filesystem it starts on.
	CrossTopMounts bool
	// RunPatterns puts the exclude patterns into a shell command.
	RunPatterns bool
	// SplitPatterns takes the words of an exclude pattern as patterns of their
	// own, as an unquoted shell variable does.
	SplitPatterns bool
	// NamesOnly compares an exclude pattern with the name alone.
	NamesOnly bool
	// CutNames ends a name at a line break, as output read line by line does.
	CutNames bool
	// LengthAsDisk takes a file's length for the room it takes.
	LengthAsDisk bool
	// FollowLinks measures what a symbolic link points at.
	FollowLinks bool
	// HideErrors reports a complete scan although part of it could not be read.
	HideErrors bool
	// FreedWithLinks counts a file as freed although a link outside keeps it.
	FreedWithLinks bool
	// PathLimit gives up on paths longer than one system call takes.
	PathLimit bool
	// Circles goes into a folder that a mount shows once more below itself.
	Circles bool
}

// Sizes is what a folder measures.
type Sizes struct {
	// Disk is the room on the disk, each file once however many links to it
	// the folder holds: what `du -s` says of this folder alone.
	Disk int64
	// Apparent is the length of the files and symbolic links.
	Apparent int64
	// Freed is what removing the folder gives back: Disk without the files
	// that a link somewhere else keeps.
	Freed int64
	// Inodes is the number of files and folders, each file once.
	Inodes int64
}

// Result is a whole measurement.
type Result struct {
	// Folders has every folder by its path from the top; the top is ".".
	Folders map[string]Sizes
	// Complete is false when something could not be read.
	Complete bool
}

// entry is one name found in the tree. A file with two links is two entries.
type entry struct {
	path     string // from the top, "." for the top itself
	dir      bool
	id       [2]uint64 // device and inode: what makes two names one file
	links    uint64
	disk     int64
	length   int64
	topChild string // the subfolder of the top it is under
	// born and written are when it was made, or 0 where that is not recorded,
	// and when its data last changed. Only Grew asks for them.
	born, written int64
	// uid and gid are its owner and group.
	uid, gid uint32
}

// Measure lists the folder and works out every size.
func Measure(top string, o Options, f Faults) (Result, error) {
	l := lister{o: o, f: f, top: top}
	if f.SplitPatterns {
		l.o.Exclude = strings.Fields(strings.Join(o.Exclude, " "))
	}
	if f.RunPatterns {
		for _, p := range o.Exclude {
			// Run beside the folder measured, where the tests start duxt as
			// well. The result of the command does not matter.
			cmd := exec.Command("sh", "-c", "true --exclude="+p)
			cmd.Dir = filepath.Dir(top)
			_ = cmd.Run()
		}
	}
	if err := l.list(top); err != nil {
		return Result{}, err
	}
	res := Result{Folders: map[string]Sizes{}, Complete: !l.refused || f.HideErrors}
	for _, e := range l.found {
		// A file given as the top has one entry, for itself.
		if e.dir || e.path == "." {
			res.Folders[name(e.path, f)] = l.sizes(e.path)
		}
	}
	return res, nil
}

// name is a path as the faulty output would give it.
func name(p string, f Faults) string {
	if f.CutNames {
		p, _, _ = strings.Cut(p, "\n")
	}
	return p
}

// sizes adds up one folder. It goes through the whole list for every folder,
// which is slow but simple.
func (l *lister) sizes(dir string) Sizes {
	var s Sizes
	// How many names each file has inside this folder.
	inside := map[[2]uint64]uint64{}
	type once struct {
		id    [2]uint64
		child string
	}
	seen := map[once]bool{}
	for _, e := range l.found {
		if !under(e.path, dir) {
			continue
		}
		if l.f.SkipTopFiles && dir == "." && !e.dir && !strings.Contains(e.path, "/") && e.path != "." {
			continue
		}
		inside[e.id]++
		k := once{id: e.id}
		if l.f.LinksPerChild {
			k.child = e.topChild
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		s.Inodes++
		disk := e.disk
		if l.f.LengthAsDisk {
			disk = e.length
		}
		s.Disk += disk
		// A folder's own length depends on the filesystem. GNU du leaves it out
		// since 9.2.
		if !e.dir {
			s.Apparent += e.length
		}
	}
	// Freed needs the number of names inside, counted above.
	freed := map[[2]uint64]bool{}
	for _, e := range l.found {
		if !under(e.path, dir) || freed[e.id] {
			continue
		}
		// A folder's link count is the number of its subfolders, so it says
		// nothing about names outside.
		if e.dir || inside[e.id] >= e.links || l.f.FreedWithLinks {
			freed[e.id] = true
			s.Freed += e.disk
		}
	}
	return s
}

// under reports whether p is dir or below it.
func under(p, dir string) bool {
	return dir == "." || p == dir || strings.HasPrefix(p, dir+"/")
}

// lister walks the tree and keeps every entry.
type lister struct {
	o       Options
	f       Faults
	top     string
	times   bool
	device  uint64
	found   []entry
	refused bool
	inside  bool // in another filesystem a fault let in
	// patterns are o.Exclude, translated when the first is needed.
	patterns []*regexp.Regexp
	// above are the folders on the way to the one being listed.
	above [][2]uint64
}

// list starts at the top. It returns an error only when the top is not there.
// What cannot be opened is recorded in refused.
func (l *lister) list(top string) error {
	fi, err := os.Lstat(top)
	if err != nil {
		return err
	}
	l.device = uint64(fi.Sys().(*syscall.Stat_t).Dev)
	if !fi.IsDir() {
		l.add(".", fi)
		return nil
	}
	// os.Root opens one path element at a time, so depth has no limit.
	root, err := os.OpenRoot(top)
	if err != nil {
		l.add(".", fi)
		l.refused = true
		return nil
	}
	defer root.Close()
	l.folder(root, ".", fi)
	return nil
}

// add keeps one entry.
func (l *lister) add(p string, fi os.FileInfo) {
	st := fi.Sys().(*syscall.Stat_t)
	first, _, _ := strings.Cut(p, "/")
	e := entry{
		path: p, dir: fi.IsDir(),
		id:    [2]uint64{uint64(st.Dev), st.Ino},
		links: uint64(st.Nlink),
		// st_blocks counts 512 bytes on every filesystem.
		disk:     st.Blocks * 512,
		length:   length(fi),
		topChild: first,
		uid:      st.Uid,
		gid:      st.Gid,
	}
	if l.times {
		e.born, e.written = times(filepath.Join(l.top, p))
	}
	l.found = append(l.found, e)
}

// times asks when a file was made and last written. os.Stat knows only the
// second. Where the birth is not recorded, a change of the file's information
// counts as a write: a file unpacked with an old time of writing changed it.
func times(p string) (born, written int64) {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, p, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME|unix.STATX_MTIME|unix.STATX_CTIME, &st) != nil {
		return 0, 0
	}
	ns := func(t unix.StatxTimestamp) int64 { return t.Sec*1e9 + int64(t.Nsec) }
	if st.Mask&unix.STATX_BTIME == 0 {
		return 0, max(ns(st.Mtime), ns(st.Ctime))
	}
	return ns(st.Btime), ns(st.Mtime)
}

// Growth is how much of a folder is newer than a moment.
type Growth struct {
	// New is the space of the files and folders made after it.
	New int64
	// Written is the space of older files written after it, and of files whose
	// birth is not recorded.
	Written int64
}

// Grew lists the folder and works out, for each folder, the growth since a
// moment from the times of every file in it. complete is false when something
// could not be read.
func Grew(top string, o Options, since time.Time) (folders map[string]Growth, complete bool, err error) {
	l := lister{o: o, top: top, times: true}
	if err := l.list(top); err != nil {
		return nil, false, err
	}
	at := since.UnixNano()
	folders = map[string]Growth{}
	for _, f := range l.found {
		if !f.dir && f.path != "." {
			continue
		}
		// Every file below once, with the folder itself.
		var g Growth
		seen := map[[2]uint64]bool{}
		for _, e := range l.found {
			if !under(e.path, f.path) || seen[e.id] {
				continue
			}
			seen[e.id] = true
			switch {
			case max(e.born, e.written) < at:
			case e.born != 0 && e.born >= at:
				g.New += e.disk
			default:
				g.Written += e.disk
			}
		}
		folders[f.path] = g
	}
	return folders, !l.refused, nil
}

// Owners lists the folder and adds up what each owner has, or each group: every
// file once, however many names it has.
func Owners(top string, o Options, group bool) (owners map[uint32]Sizes, complete bool, err error) {
	l := lister{o: o, top: top}
	if err := l.list(top); err != nil {
		return nil, false, err
	}
	owners = map[uint32]Sizes{}
	seen := map[[2]uint64]bool{}
	for _, e := range l.found {
		if seen[e.id] {
			continue
		}
		seen[e.id] = true
		id := e.uid
		if group {
			id = e.gid
		}
		s := owners[id]
		s.Disk += e.disk
		s.Apparent += e.length
		s.Inodes++
		owners[id] = s
	}
	return owners, !l.refused, nil
}

// length is the size of a file's data or of a symbolic link's target. Devices
// and pipes count as 0, whatever size they report.
func length(fi os.FileInfo) int64 {
	if fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		return fi.Size()
	}
	return 0
}

// folder adds a folder and everything in it.
func (l *lister) folder(parent *os.Root, p string, fi os.FileInfo) {
	st := fi.Sys().(*syscall.Stat_t)
	id := [2]uint64{uint64(st.Dev), st.Ino}
	// GNU du leaves out a folder that is one of those it is in.
	if slices.Contains(l.above, id) && !l.f.Circles {
		return
	}
	l.above = append(l.above, id)
	defer func() { l.above = l.above[:len(l.above)-1] }()
	l.add(p, fi)
	root := parent
	if p != "." {
		// Opened from its parent by name, not by the path from the top.
		sub, err := parent.OpenRoot(path.Base(p))
		if err != nil {
			l.refused = true
			return
		}
		defer sub.Close()
		root = sub
	}
	d, err := root.Open(".")
	if err != nil {
		l.refused = true
		return
	}
	names, err := d.Readdirnames(-1)
	d.Close()
	if err != nil {
		l.refused = true
	}
	slices.Sort(names)
	for _, n := range names {
		q := path.Join(p, n)
		if l.excluded(q) {
			continue
		}
		if l.f.PathLimit && len(q) > 4000 {
			continue
		}
		stat := root.Lstat
		if l.f.FollowLinks {
			stat = func(n string) (os.FileInfo, error) { return os.Stat(filepath.Join(l.top, p, n)) }
		}
		fi, err := stat(n)
		if err != nil {
			l.refused = l.refused || !l.f.FollowLinks
			continue
		}
		if other := uint64(fi.Sys().(*syscall.Stat_t).Dev) != l.device; other && l.o.OneFilesystem {
			// Below a mount that a fault let in, everything counts.
			in := l.f.CrossMounts || (l.f.CrossTopMounts && (p == "." || l.inside))
			if !in {
				continue
			}
			before := l.inside
			l.inside = true
			l.enter(root, q, fi)
			l.inside = before
			continue
		}
		l.enter(root, q, fi)
	}
}

// enter adds one name found in root, and what is in it if it is a folder.
func (l *lister) enter(root *os.Root, p string, fi os.FileInfo) {
	// A followed link to a folder is not entered, because it can point back up.
	if fi.IsDir() && !l.f.FollowLinks {
		l.folder(root, p, fi)
		return
	}
	l.add(p, fi)
}

// excluded matches a path from the top against the patterns.
func (l *lister) excluded(p string) bool {
	if l.patterns == nil {
		for _, pattern := range l.o.Exclude {
			l.patterns = append(l.patterns, translated(pattern))
		}
	}
	if l.f.NamesOnly {
		p = path.Base(p)
	}
	// With "/" in front, the text after any slash is the whole path and each
	// part of it. The path of the top is left out: the tests give it a name that
	// no pattern has.
	return slices.ContainsFunc(l.patterns, func(r *regexp.Regexp) bool { return r.MatchString("/" + p) })
}

// translated is a shell pattern as a regular expression for a path with "/" in
// front. It knows the signs that the tests use, with their meaning in du, where
// "*" and "?" also stand for a slash.
func translated(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?s)/")
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			set := pattern[i+1 : i+1+end]
			if rest, not := strings.CutPrefix(set, "!"); not {
				set = "^" + rest
			}
			b.WriteString("[" + set + "]")
			i += 1 + end
		case '\\':
			i++
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return regexp.MustCompile(b.String() + "$")
}
