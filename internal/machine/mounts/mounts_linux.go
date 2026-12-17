package mounts

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Find tells which filesystem holds path.
func Find(path string) (Disk, error) {
	dev, id, err := identify(path)
	if err != nil {
		return Disk{}, &fs.PathError{Op: "statx", Path: path, Err: err}
	}
	d := Disk{Path: path, FS: dev}
	real, err := resolved(path)
	if err != nil {
		return Disk{}, err
	}
	table, err := Table("self")
	if err != nil {
		// Without the table the numbers are still right, only unnamed.
		return d, nil
	}
	here, ok := holding(table, real, dev, id)
	if !ok {
		return d, nil
	}
	d.FS, d.Mount, d.Source, d.Type = here.FS, here.Point, here.Source, here.Type
	// The one that path is on comes first: it is the one that people know the
	// files by.
	d.Mounts = []Mount{here}
	whole := here
	for _, m := range table {
		if m.FS != d.FS || m == here {
			continue
		}
		d.Mounts = append(d.Mounts, m)
		if len(m.Root) < len(whole.Root) {
			// Something else can be mounted over it.
			if _, id, err := identify(m.Point); err == nil && id == m.ID {
				whole = m
			}
		}
	}
	d.Whole = whole.Point
	for _, m := range table {
		upper, ok := m.option("upperdir")
		if m.Type != "overlay" || !ok {
			continue
		}
		// A container writes its changes into the upper folder.
		upper = unescape(upper)
		if dev, id, err := identify(upper); err == nil {
			if on, ok := holding(table, upper, dev, id); ok && on.FS == d.FS {
				d.Overlays = append(d.Overlays, Overlay{FS: m.FS, Merged: m.Point, Upper: upper})
			}
		}
	}
	return d, nil
}

// identify asks for the device of a file, and for the mount it is on. id is 0 where the
// kernel does not tell, before Linux 5.8.
func identify(path string) (dev uint64, id int, err error) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_INO|unix.STATX_MNT_ID, &st); err != nil {
		// There is no statx before Linux 4.11, nor in some containers.
		var old unix.Stat_t
		if err := unix.Stat(path, &old); err != nil {
			return 0, 0, err
		}
		return uint64(old.Dev), 0, nil
	}
	if st.Mask&unix.STATX_MNT_ID != 0 {
		id = int(st.Mnt_id)
	}
	return unix.Mkdev(st.Dev_major, st.Dev_minor), id, nil
}

// holding finds the mount that has a path: by its number, or by the path and the device.
func holding(table []Mount, path string, dev uint64, id int) (found Mount, ok bool) {
	for _, m := range table {
		if id != 0 && m.ID == id {
			return m, true
		}
		// A later mount on the same point hides the earlier one.
		if m.FS == dev && within(path, m.Point) && (!ok || len(m.Point) >= len(found.Point)) {
			found, ok = m, true
		}
	}
	return found, ok
}

// Usage is how full the filesystem is now.
func (d Disk) Usage() (Usage, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(d.Path, &st); err != nil {
		return Usage{}, err
	}
	// The sizes are 32 bits wide on a 32-bit machine and 64 on others, so
	// they are widened before they multiply the counts.
	block := int64(st.Frsize)
	if block == 0 {
		block = int64(st.Bsize)
	}
	// Free is what an ordinary user can still write. Space kept for root is in
	// neither number.
	return Usage{Used: int64(st.Blocks-st.Bfree) * block, Free: int64(st.Bavail) * block, Size: int64(st.Blocks) * block}, nil
}

// Table reads the mounts that a program sees, given by its number in /proc or "self".
// The points are below its own root.
func Table(pid string) ([]Mount, error) {
	list, _, err := table("/proc/" + pid + "/mountinfo")
	return list, err
}

// Whole is the table of this program for those who may not miss a mount: it is an error when
// one cannot be read.
func Whole() ([]Mount, error) { return whole("/proc/self/mountinfo") }

// whole is Whole of a file.
func whole(path string) ([]Mount, error) {
	list, odd, err := table(path)
	if err == nil && odd != "" {
		err = fmt.Errorf("a mount that cannot be read: %q", odd)
	}
	return list, err
}

