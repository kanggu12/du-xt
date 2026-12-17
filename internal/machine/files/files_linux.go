package files

import (
	"encoding/binary"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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

	// Once says that no folder can be in it twice, as a mount can show one below itself. Set it
	// before the first Reader. The folders above each one are not gone through for that then.
	Once bool

	opts Options
	// fd is the open folder, or -1.
	fd int
	// noStatx and noOpenat2 are set where the system does not have these calls:
	// Linux before 4.11 and 5.6, and containers that do not allow them. Several
	// readers can find out about openat2 at the same time.
	noStatx   bool
	noOpenat2 atomic.Bool
	// searched is the time spent on looking for folders that had another name.
	searched atomic.Int64
	// stopped is set when the scan has to end.
	stopped atomic.Bool
	// busy is how many readers and helpers are at work. Helpers only come while
	// there are fewer than Options.Readers.
	busy atomic.Int32
	// most is how many may be at work instead, or 0.
	most atomic.Int32
	// room is how many more folders can be kept open now, and later how many
	// more once there are numbers for them. grown is set when grow was started,
	// and opened is when the top was.
	room   atomic.Int64
	later  int64
	grown  atomic.Bool
	opened time.Time
}

// Folder is a folder that was read. Those in it are opened from it by their names, so
// that they are found when it, or a folder above it, gets another name in the
// meantime. A path from the top would lead nowhere then.
type Folder struct {
	top *Top
	in  *Folder
	// file says which folder it is, and first whether it is the top.
	file  tree.File
	first bool
	// fd is the open folder. It is -1 when there was no room to keep it, and for
	// the top, which is open for the whole scan as it is.
	fd int
	// left is how many of the folders in it are still to be opened.
	left atomic.Int32
	// elsewhere is how many names in it were left out with Options.OneFilesystem, and at the
	// first of them.
	elsewhere int
	at        string
	// fixed is set when nothing in it can be deleted by this user, and owned when only what
	// belongs to this user can, as in /tmp.
	fixed, owned bool
}

// Fixed reports whether this user can delete nothing that is right in the folder, with
// Options.Rights: names belong to the folder that has them.
func (f *Folder) Fixed() bool { return f != nil && f.fixed }

// Elsewhere is how many names in the folder are places where another filesystem is mounted,
// and were left out for that, and the first of them.
func (f *Folder) Elsewhere() (n int, first string) {
	if f == nil {
		return 0, ""
	}
	return f.elsewhere, f.at
}

// maxKept is the most folders that are kept open, however many files a program may
// have open. fewKept is how many fit beside the readers in the 64 that a program
// starts with. For more, the kernel has to wait for every processor, which takes
// longer than most scans.
const (
	maxKept = 8192
	fewKept = 32
)

// reservedFiles is what else a program has open: its input and output, what the Go runtime
// needs, and the files of whoever runs the scan.
const reservedFiles = 16

// shortScan is how long a scan has run before it makes room for more. A program waits
// at its end for the kernel to be done, so a short scan would take twice as long.
const shortScan = 100 * time.Millisecond

// Keep says that n of the folders in it are still to be read. Each of them has to be
// read, or given to Leave. It is called once, after Read.
func (f *Folder) Keep(n int) {
	if f == nil || f.fd < 0 {
		return
	}
	if n > 0 && !f.first {
		if f.top.room.Add(-1) >= 0 {
			f.left.Store(int32(n))
			return
		}
		f.top.room.Add(1)
		f.top.grow(f.fd)
	}
	unix.Close(f.fd)
	f.fd = -1
}

// grow makes room for more folders, once, beside the scan. Until it is there, folders
// are opened by their paths. fd is any open file.
func (t *Top) grow(fd int) {
	if t.later == 0 || t.grown.Load() || time.Since(t.opened) < shortScan || t.grown.Swap(true) {
		return
	}
	// One of its own: fd is closed by the time this runs.
	fd, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return
	}
	go func() {
		defer unix.Close(fd)
		// A number above all that are needed: the table grows to it in one
		// step, and the readers go on meanwhile.
		high, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, int(t.later)+2*fewKept)
		if err != nil {
			return
		}
		unix.Close(high)
		t.room.Add(t.later)
	}()
}

