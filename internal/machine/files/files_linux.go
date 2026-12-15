package files

import (
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Top is the folder or file asked about.
type Top struct {
	// Entry is its own size.
	Entry tree.Entry
	// Refused is why the folder could not be opened.
	Refused error

	opts Options
	// fd is the open folder, or -1.
	fd int
	// noStatx and noOpenat2 are set where the system does not have these calls:
	// Linux before 4.11 and 5.6, and containers that do not allow them. Several
	// readers can find out about openat2 at the same time.
	noStatx   bool
	noOpenat2 atomic.Bool
}

// Open measures the folder or file at path. It returns an error when there is
// nothing to measure.
func Open(path string, o Options) (*Top, error) {
	t := &Top{opts: o, fd: -1}
	flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC
	nofollow := unix.AT_SYMLINK_NOFOLLOW
	if o.Follow {
		nofollow = 0
	} else {
		flags |= unix.O_NOFOLLOW
	}
	fd, refused := retry(func() (int, error) { return unix.Open(path, flags, 0) })
	r := Reader{top: t}
	var err error
	if refused == nil {
		t.fd = fd
		// Measured through the open folder, so that both are the same one even
		// if the path leads elsewhere by now.
		err = r.probe(fd, "", unix.AT_EMPTY_PATH)
	} else {
		err = r.probe(unix.AT_FDCWD, path, nofollow)
	}
	if err != nil {
		t.Close()
		return nil, err
	}
	t.Entry = r.entry()
	if t.Entry.Folder {
		t.Refused = refused
	}
	return t, nil
}

// Close releases the folder.
func (t *Top) Close() {
	if t.fd >= 0 {
		unix.Close(t.fd)
	}
	t.fd = -1
}

// missing reports whether a system call is not available. Containers answer EPERM
// for a call that their filter does not know.
func missing(err error) bool { return err == unix.ENOSYS || err == unix.EPERM }

// retry repeats a call that a signal interrupted. Go uses signals of its own, so
// this happens at any time on a network filesystem.
func retry(call func() (int, error)) (n int, err error) {
	for {
		if n, err = call(); err != unix.EINTR {
			return n, err
		}
	}
}

// step opens path from an open folder without following any symbolic link. Links
// are refused in every part of the path, so nobody can lead a running scan out
// of the folder by replacing a part with a link.
func (t *Top) step(at int, path string, flags int) (int, error) {
	flags |= unix.O_DIRECTORY | unix.O_CLOEXEC
	return retry(func() (int, error) {
		if t.noOpenat2.Load() {
			return unix.Openat(at, path, flags|unix.O_NOFOLLOW, 0)
		}
		return unix.Openat2(at, path, &unix.OpenHow{Flags: uint64(flags), Resolve: unix.RESOLVE_NO_SYMLINKS})
	})
}

// cut splits off as much of a path as one call can take. The rest is empty when
// that is all of it.
func (t *Top) cut(path string) (piece, rest string) {
	// O_NOFOLLOW covers only the last part, so without openat2 each part is
	// opened on its own.
	if t.noOpenat2.Load() {
		piece, rest, _ = strings.Cut(path, "/")
		return piece, rest
	}
	// The limit includes a zero byte at the end.
	if len(path) < unix.PathMax {
		return path, ""
	}
	at := strings.LastIndexByte(path[:unix.PathMax], '/')
	return path[:at], path[at+1:]
}

// open opens a folder by its path from the top.
func (t *Top) open(path string) (int, error) {
	if path == "" {
		// Not t.fd itself: an open folder remembers how far it was read.
		return retry(func() (int, error) { return unix.Openat(t.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0) })
	}
	at := t.fd
	for {
		piece, rest := t.cut(path)
		flags := unix.O_RDONLY
		if rest != "" {
			// Only passed through, which takes fewer rights than reading.
			flags = unix.O_PATH
		}
		fd, err := t.step(at, piece, flags)
		// The first folder below the top shows whether there is an openat2.
		if missing(err) && !t.noOpenat2.Load() {
			t.noOpenat2.Store(true)
			continue
		}
		if at != t.fd {
			unix.Close(at)
		}
		if err != nil || rest == "" {
			return fd, err
		}
		at, path = fd, rest
	}
}

// Reader reads folders below a top. Each goroutine needs one of its own.
type Reader struct {
	top *Top
	// buf receives the names of a folder, part by part.
	buf *buffer
	// info is the answer about the last name. It is kept here because a new one
	// for every file would be most of what the program allocates.
	info unix.Statx_t
	old  unix.Stat_t
}

// buffer is room for the names of one getdents64 call.
type buffer [64 << 10]byte

// buffers are the buffers of readers that are done. A command can be given
// thousands of folders, and each has readers of its own.
var buffers = sync.Pool{New: func() any { return new(buffer) }}

// Reader makes a reader. Call its Close after the last folder.
func (t *Top) Reader() *Reader { return &Reader{top: t, buf: buffers.Get().(*buffer)} }

// Close gives the buffer to the next reader.
func (r *Reader) Close() {
	buffers.Put(r.buf)
	r.buf = nil
}

// Offsets in struct linux_dirent64.
const (
	direntSize = 16
	direntType = 18
	direntName = 19
)

// Read calls each for every name in the folder at path, which is from the top and
// empty for the top itself. skip may be nil. An error means that the folder could
// not be read, or not to its end.
//
// What is deleted during the scan is left out and is no error.
func (r *Reader) Read(path string, skip Skip, each Each) error {
	fd, err := r.top.open(path)
	if gone(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if r.top.opts.OneFilesystem {
		// Opening a folder can mount a filesystem on it.
		if err := r.stat(fd, "", unix.AT_EMPTY_PATH); err != nil {
			return err
		}
		if r.entry().Dev != r.top.Entry.Dev {
			return nil
		}
	}
	for {
		n, err := retry(func() (int, error) { return unix.Getdents(fd, r.buf[:]) })
		if gone(err) || (n == 0 && err == nil) {
			return nil
		}
		if err != nil {
			return err
		}
		for rest := r.buf[:n]; len(rest) > 0; {
			size := binary.NativeEndian.Uint16(rest[direntSize:])
			if !r.name(fd, rest[:size], skip, each) {
				return nil
			}
			rest = rest[size:]
		}
	}
}

// gone reports whether an error means that the folder or file was deleted, or
// replaced by something else, after its name was read.
func gone(err error) bool { return err == unix.ENOENT || err == unix.ENOTDIR }

// name measures one name in the folder fd and passes it on. d is its entry in the
// folder. It returns false when each does.
func (r *Reader) name(fd int, d []byte, skip Skip, each Each) bool {
	name := d[direntName:]
	end := 0
	for name[end] != 0 {
		end++
	}
	name = name[:end]
	if string(name) == "." || string(name) == ".." || (skip != nil && skip(name)) {
		return true
	}
	err := r.measure(fd, name)
	if gone(err) {
		return true
	}
	if err != nil {
		return each(tree.Entry{Name: name, Folder: d[direntType] == unix.DT_DIR}, err)
	}
	e := r.entry()
	e.Name = name
	if r.top.opts.OneFilesystem && e.Dev != r.top.Entry.Dev {
		return true
	}
	return each(e, nil)
}

// wanted are the parts of a file's information that Entry needs. A network
// filesystem may have to ask its server for more, so the times are asked for
// only when they are needed. The owner and group come with the rest.
const (
	wanted = unix.STATX_TYPE | unix.STATX_NLINK | unix.STATX_INO | unix.STATX_SIZE | unix.STATX_BLOCKS | unix.STATX_UID | unix.STATX_GID
	times  = unix.STATX_BTIME | unix.STATX_MTIME | unix.STATX_CTIME
)

// wanted is what this top asks about each file.
func (t *Top) wanted() int {
	if t.opts.Times {
		return wanted | times
	}
	return wanted
}

// measure asks about one name in an open folder. name is followed by a zero byte
// in the buffer it is part of.
func (r *Reader) measure(fd int, name []byte) error {
	if r.top.noStatx {
		return r.stat(fd, string(name), unix.AT_SYMLINK_NOFOLLOW)
	}
	// The call itself and not unix.Statx, which copies the name every time.
	for {
		_, _, errno := unix.Syscall6(unix.SYS_STATX, uintptr(fd), uintptr(unsafe.Pointer(&name[0])),
			unix.AT_SYMLINK_NOFOLLOW|unix.AT_NO_AUTOMOUNT, uintptr(r.top.wanted()), uintptr(unsafe.Pointer(&r.info)), 0)
		switch errno {
		case 0:
			return nil
		case unix.EINTR:
			continue
		}
		return errno
	}
}

// probe is stat for the first call, which finds out whether there is a statx.
func (r *Reader) probe(fd int, path string, flags int) error {
	err := r.stat(fd, path, flags)
	if missing(err) {
		r.top.noStatx = true
		err = r.stat(fd, path, flags)
	}
	return err
}

// stat asks about a path, or with AT_EMPTY_PATH about fd itself.
func (r *Reader) stat(fd int, path string, flags int) error {
	_, err := retry(func() (int, error) {
		if r.top.noStatx {
			return 0, unix.Fstatat(fd, path, &r.old, flags|unix.AT_NO_AUTOMOUNT)
		}
		return 0, unix.Statx(fd, path, flags|unix.AT_NO_AUTOMOUNT, r.top.wanted(), &r.info)
	})
	return err
}

// entry is the last answer, without a name.
func (r *Reader) entry() tree.Entry {
	if r.top.noStatx {
		st := &r.old
		e := entry(uint32(st.Mode), uint64(st.Dev), st.Ino, uint64(st.Nlink), uint64(st.Size), uint64(st.Blocks))
		e.UID, e.GID = st.Uid, st.Gid
		// The older call has no birth time.
		if r.top.opts.Times {
			e.Written = max(st.Mtim.Nano(), st.Ctim.Nano())
		}
		return e
	}
	st := &r.info
	// Numbered as in the older call, so that both give the same entry.
	dev := unix.Mkdev(st.Dev_major, st.Dev_minor)
	e := entry(uint32(st.Mode), dev, st.Ino, uint64(st.Nlink), st.Size, st.Blocks)
	e.UID, e.GID = st.Uid, st.Gid
	if r.top.opts.Times {
		// Many filesystems do not keep the birth, and say so in the mask.
		if st.Mask&unix.STATX_BTIME != 0 {
			e.Born, e.Written = nanos(st.Btime), nanos(st.Mtime)
		} else {
			e.Written = max(nanos(st.Mtime), nanos(st.Ctime))
		}
	}
	return e
}

// nanos is a time of statx in nanoseconds since 1970. A time before that is
// taken as unknown: no file of interest is that old.
func nanos(t unix.StatxTimestamp) int64 {
	if t.Sec <= 0 || t.Sec > math.MaxInt64/1_000_000_000-1 {
		return 0
	}
	return t.Sec*1e9 + int64(t.Nsec)
}

// entry puts the numbers together.
func entry(mode uint32, dev, ino, links, size, blocks uint64) tree.Entry {
	e := tree.Entry{Dev: dev, Ino: ino, Links: links}
	switch mode & unix.S_IFMT {
	case unix.S_IFDIR:
		e.Folder = true
	case unix.S_IFREG, unix.S_IFLNK:
		e.Length = number(size)
	}
	// A block is 512 bytes here, whatever the filesystem uses.
	if blocks > math.MaxInt64/512 {
		e.Disk = -1
	} else {
		e.Disk = int64(blocks) * 512
	}
	return e
}

// number is n as a signed number, or -1 when it does not fit.
func number(n uint64) int64 {
	if n > math.MaxInt64 {
		return -1
	}
	return int64(n)
}

// Dated tells whether the filesystem of a folder records when its files were
// made: statx gives the time only where it does. A link is followed, to the
// folder it leads to, as the rest of doctor follows it.
func Dated(path string) (bool, error) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_NO_AUTOMOUNT, unix.STATX_BTIME, &st); err != nil {
		return false, err
	}
	return st.Mask&unix.STATX_BTIME != 0, nil
}
