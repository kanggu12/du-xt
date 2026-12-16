package files

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Probe is how fast a filesystem answered: the time to list a folder, and the
// time of each question about one of its names.
type Probe struct {
	// List is the time to open the folder and read its names.
	List time.Duration
	// Asks are the times of the questions about each name, in the order of
	// the folder.
	Asks []time.Duration
	// Refused is how many names were refused, whose times say nothing.
	Refused int
}

// Ask lists a folder and asks about up to most of its names, one at a time, as
// a scan with one reader would. A network filesystem answers each over the
// network, so the times are what a scan of it waits for.
func Ask(path string, most int) (Probe, error) {
	var p Probe
	// Opening a pipe would wait for a program that writes to it.
	if i, err := os.Stat(path); err == nil && !i.IsDir() {
		return p, &fs.PathError{Op: "open", Path: path, Err: syscall.ENOTDIR}
	}
	start := time.Now()
	f, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer f.Close()
	// ReadDir reads the names without asking about each.
	names, err := f.ReadDir(most)
	p.List = time.Since(start)
	// An empty folder ends at once, with nothing more to time.
	if err != nil && !errors.Is(err, io.EOF) {
		return p, err
	}
	var refused error
	for _, n := range names {
		t := time.Now()
		_, err := os.Lstat(filepath.Join(path, n.Name()))
		took := time.Since(t)
		// A name deleted in between is still an answer, and is timed too.
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			p.Refused++
			refused = cmp.Or(refused, err)
			continue
		}
		p.Asks = append(p.Asks, took)
	}
	// A scan goes on after a name that was refused, and so does this. With every
	// name refused there is nothing to tell.
	if len(p.Asks) == 0 {
		return p, refused
	}
	return p, nil
}
