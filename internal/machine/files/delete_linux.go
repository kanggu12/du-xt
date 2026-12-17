package files

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unsafe"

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
	// self is the target itself, held from the look until it is deleted: its inode
	// number is given to no other file meanwhile, also where nothing records when a file
	// was made.
	self int
	// bare leaves what the kernel refuses by itself out, as before Linux 5.6, for tests of
	// the checks in here.
	bare bool
}

// Aim finds what to delete: names is the way to it from the folder at top. A link at top is
// followed, and none below it.
//
// It returns an error for what cannot be deleted as a whole, before anything is: a place
// where something is mounted, and a name in a folder that this user cannot write to. The
// files in a folder would be gone then, and the folder still there.
func Aim(top string, names []string) (*Target, error) {
	for _, n := range names {
		if !plain(n) {
			return nil, ErrNoName
		}
	}
	if len(names) == 0 {
		return nil, ErrNoName
	}
	// Only passed through, which takes fewer rights than reading.
	const pass = unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC
	in, err := retry(func() (int, error) { return unix.Open(top, pass, 0) })
	for _, n := range names[:len(names)-1] {
		if err != nil {
			return nil, err
		}
		above := in
		in, err = retry(func() (int, error) { return unix.Openat(above, n, pass|unix.O_NOFOLLOW, 0) })
		unix.Close(above)
		// A folder was there, and by now a file or a link is.
		if err == unix.ENOTDIR || err == unix.ELOOP {
			err = ErrAnother
		}
	}
	if err != nil {
		return nil, err
	}
	t := &Target{in: in, name: names[len(names)-1], self: -1}
	if err := t.look(); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

// Room is how many targets there may be at once. Each has itself and a folder open, and half
// of what this program may have open is left for the folders that are read.
func Room() int {
	var l unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &l); err != nil {
		return 256
	}
	return int(min(l.Cur/4, 1<<20))
}

