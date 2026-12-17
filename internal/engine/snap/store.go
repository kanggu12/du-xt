package snap

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// Store is a folder of saved scans: one folder in it for each folder scanned,
// and one file for each scan, named by when it was made.
type Store struct{ Dir string }

// Saved is one saved scan in a store.
type Saved struct {
	Path string
	At   time.Time
	// Damaged is set by Choose on one that it passed over because it could not be read to
	// its end. The others it passes over were stopped.
	Damaged bool
}

// stamp is the form of the time in a file's name: in UTC, so that the names sort
// as the times do.
const stamp = "20060102T150405.000000000Z"

// ext ends the name of every saved scan.
const ext = ".duxt"

// DefaultStore is the store in the folder for state of the XDG base directory
// specification: $XDG_STATE_HOME/duxt/saved, or ~/.local/state/duxt/saved.
func DefaultStore() (Store, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return Store{filepath.Join(dir, "duxt", "saved")}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, err
	}
	return Store{filepath.Join(home, ".local", "state", "duxt", "saved")}, nil
}

// folder is where the scans of top are.
func (s Store) folder(top string) string { return filepath.Join(s.Dir, escape(top)) }

// longest is the longest name escape gives. Most filesystems take 255 bytes.
const longest = 200

// escape makes a path one name that people can read: every byte but letters,
// digits, '.', '-' and '_' becomes %XX, so "/srv" is "%2Fsrv". A name that would
// be too long keeps its start, and a hash of the whole path tells it apart.
func escape(path string) string {
	var b strings.Builder
	for i := range len(path) {
		switch c := path[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9', c == '.' || c == '-' || c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	name := b.String()
	// "." and ".." are folders already.
	if name == "." || name == ".." {
		name = "%2E" + name[1:]
	}
	if len(name) <= longest {
		return name
	}
	sum := sha256.Sum256([]byte(path))
	return name[:longest-33] + "~" + hex.EncodeToString(sum[:16])
}

// Draft is a saved scan being written. It has no name until Keep gives it one, or a
// temporary one where the filesystem knows no files without, so that a write that fails,
// most often on a full disk, harms no older file and leaves nothing behind.
type Draft struct {
	*os.File
	// path is the name it gets, and temp whether it has another until then.
	path string
	temp bool
	// stored is set in the store, where the folder it is in is duxt's own, and over
	// when there is a file that it is to be copied into.
	stored, over bool
	// unnamed is set while it has no name at all.
	unnamed bool
}

// unnamed is files.Unnamed, or what a test has in its place.
var unnamed = files.Unnamed

// drafting starts the name of a draft in the store, and stale is the age at which one
// was left by a program that was killed: no scan is written for as long.
const (
	drafting = ".saving-"
	stale    = 24 * time.Hour
)

// Create starts the file for a scan of top made at a time, and makes the folders it
// goes in.
func (s Store) Create(top string, at time.Time) (d *Draft, err error) {
	err = whileGone(func() error {
		d, err = s.create(top, at)
		return err
	})
	return d, err
}

// whileGone does something that makes the folder in the store for it, and does it again when that
// folder was gone before its end. The folder of a first scan goes with a scan of another program
// that failed, as this one cannot be seen in it. It can do so more than once.
func whileGone(do func() error) (err error) {
	for range 1000 {
		// MkdirAll says that the folder exists when it was there and then was not.
		if err = do(); !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	return err
}

// create is one try of Create.
func (s Store) create(top string, at time.Time) (*Draft, error) {
	dir := s.folder(top)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// The drafts of programs that were killed take space, and have no reader.
	if names, err := os.ReadDir(dir); err == nil {
		for _, n := range names {
			if i, err := n.Info(); err == nil && strings.HasPrefix(n.Name(), drafting) && time.Since(i.ModTime()) > stale {
				os.Remove(filepath.Join(dir, n.Name()))
			}
		}
	}
	path := filepath.Join(dir, at.UTC().Format(stamp)+ext)
	if f, err := unnamed(dir, 0o600, path); err == nil {
		return &Draft{File: f, path: path, stored: true, unnamed: true}, nil
	}
	f, err := os.CreateTemp(dir, drafting+"*")
	if err != nil {
		return nil, err
	}
	return &Draft{File: f, path: path, temp: true, stored: true}, nil
}

// CreateAt starts the file for a scan under a name of the caller's. A file that is there
// keeps its owner, its rights and its other names. Once the scan is whole it takes the
// file's place, where that keeps them all, or else it is copied into the file.
func CreateAt(name string) (*Draft, error) {
	i, err := os.Stat(name)
	switch {
	case err == nil && !i.Mode().IsRegular():
		// A pipe or a device is written to as it is.
		f, err := os.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return nil, &fs.PathError{Op: "create", Path: name, Err: reason(err)}
		}
		return &Draft{File: f, path: name}, nil
	case err == nil:
		// One that may not be written to stays as it is.
		old, err := os.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return nil, &fs.PathError{Op: "create", Path: name, Err: reason(err)}
		}
		old.Close()
		f, temp, err := beside(name)
		if errors.Is(err, fs.ErrPermission) {
			temp = true
			// A file can be writable in a folder that is not.
			f, err = os.CreateTemp("", drafting+"*")
		}
		if err != nil {
			return nil, &fs.PathError{Op: "create", Path: name, Err: reason(err)}
		}
		return &Draft{File: f, path: name, temp: temp, over: true}, nil
	case !errors.Is(err, fs.ErrNotExist):
		return nil, &fs.PathError{Op: "create", Path: name, Err: reason(err)}
	}
	// A link that leads to nothing yet gets its file where it points.
	for range 40 {
		to, err := os.Readlink(name)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(name), to)
		}
		name = to
	}
	f, temp, err := beside(name)
	if err != nil {
		return nil, &fs.PathError{Op: "create", Path: name, Err: reason(err)}
	}
	return &Draft{File: f, path: name, temp: temp, unnamed: !temp}, nil
}

