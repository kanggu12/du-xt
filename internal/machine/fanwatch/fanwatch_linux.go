package fanwatch

import (
	"encoding/binary"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// The events asked for. A write without a close is left out: a busy program
// sends one for every write, and the open files show those. So is a move away,
// which takes no space: the move to where it lands says what there is.
const events = unix.FAN_CREATE | unix.FAN_DELETE | unix.FAN_CLOSE_WRITE | unix.FAN_MOVED_TO

// pause is how long the events wait in the kernel between two reads. A program
// that made 20,000 small files took 3% longer while they were read like this,
// and 8% longer while they were read without a pause.
const pause = 100 * time.Millisecond

// Watch follows the changes on one filesystem.
type Watch struct {
	fd, mount int
	stop      chan struct{}
	done      chan struct{}

	// What the reader collects. Stop waits for it to end before it returns
	// them.
	changes map[string]*Change
	lost    bool
	// dirs are the paths of the folders by their handles. A folder that was
	// deleted has none.
	dirs map[string]string
	// names are the programs by their pid, looked up once.
	names map[int32]string
}

// Start watches the filesystem that mount is the top of. It needs root.
func Start(mount string) (*Watch, error) {
	fd, err := unix.FanotifyInit(unix.FAN_CLASS_NOTIF|unix.FAN_CLOEXEC|unix.FAN_NONBLOCK|unix.FAN_UNLIMITED_QUEUE|unix.FAN_REPORT_DFID_NAME, unix.O_RDONLY)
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
	w := &Watch{fd: fd, mount: m, stop: make(chan struct{}), done: make(chan struct{}),
		changes: map[string]*Change{}, dirs: map[string]string{}, names: map[int32]string{}}
	go w.run()
	return w, nil
}

// Stop ends the watch, and returns every path that changed. lost is set when the
// kernel dropped events.
func (w *Watch) Stop() (changes map[string]*Change, lost bool) {
	close(w.stop)
	<-w.done
	unix.Close(w.fd)
	unix.Close(w.mount)
	return w.changes, w.lost
}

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
			if err != nil || n <= 0 {
				break
			}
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
				if path, ok := w.path(info[infoHead+fsidSize : length]); ok {
					w.add(path, mask, pid)
				}
			}
			info = info[length:]
		}
	}
}

// path turns a folder's handle and a name into a path.
func (w *Watch) path(rec []byte) (string, bool) {
	if len(rec) < 8 {
		return "", false
	}
	size := int(binary.NativeEndian.Uint32(rec))
	kind := int32(binary.NativeEndian.Uint32(rec[4:]))
	if 8+size > len(rec) {
		return "", false
	}
	handle, name := rec[8:8+size], rec[8+size:]
	for i, c := range name {
		if c == 0 {
			name = name[:i]
			break
		}
	}
	key := strconv.Itoa(int(kind)) + string(handle)
	dir, known := w.dirs[key]
	if !known {
		dir = w.open(kind, handle)
		w.dirs[key] = dir
	}
	if dir == "" {
		return "", false
	}
	if dir == "/" {
		return "/" + string(name), true
	}
	return dir + "/" + string(name), true
}

// open finds the path of a folder from its handle, or "" when it is gone.
func (w *Watch) open(kind int32, handle []byte) string {
	fd, err := unix.OpenByHandleAt(w.mount, unix.NewFileHandle(kind, handle), unix.O_PATH|unix.O_CLOEXEC)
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

// add records one event.
func (w *Watch) add(path string, mask uint64, pid int32) {
	c := w.changes[path]
	if c == nil {
		c = &Change{}
		w.changes[path] = c
		// An older file is measured at once. A new one had nothing before.
		if mask&unix.FAN_CREATE == 0 {
			var st unix.Stat_t
			if unix.Lstat(path, &st) == nil {
				c.First, c.Measured = st.Blocks*512, true
			}
		}
	}
	// The kernel merges events about one path that wait together, so one
	// event can say several things.
	arrived := mask&(unix.FAN_CREATE|unix.FAN_MOVED_TO) != 0
	deleted := mask&unix.FAN_DELETE != 0
	// Whether a file is there now tells which came first.
	if deleted && (!arrived || exists(path)) {
		// Only the first file there is known to be older than the watch.
		c.Deleted = c.Deleted || (!c.Made && !c.Moved)
	}
	if arrived {
		c.Made, c.Moved = mask&unix.FAN_CREATE != 0, mask&unix.FAN_CREATE == 0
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

// exists reports whether there is anything at path.
func exists(path string) bool {
	var st unix.Stat_t
	return unix.Lstat(path, &st) == nil
}

// trimNewline drops the line break at the end of /proc/*/comm.
func trimNewline(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == '\n' {
		return b[:len(b)-1]
	}
	return b
}