// look finds out what the name is, and whether it can be deleted.
func (t *Target) look() error {
	fd, err := t.open(unix.O_PATH)
	if err != nil {
		return err
	}
	t.self = fd
	r := asker()
	if err := r.probe(fd, "", unix.AT_EMPTY_PATH); err != nil {
		return err
	}
	if t.Entry = r.entry(); t.Entry.Fixed {
		return ErrFixed
	}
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
	if err := r.rights(t.in); err != nil {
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
	t.let()
}

// let stops holding the target itself: a file that is held keeps its space once it is
// deleted.
func (t *Target) let() {
	if t.self >= 0 {
		unix.Close(t.self)
	}
	t.self = -1
}

// Mount is the number of the mount that it is on, as in the table of mounts.
func (t *Target) Mount() int { return t.mount }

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

// Seen returns an error when its path leads to something else from the root: another
// filesystem was mounted over it, or it is the file of a program with a root of its own. What
// people see at the path is not what would be deleted then.
func (t *Target) Seen() error {
	r := asker()
	err := r.probe(unix.AT_FDCWD, t.Path(), unix.AT_SYMLINK_NOFOLLOW)
	if err != nil && !gone(err) {
		return err
	}
	if err != nil || !t.still(r.entry()) {
		return ErrHidden
	}
	return nil
}

// open opens it without following a link. With as many files open as there may be it does not
// wait, as Aim does not: what holds them are the other targets, and those stay open.
func (t *Target) open(flags int) (int, error) {
	return retry(func() (int, error) { return unix.Openat(t.in, t.name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0) })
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

// Watcher is told how a deletion goes. Both are called on a thread that may delete nothing
// outside of the target, so they leave other files alone.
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
// It only ever goes down, from the open folder of the target to a name right in it, and so
// on. It never goes by a path, through a link, or up: the way back is found from the target
// again. So a fault in here, or somebody who moves folders meanwhile, leads it to what was
// in the target at most. Where the kernel can, it holds that line as well: see step and
// confined.
func (t *Target) Delete(ctx context.Context, w Watcher) bool {
	d := deletion{Target: t, Watcher: w, ctx: ctx, r: asker()}
	if ctx.Err() != nil {
		return false
	}
	// Until it is deleted no other file can have its number. Let go then, its space comes
	// back.
	defer t.let()
	// For a folder this only finds out whether there is a statx: it is looked at once it
	// is open.
	err := d.r.probe(t.in, t.name, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil && t.Entry.Folder {
		return d.folder()
	}
	now := d.r.entry()
	if err == nil && !t.still(now) {
		err = ErrAnother
	}
	if err == nil {
		err = unlink(t.in, t.name, 0)
	}
	if err != nil {
		w.Left("", err)
		return false
	}
	w.Gone(d.path, space(now))
	return true
}

// still reports whether an entry is the target as it was looked at. The number of a deleted
// file is given to the next one, so when it was made has to be the same, where that is known.
func (t *Target) still(e tree.Entry) bool {
	return e.File() == t.Entry.File() && e.Folder == t.Entry.Folder && e.Born == t.Entry.Born
}

// folder empties the target, which is a folder, and deletes it.
func (d *deletion) folder() bool {
	fd, e, err := d.enter(d.in, d.name)
	switch {
	case err == nil && d.still(e):
	case err == nil:
		unix.Close(fd)
		err = ErrAnother
	// A file or a link has its name.
	case err == unix.ENOTDIR, err == unix.ELOOP:
		err = ErrAnother
	// One that is closed to this user can be deleted without a look inside when it is empty.
	case err == unix.EACCES:
		if d.r.stat(d.in, d.name, unix.AT_SYMLINK_NOFOLLOW) == nil && d.still(d.r.entry()) && d.rmdir() == nil {
			d.Gone(d.path, max(d.Entry.Disk, 0))
			return true
		}
	}
	if err != nil {
		d.Left("", err)
		return false
	}
	defer unix.Close(fd)
	d.r.buf = buffers.Get().(*buffer)
	defer d.r.Close()
	for again := 0; ; again++ {
		empty := false
		if err := d.confined(fd, func() { empty = d.run(fd) }); err != nil {
			d.Left("", err)
			return false
		}
		if !empty {
			return false
		}
		// The only name outside of the target that is ever touched: its own, and as a
		// folder, which the kernel deletes only when nothing is in it.
		err := d.same(fd)
		if err == nil {
			err = d.rmdir()
		}
		switch {
		case err == nil:
			d.Gone(d.path, max(d.Entry.Disk, 0))
			return true
		// Somebody else deleted it once it was empty.
		case err == unix.ENOENT && unnamed(fd):
			return true
		// It was moved while it was emptied, and is somewhere else now.
		case err == unix.ENOENT:
			d.Left("", ErrMoved)
			return false
		// Something came in meanwhile, or was not listed while others went.
		case (err == unix.ENOTEMPTY || err == unix.EEXIST) && again < mostAgain:
			if _, err := unix.Seek(fd, 0, 0); err != nil {
				d.Left("", err)
				return false
			}
		case err == unix.ENOTEMPTY || err == unix.EEXIST:
			d.Left("", ErrFilling)
			return false
		default:
			d.Left("", err)
			return false
		}
	}
}

// same returns an error when the target's name does not lead to the open folder fd any more.
// It is asked about both now: on an overlay filesystem a folder gets another number with the
// first change in it.
func (d *deletion) same(fd int) error {
	if err := d.r.stat(fd, "", unix.AT_EMPTY_PATH); err != nil {
		return err
	}
	open := d.r.entry()
	if err := d.r.stat(d.in, d.name, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if e := d.r.entry(); e.File() != open.File() || e.Born != open.Born {
		return ErrMoved
	}
	return nil
}

// unnamed reports whether an open folder was deleted.
func unnamed(fd int) bool {
	var st unix.Stat_t
	_, err := retry(func() (int, error) { return 0, unix.Fstat(fd, &st) })
	return err == nil && st.Nlink == 0
}

// rmdir deletes the target's own name, when it is an empty folder.
func (d *deletion) rmdir() error { return unlink(d.in, d.name, unix.AT_REMOVEDIR) }

// confined runs f on a thread that the kernel lets delete what is in the open folder fd and
// below, and nothing else on the whole system, whatever f does. Before Linux 5.13, and where
// Landlock is switched off, f runs without that.
func (d *deletion) confined(fd int, f func()) error {
	done := make(chan error)
	go func() {
		// Never unlocked: the thread ends with this goroutine, and the rule with it. Go
		// makes no other thread from a locked one.
		runtime.LockOSThread()
		err := error(nil)
		if !d.bare {
			err = restrict(fd)
		}
		if err == nil {
			f()
		}
		done <- err
	}()
	return <-done
}

// restrict takes the right to delete from the thread it runs on, everywhere but in the open
// folder fd and below. There is no way to get it back.
func restrict(fd int) error {
	const deleting = unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR
	rules := unix.LandlockRulesetAttr{Handled_access_fs: deleting}
	// The first field alone, which is all that the first version of Landlock has.
	set, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&rules)), unsafe.Sizeof(rules.Handled_access_fs), 0)
	// Not there, switched off, or kept from a container.
	if errno == unix.EOPNOTSUPP || missing(errno) {
		return nil
	}
	if errno != 0 {
		return errno
	}
	defer unix.Close(int(set))
	in := unix.LandlockPathBeneathAttr{Allowed_access: deleting, Parent_fd: int32(fd)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, set, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&in)), 0, 0, 0); errno != 0 {
		return errno
	}
	// Asked for before a thread may take rights from itself.
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, set, 0, 0); errno != 0 {
		return errno
	}
	return nil
}