// beside makes a draft in the folder of a file. temp is set when it needs a name there. The
// program and the time make one of its own then. os.CreateTemp would let only the owner
// read it, and this is to be a file as any other.
func beside(name string) (f *os.File, temp bool, err error) {
	if f, err := unnamed(filepath.Dir(name), 0o666, name); err == nil {
		return f, false, nil
	}
	draft := filepath.Join(filepath.Dir(name), fmt.Sprintf("%s%d-%d", drafting, os.Getpid(), time.Now().UnixNano()))
	f, err = os.OpenFile(draft, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
	return f, true, err
}

// reason is the system's own word in an error about a file.
func reason(err error) error {
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		return e.Err
	}
	return err
}

// replace puts a whole draft in the place of the file that is there, at once, when nothing of
// that file is lost by it: it has no other names, it is the program's own, it has no extended
// attributes such as an ACL, and the draft is in its folder. It reports whether it did.
func (d *Draft) replace() bool {
	// A link to the file stays a link to it.
	path, err := filepath.EvalSymlinks(d.path)
	if err != nil {
		return false
	}
	var old unix.Stat_t
	if unix.Stat(path, &old) != nil || old.Mode&unix.S_IFMT != unix.S_IFREG || old.Nlink != 1 || int(old.Uid) != os.Geteuid() {
		return false
	}
	if n, err := unix.Listxattr(path, nil); err != nil || n > 0 {
		return false
	}
	// The file's rights and group, and what was written on the disk before it has the name.
	fd := int(d.Fd())
	if unix.Fchmod(fd, uint32(old.Mode&0o7777)) != nil || unix.Fchown(fd, -1, int(old.Gid)) != nil || d.Sync() != nil {
		return false
	}
	// A draft without a name gets one beside the file first.
	draft := d.Name()
	if !d.temp {
		draft = filepath.Join(filepath.Dir(path), fmt.Sprintf("%s%d-%d", drafting, os.Getpid(), time.Now().UnixNano()))
		if files.Name(d.File, draft) != nil {
			return false
		}
	} else if filepath.Dir(draft) != filepath.Dir(path) {
		return false
	}
	if os.Rename(draft, path) != nil {
		// One that was named here goes, and Drop takes the other.
		if !d.temp {
			os.Remove(draft)
		}
		return false
	}
	return true
}

// copyOver writes a whole draft into the file that is there. What goes past the end of the
// old scan is written first: a disk that is full says so then, with the old scan as it was,
// as a reader stops at its end. The rest goes where the file has its space already.
func (d *Draft) copyOver() error {
	size, err := d.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(d.path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	// Two that write at once would leave a mix of both.
	if err := files.Lock(f, true); err != nil {
		return err
	}
	i, err := f.Stat()
	if err != nil {
		return err
	}
	old := min(i.Size(), size)
	part := func(from, to int64) error {
		_, err := io.Copy(io.NewOffsetWriter(f, from), io.NewSectionReader(d.File, from, to-from))
		return err
	}
	if err = part(old, size); err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Truncate(i.Size())
		return err
	}
	if err := part(0, old); err != nil {
		return err
	}
	if err := f.Truncate(size); err != nil {
		return err
	}
	return f.Sync()
}

