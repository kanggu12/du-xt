package files

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Target is a folder or a file to delete. The folder that has it stays open from the time
// it was found until Close, so that what is deleted is what was looked at, wherever the
// path leads by then.
type Target struct {
	// Entry says which one it is, and its own size.
	Entry tree.Entry
	// in is the open folder that has it, and name its name there.
	in   int
	name string
	// mount is the mount that in is on. Nothing on another one is touched.
	mount int
}

// Aim finds what to delete: names is the way to it from the folder at top. A link at top is
// followed, and none below it.
//
// It returns an error for what cannot be deleted as a whole, before anything is: a place
// where something is mounted, and a name in a folder that this user cannot write to. The
// files in a folder would be gone then, and the folder still there.
func Aim(top string, names []string) (*Target, error) {
	for _, n := range names {
		if n == "" || n == "." || n == ".." || strings.Contains(n, "/") {
			return nil, ErrNoName
		}
	}
	if len(names) == 0 {
		return nil, ErrNoName
	}
	// Only passed through, which takes fewer rights than reading.
	const pass = unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC
	in, err := opening(func() (int, error) { return unix.Open(top, pass, 0) })
	for _, n := range names[:len(names)-1] {
		if err != nil {
			return nil, err
		}
		above := in
		in, err = opening(func() (int, error) { return unix.Openat(above, n, pass|unix.O_NOFOLLOW, 0) })
		unix.Close(above)
	}
	if err != nil {
		return nil, err
	}
	t := &Target{in: in, name: names[len(names)-1]}
	if err := t.look(); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

// look finds out what the name is, and whether it can be deleted.
func (t *Target) look() error {
	fd, err := t.open(unix.O_PATH)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	r := asker()
	if err := r.probe(fd, "", unix.AT_EMPTY_PATH); err != nil {
		return err
	}
	t.Entry = r.entry()
	if t.mount, err = mountOf(t.in); err != nil {
		return err
	}
	if m, err := mountOf(fd); err != nil {
		return err
	} else if m != t.mount {
		return ErrMounted
	}
	var in unix.Stat_t
	if _, err := retry(func() (int, error) { return 0, unix.Fstat(t.in, &in) }); err != nil {
		return err
	}
	// A subvolume is mounted nowhere and is a filesystem of its own all the same. A file
	// can have another device than its folder on an overlay filesystem, and means nothing
	// by it.
	if t.Entry.Folder && t.Entry.Dev != uint64(in.Dev) {
		return ErrMounted
	}
	// Who may delete a name is up to the folder that has it.
	err = unix.Faccessat(t.in, ".", unix.W_OK|unix.X_OK, unix.AT_EACCESS)
	if err == unix.EACCES || err == unix.EROFS {
		return &fs.PathError{Op: "write", Path: t.Holder(), Err: err}
	}
	// In a folder such as /tmp everybody may write, and only the owner delete.
	if me := uint32(os.Geteuid()); in.Mode&unix.S_ISVTX != 0 && me != 0 && me != in.Uid && me != t.Entry.UID {
		return unix.EPERM
	}
	return nil
}

// Close lets go of the folder that has it.
func (t *Target) Close() {
	if t.in >= 0 {
		unix.Close(t.in)
	}
	t.in = -1
}

// Holder is the path of the folder that has it, from the root and without links, or "."
// where the system does not tell.
func (t *Target) Holder() string {
	if path, err := os.Readlink(byNumber(t.in)); err == nil {
		return path
	}
	return "."
}

// Path is its own path, from the root and without links.
func (t *Target) Path() string { return strings.TrimSuffix(t.Holder(), "/") + "/" + t.name }

// Is reports whether it is the one that was seen before, by its inode number and when it
// was made. What is 0 is not known, and says nothing.
func (t *Target) Is(id tree.Identity) bool { return same(t.Entry, id) }

// same is Is for an entry.
func same(e tree.Entry, id tree.Identity) bool {
	return (id.Ino == 0 || id.Ino == e.Ino) && (id.Born == 0 || e.Born == 0 || id.Born == e.Born)
}

// open opens it without following a link.
func (t *Target) open(flags int) (int, error) {
	return opening(func() (int, error) { return unix.Openat(t.in, t.name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) })
}

// asker is a reader that only asks about files, with when they were made.
func asker() *Reader { return &Reader{top: &Top{fd: -1, opts: Options{Times: true}}} }

// mountOf is the number of the mount that an open file is on. Two folders of one filesystem
// have different ones where one of them is shown by a bind mount.
func mountOf(fd int) (int, error) {
	var st unix.Statx_t
	err := unix.Statx(fd, "", unix.AT_EMPTY_PATH|unix.AT_NO_AUTOMOUNT, unix.STATX_MNT_ID, &st)
	if err == nil && st.Mask&unix.STATX_MNT_ID != 0 {
		return int(st.Mnt_id), nil
	}
	// Before Linux 5.8 only /proc tells. Without either nothing is deleted.
	return mountByProc(fd)
}

// mountByProc is mountOf from the text that the kernel has of each open file.
func mountByProc(fd int) (int, error) {
	b, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, err
	}
	for line := range bytes.Lines(b) {
		if value, ok := bytes.CutPrefix(line, []byte("mnt_id:")); ok {
			return strconv.Atoi(string(bytes.TrimSpace(value)))
		}
	}
	return 0, unix.ENOTSUP
}