// deletion is one run of Delete.
type deletion struct {
	*Target
	Watcher
	ctx context.Context
	r   *Reader
	// levels are the folders from the target down to the one that is being emptied.
	levels []level
	found  []name
}

// level is a folder that is being emptied, or has one that is.
type level struct {
	name string
	// fd is the open folder, or -1 while it is closed to leave room for those below. That
	// of the target is open all the time.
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

// plain reports whether a name leads to something right in a folder, and nowhere else.
func plain(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.Contains(name, "/")
}

// run empties the target, which is open as fd. It returns whether nothing is left in it.
func (d *deletion) run(fd int) bool {
	d.levels = []level{{fd: fd, file: d.Entry.File()}}
	defer func() {
		for _, l := range d.levels[1:] {
			if l.fd >= 0 {
				unix.Close(l.fd)
			}
		}
	}()
	for d.ctx.Err() == nil {
		last := len(d.levels) - 1
		at := &d.levels[last]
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
			d.keep(last, "")
		} else if more {
			continue
		}
		if last == 0 {
			return len(at.kept) == 0
		}
		if !d.up() {
			return false
		}
	}
	return false
}

// path is the path of the folder that is being emptied, from the target.
func (d *deletion) path() string {
	var names []string
	for i, l := range d.levels {
		// The first is the target itself.
		if i > 0 {
			names = append(names, l.name)
		}
	}
	return strings.Join(names, "/")
}