// Leave says that a folder in it will not be read, or was opened.
func (f *Folder) Leave() {
	// Only one that is kept open counts them. The last closes it.
	if f != nil && f.fd >= 0 && f.left.Add(-1) == 0 {
		unix.Close(f.fd)
		f.top.room.Add(1)
	}
}

// holds reports whether a folder is this one or above it. A mount can show a folder
// once more below itself, and reading on would count it twice, as deep as the path
// can get.
func (f *Folder) holds(file tree.File) bool {
	for ; f != nil; f = f.in {
		if f.file == file {
			return true
		}
	}
	return false
}

// Open measures the folder or file at path. It returns an error when there is
// nothing to measure.
func Open(path string, o Options) (*Top, error) {
	t := &Top{opts: o, fd: -1, opened: time.Now()}
	timers()
	// A quarter of what the program may have open, when the readers have enough
	// besides: each has a folder open, and looks for another one in it.
	var limit unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_NOFILE, &limit) == nil {
		free := int64(min(limit.Cur, 1<<30)) - 2*int64(o.Readers) - reservedFiles
		all := max(min(free, int64(min(limit.Cur/4, maxKept))), 0)
		t.room.Store(min(all, fewKept))
		t.later = all - min(all, fewKept)
	}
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
	// A file given itself is left out as one in a folder would be: it counts nothing.
	t.Entry.Out = !t.Entry.Folder && t.Entry.Used > t.opts.Unused && t.opts.Unused != 0
	return t, nil
}

// Stop makes the readers come back soon, with ErrStopped from a large folder.
func (t *Top) Stop() { t.stopped.Store(true) }

// Most bounds how many readers and helpers are at work. 0 is Options.Readers again.
func (t *Top) Most(n int) { t.most.Store(int32(n)) }