// Watcher is told how a deletion goes.
type Watcher struct {
	// Gone is called for each name that was deleted, with its path from the target and the
	// space that it gave back: that of a file comes with its last name.
	Gone func(path func() string, disk int64)
	// Left is called for each that could not be. path is empty for the target itself.
	Left func(path string, err error)
}

// Delete deletes it, with everything below it. It returns whether all of it is gone. When
// ctx ends it stops, and what was deleted until then stays deleted.
//
// It only ever goes to a name in a folder that is open, never by a path and never through a
// link. So nobody can lead it elsewhere by putting a link in the place of a folder, or by
// moving one.
func (t *Target) Delete(ctx context.Context, w Watcher) bool {
	d := deletion{Target: t, Watcher: w, ctx: ctx, r: asker()}
	// It has to be the one that was looked at, right before.
	if err := d.r.probe(t.in, t.name, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		w.Left("", err)
		return false
	}
	now := d.r.entry()
	if now.File() != t.Entry.File() || now.Folder != t.Entry.Folder || !same(now, tree.Identity{Ino: t.Entry.Ino, Born: t.Entry.Born}) {
		w.Left("", ErrAnother)
		return false
	}
	if ctx.Err() != nil {
		return false
	}
	if !now.Folder {
		if err := d.unlink(t.in, t.name, 0); err != nil {
			w.Left("", err)
			return false
		}
		w.Gone(d.path, d.space(now))
		return true
	}
	d.r.buf = buffers.Get().(*buffer)
	defer d.r.Close()
	return d.run()
}

// deletion is one run of Delete.
type deletion struct {
	*Target
	Watcher
	ctx context.Context
	r   *Reader
	// levels are the folders from the one that has the target down to the one that is
	// being emptied.
	levels []level
	found  []name
}

// level is a folder that is being emptied, or has one that is.
type level struct {
	name string
	// fd is the open folder, or -1 while it is closed to leave room for those below.
	fd   int
	file tree.File
	disk int64
	// folders are those found in it and not yet emptied, and kept what stays.
	folders []string
	kept    map[string]bool
	// again is how often it was read once more, as it had something after its end.
	again int
}

// name is a name in the buffer.
type name struct {
	ino  uint64
	at   int
	kind byte
}

const (
	// openLevels is how many folders of the way down are open. A program may have few
	// files open, and folders can be in each other thousands deep.
	openLevels = 64
	// mostAgain is how often a folder is read once more.
	mostAgain = 5
)