// below is the path of a name in it.
func (d *deletion) below(name string) string {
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
		if err = unlink(at.fd, name, 0); err == nil {
			d.Gone(func() string { return d.below(name) }, space(e))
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
func space(e tree.Entry) int64 {
	if e.Links > 1 {
		return 0
	}
	// One below 0 is not known.
	return max(e.Disk, 0)
}

// unlink deletes a name in an open folder. Every deletion comes through here.
func unlink(in int, name string, flags int) error {
	// A damaged filesystem can list a name that is a path.
	if !plain(name) {
		return ErrNoName
	}
	_, err := retry(func() (int, error) { return 0, unix.Unlinkat(in, name, flags) })
	return err
}

// enter opens a folder by its name in an open one, and says which it is. It opens nothing
// but a folder right in that one: no link, and no place where something is mounted.
func (d *deletion) enter(in int, name string) (fd int, e tree.Entry, err error) {
	if !plain(name) {
		return -1, e, ErrNoName
	}
	if fd, err = d.step(in, name); err != nil {
		return -1, e, err
	}
	if err = d.r.stat(fd, "", unix.AT_EMPTY_PATH); err == nil {
		e = d.r.entry()
		var mount int
		// By the mount, and by the device for a subvolume, which is mounted nowhere.
		if mount, err = mountOf(fd); err == nil && (mount != d.mount || e.Dev != d.Entry.Dev) {
			err = ErrMounted
		}
	}
	if err != nil {
		unix.Close(fd)
		return -1, e, err
	}
	return fd, e, nil
}

// step opens a folder by one name. From Linux 5.6 on the kernel is told to refuse whatever
// would lead out of the open one, by a link, a mount or a name such as "..": enter finds the
// same by itself, for older ones.
func (d *deletion) step(in int, name string) (int, error) {
	return opening(func() (int, error) {
		if !d.bare {
			fd, err := unix.Openat2(in, name, &unix.OpenHow{Flags: uint64(enterFlags), Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
			if err == unix.EXDEV {
				err = ErrMounted
			}
			if !missing(err) {
				return fd, err
			}
		}
		return unix.Openat(in, name, enterFlags, 0)
	})
}

// down opens a folder in the last level, to be emptied next.
func (d *deletion) down(name string) {
	last := len(d.levels) - 1
	in := &d.levels[last]
	fd, e, err := d.enter(in.fd, name)
	switch err {
	case nil:
	// It is gone, or something else has its name: the folder is read once more when it
	// turns out not to be empty.
	case unix.ENOENT, unix.ENOTDIR, unix.ELOOP:
		return
	default:
		// An empty one can be deleted without a look inside.
		if err == unix.EACCES && unlink(in.fd, name, unix.AT_REMOVEDIR) == nil {
			d.Gone(func() string { return d.below(name) }, 0)
			return
		}
		d.Left(d.below(name), err)
		d.keep(last, name)
		return
	}
	d.levels = append(d.levels, level{name: name, fd: fd, file: e.File(), disk: max(e.Disk, 0)})
	// The first stays open: every way back starts there.
	if far := len(d.levels) - 1 - openLevels; far > 0 {
		d.shut(far)
	}
}

// shut closes the folder of a level until it is needed again.
func (d *deletion) shut(i int) {
	if d.levels[i].fd >= 0 {
		unix.Close(d.levels[i].fd)
	}
	d.levels[i].fd = -1
}

// again opens the folder of a level that was closed, and those right above it. It goes down
// to it from the target, by the names and through enter as the first time, and each has to
// be the folder that it was. Never from below: what is above a folder that was moved is
// somebody else's.
func (d *deletion) again(to int) error {
	for i := 1; i <= to; i++ {
		fd, e, err := d.enter(d.levels[i-1].fd, d.levels[i].name)
		if err == nil && e.File() != d.levels[i].file {
			unix.Close(fd)
			err = ErrMoved
		}
		if gone(err) || err == unix.ELOOP {
			err = ErrMoved
		}
		if err != nil {
			return err
		}
		d.shut(i)
		d.levels[i].fd = fd
		// Only the last ones are needed soon.
		if i > 1 && i-1 <= to-openLevels {
			d.shut(i - 1)
		}
	}
	return nil
}

// up deletes the folder that was read to its end, and goes back to the one that has it. It
// returns false when that is nowhere to be found.
func (d *deletion) up() bool {
	last := len(d.levels) - 1
	if d.levels[last-1].fd < 0 {
		// It is read from its start again, without what stays in it.
		if err := d.again(last - 1); err != nil {
			d.Left(d.path(), err)
			return false
		}
	}
	at, in := &d.levels[last], &d.levels[last-1]
	path, name, disk := d.path(), at.name, at.disk
	if len(at.kept) == 0 {
		switch err := unlink(in.fd, name, unix.AT_REMOVEDIR); err {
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
	d.shut(last)
	d.levels = d.levels[:last]
	return true
}
