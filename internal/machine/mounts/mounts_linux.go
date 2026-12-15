package mounts

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Find tells which filesystem holds path.
func Find(path string) (Disk, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return Disk{}, fmt.Errorf("%s: %w", path, err)
	}
	d := Disk{Path: path, Dev: st.Dev}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Disk{}, err
	}
	if real, err = filepath.Abs(real); err != nil {
		return Disk{}, err
	}
	lines, err := table("/proc/self/mountinfo")
	if err != nil {
		// Without the table the numbers are still right, only unnamed.
		return d, nil
	}
	best := -1
	for _, m := range lines {
		if m.dev == d.Dev && within(real, m.point) && len(m.point) >= best {
			// A later mount on the same point hides the earlier one.
			best = len(m.point)
			d.Mount, d.Source, d.Type = m.point, m.source, m.kind
		}
	}
	for _, m := range lines {
		upper, ok := m.option("upperdir")
		if m.kind != "overlay" || !ok {
			continue
		}
		// A container writes its changes into the upper folder.
		var up unix.Stat_t
		if unix.Stat(unescape(upper), &up) == nil && up.Dev == d.Dev {
			d.Overlays = append(d.Overlays, Overlay{Dev: m.dev, Merged: m.point, Upper: unescape(upper)})
		}
	}
	return d, nil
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

// line is one line of the mount table.
type line struct {
	dev                 uint64
	point, source, kind string
	options             string
}

// option is the value of one of the filesystem's options.
func (l line) option(name string) (string, bool) {
	for o := range strings.SplitSeq(l.options, ",") {
		if v, ok := strings.CutPrefix(o, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// table reads /proc/self/mountinfo: "36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 -
// ext3 /dev/root rw,errors=continue".
func table(path string) ([]line, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []line
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		before, after, ok := strings.Cut(s.Text(), " - ")
		fields, rest := strings.Fields(before), strings.Fields(after)
		if !ok || len(fields) < 5 || len(rest) < 3 {
			continue
		}
		major, minor, ok := strings.Cut(fields[2], ":")
		ma, err1 := strconv.ParseUint(major, 10, 32)
		mi, err2 := strconv.ParseUint(minor, 10, 32)
		if !ok || err1 != nil || err2 != nil {
			continue
		}
		lines = append(lines, line{
			dev:   unix.Mkdev(uint32(ma), uint32(mi)),
			point: unescape(fields[4]), kind: rest[0], source: unescape(rest[1]), options: rest[2],
		})
	}
	return lines, s.Err()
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

// within reports whether path is point or below it.
func within(path, point string) bool {
	return point == "/" || path == point || strings.HasPrefix(path, point+"/")
}