// run empties the target and deletes it.
func (d *deletion) run() bool {
	d.levels = []level{{fd: d.in}}
	defer func() {
		for _, l := range d.levels[1:] {
			if l.fd >= 0 {
				unix.Close(l.fd)
			}
		}
	}()
	d.down(d.name)
	for len(d.levels) > 1 {
		if d.ctx.Err() != nil {
			return false
		}
		at := &d.levels[len(d.levels)-1]
		if n := len(at.folders); n > 0 {
			next := at.folders[n-1]
			at.folders = at.folders[:n-1]
			d.down(next)
			continue
		}
		more, err := d.names(at)
		if err != nil {
			// What was not read stays, and so does the folder.
			d.Left(d.path(), err)
			d.keep(len(d.levels)-1, "")
		}
		if more && err == nil {
			continue
		}
		if !d.up() {
			return false
		}
	}
	return len(d.levels[0].kept) == 0
}

// path is the path of the folder that is being emptied, from the target.
func (d *deletion) path() string {
	var names []string
	for i, l := range d.levels {
		// The first is the folder that has the target, and the second the target.
		if i > 1 {
			names = append(names, l.name)
		}
	}
	return strings.Join(names, "/")
}

// below is the path of a name in it.
func (d *deletion) below(name string) string {
	if len(d.levels) < 2 {
		return ""
	}
	if p := d.path(); p != "" {
		return p + "/" + name
	}
	return name
}

// keep remembers that a name in a level stays, so that it is not tried again.
func (d *deletion) keep(i int, name string) {
	if d.levels[i].kept == nil {
		d.levels[i].kept = map[string]bool{}
	}
	d.levels[i].kept[name] = true
}

// names reads the next names of a folder. It deletes the files among them, and puts the
// folders on the list. more is false at the end.
func (d *deletion) names(at *level) (more bool, err error) {
	n, err := retry(func() (int, error) { return unix.Getdents(at.fd, d.r.buf[:]) })
	// Somebody else deleted the folder, and there is nothing left in it.
	if err == unix.ENOENT {
		return false, nil
	}
	if err != nil || n == 0 {
		return false, err
	}
	d.found = d.found[:0]
	for from := 0; from < n; {
		b := d.r.buf[from:]
		d.found = append(d.found, name{binary.NativeEndian.Uint64(b), from, b[direntType]})
		from += int(binary.NativeEndian.Uint16(b[direntSize:]))
	}
	// In the order in which the filesystem keeps what it knows of them, which saves the
	// arm of a hard disk its way.
	slices.SortFunc(d.found, func(a, b name) int { return cmp.Compare(a.ino, b.ino) })
	for _, f := range d.found {
		if d.ctx.Err() != nil {
			return true, nil
		}
		name := string(nameOf(d.r.buf[f.at:]))
		if name == "." || name == ".." || at.kept[name] {
			continue
		}
		if f.kind == unix.DT_DIR {
			at.folders = append(at.folders, name)
			continue
		}
		d.file(at, name)
	}
	return true, nil
}