// named is an error of the draft with the name that the file was to get. Its own is
// gone by the time anyone reads it.
func (d *Draft) named(err error) error {
	if e := (*fs.PathError)(nil); errors.As(err, &e) && e.Path == d.Name() {
		return &fs.PathError{Op: e.Op, Path: d.path, Err: e.Err}
	}
	if e := (*os.LinkError)(nil); errors.As(err, &e) {
		return &fs.PathError{Op: e.Op, Path: d.path, Err: e.Err}
	}
	return err
}

// Write is File's, with the name that the file is to get in its errors.
func (d *Draft) Write(b []byte) (int, error) {
	n, err := d.File.Write(b)
	return n, d.named(err)
}

// Keep gives the file its name, and returns it.
func (d *Draft) Keep() (string, error) {
	if !d.temp && !d.over && !d.unnamed {
		return d.path, d.Close()
	}
	if d.over {
		var err error
		if !d.replace() {
			err = d.copyOver()
		}
		d.Drop()
		if err != nil {
			return "", &fs.PathError{Op: "write", Path: d.path, Err: reason(err)}
		}
		return d.path, nil
	}
	// What was written is on the disk before it has its name, so a crash leaves
	// a whole file or a draft. A full disk can say so only here.
	err := d.Sync()
	if d.unnamed {
		if err == nil {
			err = d.name()
		}
		d.Close()
		if err != nil {
			return "", d.named(err)
		}
		return d.path, nil
	}
	if closing := d.Close(); err == nil {
		err = closing
	}
	if err == nil {
		err = os.Rename(d.Name(), d.path)
	}
	if err != nil {
		os.Remove(d.Name())
		return "", d.named(err)
	}
	return d.path, nil
}

// name gives a draft without one its name. Another file can have it by now: the scan is
// copied into that then.
func (d *Draft) name() error {
	taken := false
	name := func() error {
		err := files.Name(d.File, d.path)
		if taken = errors.Is(err, fs.ErrExist); taken {
			return nil
		}
		return err
	}
	err := name()
	if d.stored && errors.Is(err, fs.ErrNotExist) {
		err = whileGone(func() error {
			if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
				return err
			}
			return name()
		})
	}
	if taken {
		return d.copyOver()
	}
	return err
}

// Drop ends a draft that could not be written, and takes its space back.
func (d *Draft) Drop() {
	d.Close()
	if d.temp {
		os.Remove(d.Name())
	}
	if d.stored {
		// The folder made for a first scan goes as well. One with anything in
		// it stays, as Remove refuses that.
		os.Remove(filepath.Dir(d.Name()))
	}
}

// List returns the saved scans of top, the oldest first.
func (s Store) List(top string) ([]Saved, error) {
	names, err := os.ReadDir(s.folder(top))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var saved []Saved
	for _, n := range names {
		at, err := time.Parse(stamp, strings.TrimSuffix(n.Name(), ext))
		// Anything else in the folder is left alone.
		if err != nil || !strings.HasSuffix(n.Name(), ext) {
			continue
		}
		saved = append(saved, Saved{Path: filepath.Join(s.folder(top), n.Name()), At: at})
	}
	slices.SortFunc(saved, func(a, b Saved) int { return a.At.Compare(b.At) })
	return saved, nil
}

// Choose returns the scan to compare with: the newest one made at the time or
// before it that ran to its end. A scan that was stopped has only part of the
// folders, and would hide the whole one before it. It is taken when there is no
// other. ok is false when there is none from that time.
//
// passed is the newest scan that was passed over, with no Path when none was. A
// scan that ran to its end and could not read a folder is not passed over: for
// many people every scan is like that.
func Choose(saved []Saved, at time.Time) (found, passed Saved, ok bool) {
	for i := len(saved) - 1; i >= 0; i-- {
		if saved[i].At.After(at) {
			continue
		}
		whole, damaged := ended(saved[i].Path)
		if !ok {
			// The answer if every older one was stopped as well.
			found, ok = saved[i], true
			found.Damaged = damaged
		}
		if whole {
			if found.Path != saved[i].Path {
				passed = found
			}
			return saved[i], passed, true
		}
	}
	found.Damaged = false
	return found, Saved{}, ok
}

// ended reports whether the scan in a file ran to its end, and damaged whether it cannot be
// read to its end: that was not a scan that ended either. The top folder is the first in the
// file, and has the reasons of everything in it.
func ended(name string) (whole, damaged bool) {
	f, err := os.Open(name)
	if err != nil {
		return false, true
	}
	defer f.Close()
	r, err := Open(f)
	if err != nil {
		return false, true
	}
	top, ok := r.Next()
	// The rest is read as well: a file that was damaged later has no scan to compare with.
	for more := ok; more; _, more = r.Next() {
	}
	if !ok || r.Err() != nil {
		return false, true
	}
	return top.Disk.Why()&ledger.Interrupted == 0, false
}