// readers is how many may be at work now.
func (t *Top) readers() int {
	if n := int(t.most.Load()); n > 0 {
		return n
	}
	return max(t.opts.Readers, 1)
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

// timers makes the Go runtime open what it needs for timers, which it does at the first
// one. With no number left for that the program would end there.
var timers = sync.OnceFunc(func() { time.Sleep(time.Nanosecond) })

// opening repeats a call that opens a folder, also while the program has as many files open
// as it may: each reader closes its folder soon.
func opening(call func() (int, error)) (fd int, err error) {
	for wait := time.Millisecond; ; wait *= 2 {
		if fd, err = retry(call); err != unix.EMFILE && err != unix.ENFILE || wait > time.Second {
			return fd, err
		}
		time.Sleep(wait)
	}
}

// step opens path from an open folder without following any symbolic link. Links
// are refused in every part of the path, so nobody can lead a running scan out
// of the folder by replacing a part with a link.
func (t *Top) step(at int, path string, flags int) (int, error) {
	flags |= unix.O_DIRECTORY | unix.O_CLOEXEC
	return opening(func() (int, error) {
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

// enter opens a folder. fd is -1 without an error for one that was deleted after its name
// was read, or replaced by something else.
func (r *Reader) enter(at Place) (fd int, err error) {
	t := r.top
	if at.Path == "" {
		return t.open("")
	}
	if at.In == nil {
		return r.byPath(at)
	}
	// The folder it is in can be closed once this one is open.
	defer at.In.Leave()
	in := at.In.fd
	if at.In.first {
		in = t.fd
	}
	if in < 0 {
		return r.byPath(at)
	}
	// One name from an open folder. O_NOFOLLOW is enough for one part.
	fd, err = opening(func() (int, error) { return unix.Openat(in, at.Name, enterFlags, 0) })
	if ok, err := r.right(at, &fd, err); ok || err != nil {
		return fd, err
	}
	return r.search(in, at)
}

// enterFlags open a folder by its name in an open one.
const enterFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// right reports whether what was opened under a name is the folder whose name was read. By
// now another one can have the name: two that change places would be one counted twice and
// one left out. fd is closed and -1 when it is not the one. err is how the opening went,
// and comes back when it says something else than that the folder is not there.
func (r *Reader) right(at Place, fd *int, err error) (bool, error) {
	// ELOOP is a part of the path that is a link now.
	if gone(err) || err == unix.ELOOP {
		*fd = -1
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Some tests know only the path.
	if at.File == (tree.File{}) {
		return true, nil
	}
	if err = r.stat(*fd, "", unix.AT_EMPTY_PATH); err == nil {
		// On another device it is a filesystem that was mounted there, as opening
		// the folder can do.
		if f := r.entry().File(); f == at.File || f.Dev != at.File.Dev {
			return true, nil
		}
	}
	unix.Close(*fd)
	*fd = -1
	return false, err
}

// byPath opens a folder by its path from the top, for when there was no room to keep
// open the one it is in.
func (r *Reader) byPath(at Place) (int, error) {
	fd, err := r.top.open(at.Path)
	if ok, err := r.right(at, &fd, err); ok || err != nil {
		return fd, err
	}
	if at.In == nil {
		return -1, ErrMoved
	}
	// When the folder it is in is still where it was, then this one has another name
	// in it or is gone.
	in, err := r.top.open(strings.TrimSuffix(strings.TrimSuffix(at.Path, at.Name), "/"))
	if ok, err := r.right(Place{File: at.In.file}, &in, err); err != nil {
		return -1, err
	} else if !ok {
		if in, err = r.reach(at.In); err != nil {
			return -1, err
		}
	}
	defer unix.Close(in)
	return r.search(in, at)
}

// reach opens a folder that its path does not lead to any more, from the top down: each
// folder on the way is looked for in the one above by its inode number. One that is not
// there may be anywhere, and so may be what is in it.
func (r *Reader) reach(f *Folder) (int, error) {
	if f.first {
		return r.top.open("")
	}
	above, err := r.reach(f.in)
	if err != nil {
		return -1, err
	}
	defer unix.Close(above)
	fd, err := r.search(above, Place{File: f.file})
	if err == nil && fd < 0 {
		err = ErrMoved
	}
	return fd, err
}

// Limits of the time spent on looking for folders by their inode numbers. Every folder of a
// large one can be deleted while it is read, and looking through what is left for each of
// them would take longer than the scan.
const (
	searchFirst = 200 * time.Millisecond
	searchPart  = 4
)

// looks is how often a folder that is not in the list of a large one that changes is looked for.
// It would have to be renamed during each of them to be there all the same.
const looks = 5

// search opens a folder by its inode number in the folder that it was in.
func (r *Reader) search(in int, at Place) (int, error) {
	t := r.top
	readers := t.readers()
	// More than one try: names can change places again and again, and others be made there all
	// the time.
	misses := 0
	for try, begun := 0, time.Now(); try < 4 || misses > 0 || time.Since(begun) < brief; try++ {
		// The readers look at the same time, and each has its part of the limit.
		if time.Duration(t.searched.Load()) > (searchFirst+time.Since(t.opened)/searchPart)*time.Duration(readers) {
			return -1, ErrMoved
		}
		// A scan that was stopped looks no more: the folder can be large, on a server.
		if t.stopped.Load() {
			return -1, ErrStopped
		}
		start := time.Now()
		// A name that is given while the others are listed can be missed, and the
		// folder has another time of change then. The names of one part are of one moment.
		before := r.changed(in)
		name, now, parts, err := r.find(in, at.File.Ino, at.Name)
		t.searched.Add(int64(time.Since(start)))
		if gone(err) {
			// That one was deleted as well, for which it had to be empty.
			return -1, nil
		}
		if err != nil {
			return -1, err
		}
		if name == "" {
			if misses++; parts > 1 && misses < looks && r.changed(in) != before {
				continue
			}
			if now == 0 {
				return -1, nil
			}
			return r.renumbered(in, at, now)
		}
		misses = 0
		fd, err := opening(func() (int, error) { return unix.Openat(in, name, enterFlags, 0) })
		if ok, err := r.right(at, &fd, err); ok || err != nil {
			return fd, err
		}
	}
	return -1, ErrMoved
}

// renumbered opens what has the name of a folder that is not there by its inode number any
// more. now is the number that the folder above lists for the name. Where that is the one
// that the folder itself tells, numbers mean something, and this is another folder. Where it
// is not, the filesystem makes numbers up, as FUSE can, and gives a folder a new one once
// the kernel has forgotten it.
func (r *Reader) renumbered(in int, at Place, now uint64) (int, error) {
	fd, err := opening(func() (int, error) { return unix.Openat(in, at.Name, enterFlags, 0) })
	if gone(err) || err == unix.ELOOP {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	if err = r.stat(fd, "", unix.AT_EMPTY_PATH); err == nil && r.entry().Ino != now {
		return fd, nil
	}
	unix.Close(fd)
	return -1, err
}

// changed is when the names in an open folder last changed.
func (r *Reader) changed(fd int) unix.Timespec {
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil {
		return unix.Timespec{}
	}
	return st.Ctim
}

// find looks through an open folder for a folder by its inode number, and returns its
// name, or "". now is the number that something called old has there, or 0, and parts is how many
// buffers the names took.
func (r *Reader) find(in int, ino uint64, old string) (name string, now uint64, parts int, err error) {
	// Not in itself: an open folder remembers how far it was read.
	fd, err := opening(func() (int, error) { return unix.Openat(in, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0) })
	if err != nil {
		return "", 0, 0, err
	}
	defer unix.Close(fd)
	for ; ; parts++ {
		n, err := retry(func() (int, error) { return unix.Getdents(fd, r.buf[:]) })
		if err == nil && n > 0 && r.top.stopped.Load() {
			err = ErrStopped
		}
		if err != nil || n == 0 {
			return "", now, parts, err
		}
		for rest := r.buf[:n]; len(rest) > 0; {
			size := binary.NativeEndian.Uint16(rest[direntSize:])
			number := binary.NativeEndian.Uint64(rest)
			name := string(nameOf(rest))
			if name == old {
				now = number
			}
			// A new file often gets the number of the folder that was just deleted.
			folder := rest[direntType] == unix.DT_DIR || rest[direntType] == unix.DT_UNKNOWN
			if number == ino && folder && name != "." && name != ".." {
				return name, now, parts, nil
			}
			rest = rest[size:]
		}
	}
}

// open opens a folder by its path from the top.
func (t *Top) open(path string) (int, error) {
	if path == "" {
		// Not t.fd itself: an open folder remembers how far it was read.
		return opening(func() (int, error) { return unix.Openat(t.fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0) })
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
	// places and answers are for the names of one buffer that is shared out, and
	// helpers for those who take a part.
	places  []int
	answers []answer
	helpers []Reader
	// listing is about the folder that is read.
	listing listing
	// births asks for the time when a file was made as well.
	births bool
}

// answer is what a question about one name gave. asked is set once it is there.
type answer struct {
	e     tree.Entry
	err   error
	asked bool
}

// share is how many names each helper takes at least: for fewer, starting it costs more
// than it brings.
const share = 128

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

// Read calls each for every name in a folder. skip may be nil. An error means that
// the folder could not be read, or not to its end.
//
// here is the folder, for the places of those in it. It is open until its Keep is
// called, and can be nil, which Keep takes as well.
//
// What is deleted during the scan is left out and is no error.
func (r *Reader) Read(at Place, skip Skip, each Each) (here *Folder, err error) {
	fd, err := r.enter(at)
	if err != nil || fd < 0 {
		return nil, err
	}
	if r.top.opts.OneFilesystem {
		// Opening a folder can mount a filesystem on it.
		err := r.stat(fd, "", unix.AT_EMPTY_PATH)
		if err != nil || r.entry().Dev != r.top.Entry.Dev {
			unix.Close(fd)
			return nil, err
		}
	}
	here = &Folder{top: r.top, in: at.In, file: at.File, fd: fd}
	if at.Path == "" {
		here.first, here.file = true, r.top.Entry.File()
	}
	if r.top.opts.Rights {
		here.fixed = r.rights(fd) != nil
		here.owned = r.owned()
	}
	r.top.busy.Add(1)
	defer r.top.busy.Add(-1)
	r.listing = listing{began: time.Now(), passed: r.listing.passed[:0], others: r.listing.others[:0]}
	for first := true; ; first = false {
		n, err := retry(func() (int, error) { return unix.Getdents(fd, r.buf[:]) })
		if gone(err) {
			return here, nil
		}
		if err == nil && n == 0 {
			return here, r.rest(here, skip, each)
		}
		if err != nil {
			return here, err
		}
		r.listing.next(r, fd)
		// A folder that goes on after a whole buffer is a large one, and the other
		// readers may have nothing else to do.
		if !first && r.top.opts.Readers > 1 {
			if !r.shared(here, r.buf[:n], skip, each) {
				if r.top.stopped.Load() {
					return here, ErrStopped
				}
				return here, nil
			}
			continue
		}
		for rest := r.buf[:n]; len(rest) > 0; {
			size := binary.NativeEndian.Uint16(rest[direntSize:])
			if !r.name(here, rest[:size], skip, each) {
				return here, nil
			}
			rest = rest[size:]
		}
	}
}

// rights returns why this user can delete nothing that is right in an open folder, or nil.
func (r *Reader) rights(fd int) error {
	if err := r.stat(fd, "", unix.AT_EMPTY_PATH); err != nil {
		return err
	}
	// Asked about by itself, as root may write everywhere else.
	if r.entry().Fixed {
		return ErrFixed
	}
	// Others, such as a filesystem that does not know the question, are left to the deletion.
	if err := unix.Faccessat(fd, ".", unix.W_OK|unix.X_OK, unix.AT_EACCESS); err == unix.EACCES || err == unix.EROFS {
		return err
	}
	return nil
}

// owned reports whether the folder that was asked about last is one such as /tmp, in which
// everybody may write and only owners delete, and is not this user's.
func (r *Reader) owned() bool {
	mode, owner := uint32(r.info.Mode), r.info.Uid
	if r.top.noStatx {
		mode, owner = uint32(r.old.Mode), r.old.Uid
	}
	me := uint32(unix.Geteuid())
	return mode&unix.S_ISVTX != 0 && me != 0 && me != owner
}

// gone reports whether an error means that the folder or file was deleted, or
// replaced by something else, after its name was read.
func gone(err error) bool { return err == unix.ENOENT || err == unix.ENOTDIR }

// shared measures the names of one buffer with the help of as many as have nothing to do,
// and passes them on in their order. It returns false when each does, and when the scan was
// stopped: what was measured until then is passed on all the same. A server that is slow to
// answer would otherwise take everything in the folder with it.
func (r *Reader) shared(here *Folder, b []byte, skip Skip, each Each) bool {
	// Where the names are. The patterns are asked here: they are not made for
	// several at a time.
	r.places = r.places[:0]
	for at := 0; at < len(b); {
		d := b[at:]
		if name := nameOf(d); string(name) != "." && string(name) != ".." && (skip == nil || !skip(name)) {
			r.places = append(r.places, at)
		}
		at += int(binary.NativeEndian.Uint16(d[direntSize:]))
	}
	r.answers = append(r.answers[:0], make([]answer, len(r.places))...)
	// part asks about some of the names.
	part := func(by *Reader, from, to int) {
		for i := from; i < to && !r.top.stopped.Load(); i++ {
			a := &r.answers[i]
			a.asked = true
			if a.err = by.measure(here.fd, nameOf(b[r.places[i]:])); a.err == nil {
				a.e = by.entry()
			}
		}
	}
	most := len(r.places)/share - 1
	helpers := 0
	readers := r.top.readers()
	for helpers < most {
		if int(r.top.busy.Add(1)) > readers {
			r.top.busy.Add(-1)
			break
		}
		helpers++
	}
	for len(r.helpers) < helpers {
		r.helpers = append(r.helpers, Reader{top: r.top})
	}
	size := (len(r.places) + helpers) / (helpers + 1)
	var all sync.WaitGroup
	for i := range helpers {
		all.Add(1)
		go func() {
			defer all.Done()
			defer r.top.busy.Add(-1)
			part(&r.helpers[i], min((i+1)*size, len(r.places)), min((i+2)*size, len(r.places)))
		}()
	}
	part(r, 0, min(size, len(r.places)))
	all.Wait()
	for i, at := range r.places {
		a := &r.answers[i]
		if a.asked && !r.pass(here, b[at:], a.e, a.err, each) && !r.top.stopped.Load() {
			return false
		}
	}
	return !r.top.stopped.Load()
}

// nameOf is the name in a folder's entry. A zero byte is behind it.
func nameOf(d []byte) []byte {
	name := d[direntName:]
	end := 0
	for name[end] != 0 {
		end++
	}
	return name[:end]
}

// name measures one name in a folder and passes it on. d is its entry in the folder.
// It returns false when each does.
func (r *Reader) name(here *Folder, d []byte, skip Skip, each Each) bool {
	name := nameOf(d)
	if string(name) == "." || string(name) == ".." || (skip != nil && skip(name)) {
		return true
	}
	err := r.measure(here.fd, name)
	if err != nil {
		return r.pass(here, d, tree.Entry{}, err, each)
	}
	return r.pass(here, d, r.entry(), nil, each)
}

// pass gives an answer about a name on. It returns false when each does.
func (r *Reader) pass(here *Folder, d []byte, e tree.Entry, err error, each Each) bool {
	name, number := nameOf(d), binary.NativeEndian.Uint64(d)
	if gone(err) {
		r.listing.lose(number, d[direntType] == unix.DT_DIR)
		return true
	}
	if err != nil {
		// It is told once, however often the names are read.
		folder := d[direntType] == unix.DT_DIR
		if folder {
			r.listing.pass(number)
		}
		return each(tree.Entry{Name: name, Folder: folder}, err)
	}
	if r.twice(here, number, d[direntType] == unix.DT_DIR, &e) {
		return true
	}
	// Left out after it was remembered: it is not new when it comes again under another name.
	if !e.Folder && e.Used > r.top.opts.Unused && r.top.opts.Unused != 0 {
		return true
	}
	e.Name = name
	if r.top.opts.OneFilesystem && e.Dev != r.top.Entry.Dev {
		if here.elsewhere++; here.elsewhere == 1 || string(name) < here.at {
			here.at = string(name)
		}
		return true
	}
	if e.Folder && !r.top.Once && here.holds(e.File()) {
		return true
	}
	if here.owned && e.UID != uint32(unix.Geteuid()) {
		e.Fixed = true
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
	w := wanted
	if t.opts.Times {
		w |= times
	}
	if t.opts.Unused != 0 {
		w |= unix.STATX_ATIME | unix.STATX_MTIME
	}
	return w
}

// wanted is what is asked about a name.
func (r *Reader) wanted() int {
	if r.births {
		return r.top.wanted() | unix.STATX_BTIME
	}
	return r.top.wanted()
}

// bornAfter reports whether what was asked about last was made after a moment. It is false where
// the filesystem does not record that, and for a time that is still to come, as the clock was ahead
// then or is on the server.
func (r *Reader) bornAfter(at time.Time) bool {
	if r.top.noStatx || r.info.Mask&unix.STATX_BTIME == 0 {
		return false
	}
	born := nanos(r.info.Btime)
	return born > at.UnixNano() && born <= time.Now().Add(slack).UnixNano()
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
			unix.AT_SYMLINK_NOFOLLOW|unix.AT_NO_AUTOMOUNT, uintptr(r.wanted()), uintptr(unsafe.Pointer(&r.info)), 0)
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
		if r.top.opts.Unused != 0 {
			e.Used = max(st.Atim.Nano(), st.Mtim.Nano())
		}
		return e
	}
	st := &r.info
	// Numbered as in the older call, so that both give the same entry.
	dev := unix.Mkdev(st.Dev_major, st.Dev_minor)
	e := entry(uint32(st.Mode), dev, st.Ino, uint64(st.Nlink), st.Size, st.Blocks)
	e.UID, e.GID = st.Uid, st.Gid
	// One that can only be added to can be deleted as little as one that cannot be changed.
	e.Fixed = st.Attributes&(unix.STATX_ATTR_IMMUTABLE|unix.STATX_ATTR_APPEND) != 0
	if r.top.opts.Times {
		// Many filesystems do not keep the birth, and say so in the mask. A
		// birth from before 1970 is none either.
		if st.Mask&unix.STATX_BTIME != 0 {
			e.Born = nanos(st.Btime)
		}
		if e.Written = nanos(st.Mtime); e.Born == 0 {
			e.Written = max(e.Written, nanos(st.Ctime))
		}
	}
	// A filesystem mounted with noatime keeps the time of reading from before.
	if r.top.opts.Unused != 0 {
		e.Used = max(nanos(st.Atime), nanos(st.Mtime))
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
		e.Length, e.Link = number(size), mode&unix.S_IFMT == unix.S_IFLNK
	}
	// A block is 512 bytes here, whatever the filesystem uses.
	if impossible(blocks, size) {
		e.Disk = -1
	} else {
		e.Disk = int64(blocks) * 512
	}
	return e
}

// impossible reports whether a file cannot take the blocks that it is said to. No disk
// has 2^60 bytes. From 2^50 on, the file would have to be about as long: the driver of
// Windows drives in WSL gives such numbers for files of a few hundred bytes, whose data
// Windows keeps in the place of the size.
func impossible(blocks, size uint64) bool {
	return blocks > 1<<60/512 || blocks > 1<<50/512 && size>>10 < blocks>>11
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