// table reads a mountinfo file: "36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3
// /dev/root rw,errors=continue". odd is a line that is something else, if there is one.
func table(path string) (lines []Mount, odd string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		before, after, ok := strings.Cut(s.Text(), " - ")
		// One space is between two fields, and one can be empty: a filesystem can be mounted
		// with no name for what it is on. Other kinds of spaces are part of a name.
		fields, rest := strings.Split(before, " "), strings.SplitN(after, " ", 3)
		if !ok || len(fields) < 5 || len(rest) < 3 {
			odd = s.Text()
			continue
		}
		id, err := strconv.Atoi(fields[0])
		// The mount it is on: the first one is on itself, or on one this table does not have.
		parent, err3 := strconv.Atoi(fields[1])
		major, minor, ok := strings.Cut(fields[2], ":")
		ma, err1 := strconv.ParseUint(major, 10, 32)
		mi, err2 := strconv.ParseUint(minor, 10, 32)
		if !ok || err != nil || err1 != nil || err2 != nil || err3 != nil {
			odd = s.Text()
			continue
		}
		lines = append(lines, Mount{
			ID: id, Parent: parent, FS: unix.Mkdev(uint32(ma), uint32(mi)),
			Root: unescape(fields[3]), Point: unescape(fields[4]),
			Type: rest[0], Source: unescape(rest[1]), options: rest[2],
		})
	}
	return lines, odd, s.Err()
}

// unescape turns \040 back into a space, as the table writes spaces and other
// signs in paths.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// repeats are the tables that Repeated read lately: a command can be given thousands of
// folders.
var repeats struct {
	sync.Mutex
	table []Mount
	at    time.Time
}

// Repeated reports whether a filesystem is mounted at more than one place in a folder, with
// the one that holds the folder: the same files can be found there twice. loop is whether a folder
// can be found below itself, which is so where nothing tells what is mounted as well.
func Repeated(path string) (twice, loop bool) {
	repeats.Lock()
	defer repeats.Unlock()
	if time.Since(repeats.at) > time.Second {
		table, err := Table("self")
		if err != nil {
			return false, true
		}
		repeats.table, repeats.at = table, time.Now()
	}
	real, err := resolved(path)
	if err != nil {
		return false, true
	}
	return repeated(repeats.table, real)
}

// own are the filesystems of a disk, of memory and of the kernel, which have each folder in one
// place. What another program answers for, such as FUSE, CIFS and 9p, can have anything in it: this
// computer's own folders with that mount among them, for one.
var own = map[string]bool{
	"bcachefs": true, "btrfs": true, "ext2": true, "ext3": true, "ext4": true, "f2fs": true,
	"overlay": true, "ramfs": true, "tmpfs": true, "xfs": true, "zfs": true,
	"erofs": true, "exfat": true, "iso9660": true, "ntfs3": true, "squashfs": true, "vfat": true,
	"binfmt_misc": true, "bpf": true, "cgroup": true, "cgroup2": true, "configfs": true,
	"debugfs": true, "devpts": true, "devtmpfs": true, "efivarfs": true, "fusectl": true,
	"hugetlbfs": true, "mqueue": true, "nsfs": true, "proc": true, "pstore": true,
	"securityfs": true, "selinuxfs": true, "sysfs": true, "tracefs": true,
}

// repeated is Repeated for a table.
func repeated(table []Mount, path string) (twice, loop bool) {
	in := map[uint64]int{}
	var holds Mount
	for _, m := range table {
		switch {
		case m.Point != path && within(m.Point, path):
			in[m.FS]++
			loop = loop || !own[m.Type]
		case within(path, m.Point) && len(m.Point) >= len(holds.Point):
			holds = m
		}
	}
	if holds.Point != "" {
		in[holds.FS]++
	}
	for _, n := range in {
		twice = twice || n > 1
	}
	return twice, loop || twice || !own[holds.Type]
}

// gpfs is the number that statfs gives for IBM Storage Scale, once called GPFS.
const gpfs = 0x47504653

// Archive reports whether the filesystem of a path keeps files on tape as well, as GPFS
// does with IBM Storage Archive: a file there can take less space on the disk than its
// length.
func Archive(path string) bool {
	var st unix.Statfs_t
	return unix.Statfs(path, &st) == nil && int64(st.Type) == gpfs
}

// ArchiveBelow reports whether GPFS is mounted somewhere below a folder, where a scan that
// goes on to other filesystems reaches it.
func ArchiveBelow(path string) bool {
	table, err := Table("self")
	if err != nil {
		return false
	}
	real, err := resolved(path)
	return err == nil && archiveBelow(table, real)
}

// Archives are the numbers of the GPFS filesystems mounted here, as stat gives them for
// their files.
func Archives() []uint64 {
	table, err := Table("self")
	if err != nil {
		return nil
	}
	var list []uint64
	for _, m := range table {
		if m.Type == "gpfs" && !slices.Contains(list, m.FS) {
			list = append(list, m.FS)
		}
	}
	return list
}

// archiveBelow is ArchiveBelow for a table, which calls GPFS by its old name.
func archiveBelow(table []Mount, path string) bool {
	return slices.ContainsFunc(table, func(m Mount) bool { return m.Type == "gpfs" && m.Point != path && within(m.Point, path) })
}