// file deletes one name in a folder that is no folder itself.
func (d *deletion) file(at *level, name string) {
	err := d.r.stat(at.fd, name, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil {
		// Not every filesystem tells what a name is when it lists it.
		e := d.r.entry()
		if e.Folder {
			at.folders = append(at.folders, name)
			return
		}
		if err = d.unlink(at.fd, name, 0); err == nil {
			d.Gone(func() string { return d.below(name) }, d.space(e))
			return
		}
	}
	switch err {
	// Somebody else was faster.
	case unix.ENOENT:
	// A folder took its place in between.
	case unix.EISDIR:
		at.folders = append(at.folders, name)
	default:
		d.Left(d.below(name), err)
		d.keep(len(d.levels)-1, name)
	}
}

// space is what a file gives back when a name of it is deleted: all of it with the last.
func (d *deletion) space(e tree.Entry) int64 {
	if e.Links > 1 {
		return 0
	}
	// One below 0 is not known.
	return max(e.Disk, 0)
}

// unlink deletes a name.
func (d *deletion) unlink(in int, name string, flags int) error {
	_, err := retry(func() (int, error) { return 0, unix.Unlinkat(in, name, flags) })
	return err
}

// down opens a folder in the last level, to be emptied next.
func (d *deletion) down(name string) {
	last := len(d.levels) - 1
	in := &d.levels[last]
	fd, err := opening(func() (int, error) { return unix.Openat(in.fd, name, enterFlags, 0) })
	switch err {
	case nil:
	// It is gone, or something else has its name: the folder is read once more when it
	// turns out not to be empty.
	case unix.ENOENT, unix.ENOTDIR, unix.ELOOP:
		if last == 0 {
			d.Left("", ErrAnother)
			d.keep(0, name)
		}
		return
	default:
		// An empty one can be deleted without a look inside.
		if d.unlink(in.fd, name, unix.AT_REMOVEDIR) == nil {
			d.Gone(func() string { return d.below(name) }, 0)
			return
		}
		d.Left(d.below(name), err)
		d.keep(last, name)
		return
	}
	err = d.r.stat(fd, "", unix.AT_EMPTY_PATH)
	e := d.r.entry()
	if err == nil {
		var mount int
		mount, err = mountOf(fd)
		switch {
		case err != nil:
		// By the mount, and by the device for a subvolume, which is mounted nowhere.
		case mount != d.mount || e.Dev != d.Entry.Dev:
			err = ErrMounted
		// The target has to be the one that was looked at, now that it is open.
		case last == 0 && e.Ino != d.Entry.Ino:
			err = ErrAnother
		}
	}
	if err != nil {
		unix.Close(fd)
		d.Left(d.below(name), err)
		d.keep(last, name)
		return
	}
	d.levels = append(d.levels, level{name: name, fd: fd, file: e.File(), disk: max(e.Disk, 0)})
	// The first stays open: it is the caller's.
	if far := len(d.levels) - 1 - openLevels; far > 0 && d.levels[far].fd >= 0 {
		unix.Close(d.levels[far].fd)
		d.levels[far].fd = -1
	}
}

// up deletes the folder that was read to its end, and goes back to the one that has it. It
// returns false when that is nowhere to be found.
func (d *deletion) up() bool {
	last := len(d.levels) - 1
	at, in := &d.levels[last], &d.levels[last-1]
	if in.fd < 0 {
		// It was closed for those below, and is the one above as long as nobody moved
		// this one. It is read from its start again, without what stays in it.
		fd, err := opening(func() (int, error) {
			return unix.Openat(at.fd, "..", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		})
		if err == nil {
			if err = d.r.stat(fd, "", unix.AT_EMPTY_PATH); err == nil && d.r.entry().File() != in.file {
				err = ErrMoved
			}
			if err != nil {
				unix.Close(fd)
			}
		}
		if err != nil {
			d.Left(d.path(), err)
			return false
		}
		in.fd = fd
	}
	path, name, disk := d.path(), at.name, at.disk
	if len(at.kept) == 0 {
		switch err := d.unlink(in.fd, name, unix.AT_REMOVEDIR); err {
		case nil:
			d.Gone(func() string { return path }, disk)
		case unix.ENOENT:
		case unix.ENOTEMPTY, unix.EEXIST:
			// Something came in meanwhile, or was not listed while others went.
			if at.again < mostAgain {
				if _, err = unix.Seek(at.fd, 0, 0); err == nil {
					at.again++
					return true
				}
			} else {
				err = ErrFilling
			}
			d.Left(path, err)
			d.keep(last-1, name)
		default:
			d.Left(path, err)
			d.keep(last-1, name)
		}
	} else {
		// What stays in it was told, and keeps it.
		d.keep(last-1, name)
	}
	unix.Close(at.fd)
	d.levels = d.levels[:last]
	return true
}
