package snap

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
)

// Store is a folder of saved scans: one folder in it for each folder scanned,
// and one file for each scan, named by when it was made.
type Store struct{ Dir string }

// Saved is one saved scan in a store.
type Saved struct {
	Path string
	At   time.Time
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

// Create makes a new file for a scan of top made at a time, and the folders it
// goes in. It is written under a temporary name: Keep gives it its real one.
func (s Store) Create(top string, at time.Time) (f *os.File, keep func() (string, error), err error) {
	dir := s.folder(top)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	f, err = os.CreateTemp(dir, ".saving-*")
	if err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, at.UTC().Format(stamp)+ext)
	keep = func() (string, error) {
		// What was written is on the disk before it has its name, so a crash
		// leaves a whole file or a temporary one.
		if err := f.Sync(); err != nil {
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		return path, os.Rename(f.Name(), path)
	}
	return f, keep, nil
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
		saved = append(saved, Saved{filepath.Join(s.folder(top), n.Name()), at})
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
		if !ok {
			// The answer if every older one was stopped as well.
			found, ok = saved[i], true
		}
		if ended(saved[i].Path) {
			if found != saved[i] {
				passed = found
			}
			return saved[i], passed, true
		}
	}
	return found, Saved{}, ok
}

// ended reports whether the scan in a file ran to its end. The top folder is the
// first in the file, and has the reasons of everything in it. A file that cannot
// be read was not a scan that ended.
func ended(name string) bool {
	f, err := os.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	r, err := Open(f)
	if err != nil {
		return false
	}
	top, ok := r.Next()
	return ok && top.Disk.Why()&ledger.Interrupted == 0
}
