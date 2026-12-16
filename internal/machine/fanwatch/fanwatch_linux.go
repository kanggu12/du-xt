package fanwatch

import (
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The events asked for. A write without a close is left out: a busy program
// sends one for every write, and the open files show those. So is a move away,
// which takes no space: the move to where it lands says what there is.
const events = unix.FAN_CREATE | unix.FAN_DELETE | unix.FAN_CLOSE_WRITE | unix.FAN_MOVED_TO

// pause is how long the events wait in the kernel between two reads. A program that
// makes tens of thousands of small files takes a few percent longer while they are
// read like this, and more than twice that without a pause.
const pause = 100 * time.Millisecond

// Watch follows the changes on one filesystem.
type Watch struct {
	fd, mount int
	stop      chan struct{}
	done      chan struct{}

	// What the reader collects. Stop waits for it to end before it returns
	// them.
	changes map[place]*Change
	lost    bool
	// dirs are the paths of the folders by their handles. A folder that was
	// deleted has none.
	dirs map[string]string
	// asked are the folders whose paths were looked up again since the last read.
	asked map[string]bool
	// names are the programs by their pid, looked up once.
	names map[int32]string
}

// place is a name in a folder, by the folder's handle: a folder keeps its
// handle when it, or one above it, is renamed.
type place struct{ dir, name string }

// Start watches the filesystem that mount is the top of. It needs root, or a filesystem that
// was mounted by this user in a namespace.
func Start(mount string) (*Watch, error) {
	const flags = unix.FAN_CLASS_NOTIF | unix.FAN_CLOEXEC | unix.FAN_NONBLOCK | unix.FAN_REPORT_DFID_NAME
	fd, err := unix.FanotifyInit(flags|unix.FAN_UNLIMITED_QUEUE, unix.O_RDONLY)
	if err == unix.EPERM {
		// Only root may let any number of events wait. One that is dropped is told.
		fd, err = unix.FanotifyInit(flags, unix.O_RDONLY)
	}
	if err != nil {
		return nil, err
	}
	if err := unix.FanotifyMark(fd, unix.FAN_MARK_ADD|unix.FAN_MARK_FILESYSTEM, events, unix.AT_FDCWD, mount); err != nil {
		unix.Close(fd)
		return nil, err
	}
	// The folders of the events are named by handles, which are opened from here.
	m, err := unix.Open(mount, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	// That takes another right than the watch, which a container can lack. Every event would
	// be of a folder that is gone then.
	handle, _, err := unix.NameToHandleAt(m, "", unix.AT_EMPTY_PATH)
	if err == nil {
		var top int
		if top, err = openFolder(m, handle); err == nil {
			unix.Close(top)
		}
	}
	if err != nil {
		unix.Close(fd)
		unix.Close(m)
		return nil, err
	}
	w := &Watch{fd: fd, mount: m, stop: make(chan struct{}), done: make(chan struct{}),
		changes: map[place]*Change{}, dirs: map[string]string{}, asked: map[string]bool{}, names: map[int32]string{}}
	go w.run()
	return w, nil
}

// Stop ends the watch, and returns every path that changed. lost is set when the
// kernel dropped events.
func (w *Watch) Stop() (changes map[string]*Change, lost bool) {
	close(w.stop)
	<-w.done
	unix.Close(w.fd)
	defer unix.Close(w.mount)
	// The folders are asked for their paths again: what was written in one
	// that was renamed since is at its new path.
	changes = make(map[string]*Change, len(w.changes))
	now := map[string]string{}
	var gone []place
	for at, c := range w.changes {
		dir, known := now[at.dir]
		if !known {
			dir = w.reopen(at.dir)
			now[at.dir] = dir
		}
		if dir == "" {
			gone = append(gone, at)
			continue
		}
		changes[path(dir, at.name)] = c
	}
	// A folder that is gone keeps the path it had, where another one can be by
	// now. What is there today comes first.
	for _, at := range gone {
		p, old := path(w.dirs[at.dir], at.name), w.changes[at]
		if c := changes[p]; c != nil {
			c.Deleted = c.Deleted || old.Deleted
		} else {
			changes[p] = old
		}
	}
	return changes, w.lost
}

// path puts a name behind a folder.
func path(dir, name string) string { return strings.TrimSuffix(dir, "/") + "/" + name }

// run reads the events until Stop, and once more after it.
func (w *Watch) run() {
	defer close(w.done)
	buf := make([]byte, 1<<20)
	for {
		stopped := false
		select {
		case <-w.stop:
			stopped = true
		case <-time.After(pause):
		}
		for {
			n, err := unix.Read(w.fd, buf)
			if err == unix.EINTR {
				continue
			}
			if err != nil || n <= 0 {
				// EAGAIN says that there are no more for now. Anything else is
				// events that were not read.
				w.lost = w.lost || err != nil && err != unix.EAGAIN
				break
			}
			clear(w.asked)
			w.parse(buf[:n])
		}
		if stopped {
			return
		}
	}
}

// Sizes in the records the kernel writes.
const (
	metaSize = 24 // struct fanotify_event_metadata
	infoHead = 4  // struct fanotify_event_info_header
	fsidSize = 8
)

// parse reads a batch of events.
func (w *Watch) parse(b []byte) {
	for len(b) >= metaSize {
		size := int(binary.NativeEndian.Uint32(b))
		if size < metaSize || size > len(b) {
			return
		}
		event := b[:size]
		b = b[size:]
		mask := binary.NativeEndian.Uint64(event[8:])
		pid := int32(binary.NativeEndian.Uint32(event[20:]))
		if mask&unix.FAN_Q_OVERFLOW != 0 {
			w.lost = true
			continue
		}
		// The records that follow name the folder and the file in it.
		for info := event[binary.NativeEndian.Uint16(event[6:]):]; len(info) >= infoHead; {
			kind, length := info[0], int(binary.NativeEndian.Uint16(info[2:]))
			if length < infoHead || length > len(info) {
				break
			}
			if kind == unix.FAN_EVENT_INFO_TYPE_DFID_NAME {
				if at, ok := w.where(info[infoHead+fsidSize : length]); ok {
					w.add(at, mask, pid)
				}
			}
			info = info[length:]
		}
	}
}

// where reads the folder and the name of an event. ok is false for a folder that is gone
// before its first event is read.
func (w *Watch) where(rec []byte) (at place, ok bool) {
	if len(rec) < 8 {
		return at, false
	}
	size := int(binary.NativeEndian.Uint32(rec))
	kind := int32(binary.NativeEndian.Uint32(rec[4:]))
	if 8+size > len(rec) {
		return at, false
	}
	handle, name := rec[8:8+size], rec[8+size:]
	for i, c := range name {
		if c == 0 {
			name = name[:i]
			break
		}
	}
	at = place{strconv.Itoa(int(kind)) + ":" + string(handle), string(name)}
	dir, known := w.dirs[at.dir]
	if !known {
		dir = w.open(kind, handle)
		w.dirs[at.dir] = dir
	}
	return at, dir != ""
}

// reopen finds the path that a folder has now, from its key in dirs, or "" when it is
// gone.
func (w *Watch) reopen(key string) string {
	kind, handle, _ := strings.Cut(key, ":")
	n, _ := strconv.Atoi(kind)
	return w.open(int32(n), []byte(handle))
}

// open finds the path of a folder from its handle, or "" when it is gone.
func (w *Watch) open(kind int32, handle []byte) string {
	fd, err := openFolder(w.mount, unix.NewFileHandle(kind, handle))
	if err != nil {
		return ""
	}
	defer unix.Close(fd)
	dir, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	if err != nil {
		return ""
	}
	return dir
}

// openFolder opens a folder by its handle, to ask for its path. A test refuses that.
var openFolder = func(mount int, handle unix.FileHandle) (int, error) {
	return unix.OpenByHandleAt(mount, handle, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC)
}

// there asks about the name of an event, in its folder where that is now: it can have another name
// since it was looked up. For each read of events a folder is asked once more at most, as a
// program can make and delete files there all the time.
func (w *Watch) there(at place, st *unix.Stat_t) bool {
	if unix.Lstat(path(w.dirs[at.dir], at.name), st) == nil {
		return true
	}
	if w.asked[at.dir] {
		return false
	}
	w.asked[at.dir] = true
	dir := w.reopen(at.dir)
	if dir == "" || dir == w.dirs[at.dir] {
		return false
	}
	w.dirs[at.dir] = dir
	return unix.Lstat(path(dir, at.name), st) == nil
}

// add records one event.
func (w *Watch) add(at place, mask uint64, pid int32) {
	var st unix.Stat_t
	c := w.changes[at]
	if c == nil {
		c = &Change{}
		w.changes[at] = c
		// An older file is measured at once. A new one had nothing before.
		if mask&unix.FAN_CREATE == 0 && w.there(at, &st) {
			c.First, c.Measured = int64(st.Blocks)*512, true
		}
	}
	// The kernel merges events about one path that wait together, so one
	// event can say several things.
	arrived := mask&(unix.FAN_CREATE|unix.FAN_MOVED_TO) != 0
	deleted := mask&unix.FAN_DELETE != 0
	// Whether a file is there now tells which came first.
	there := !deleted || w.there(at, &st)
	if deleted && (!arrived || there) {
		// Only the first file there is known to be older than the watch.
		c.Deleted = c.Deleted || (!c.Made && !c.Moved)
	}
	if arrived {
		c.Made, c.Moved = mask&unix.FAN_CREATE != 0, mask&unix.FAN_CREATE == 0
	}
	// Made and deleted during the watch: nothing is left to tell, and a program can
	// make millions of such files in a long one.
	if !there && c.Made && !c.Deleted {
		delete(w.changes, at)
		return
	}
	if mask&unix.FAN_CLOSE_WRITE != 0 {
		c.Written = true
	}
	// The program that did it, named now: it may be gone by the end.
	if pid > 0 {
		name, ok := w.names[pid]
		if !ok {
			b, _ := os.ReadFile("/proc/" + strconv.Itoa(int(pid)) + "/comm")
			name = string(trimNewline(b))
			w.names[pid] = name
		}
		c.PID, c.Name = int(pid), name
	}
}

// trimNewline drops the line break at the end of /proc/*/comm.
func trimNewline(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == '\n' {
		return b[:len(b)-1]
	}
	return b
}
