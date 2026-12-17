//go:build !linux

package files

import (
	"errors"
	"io/fs"
	"os"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Top is the folder or file asked about.
type Top struct {
	Entry   tree.Entry
	Refused error
	Once    bool
}

// Used is not known here.
func Used(fs.FileInfo) int64 { return 0 }

// Device is not known here.
func Device(fs.FileInfo) uint64 { return 0 }

// Open fails: folders are read on Linux only.
func Open(string, Options) (*Top, error) { return nil, errors.ErrUnsupported }

// Close does nothing.
func (*Top) Close() {}

// Stop does nothing.
func (*Top) Stop() {}

// Most does nothing.
func (*Top) Most(int) {}

// Reader reads folders below a top.
type Reader struct{}

// Reader makes a reader.
func (*Top) Reader() *Reader { return &Reader{} }

// Read fails as Open does.
func (*Reader) Read(Place, Skip, Each) (*Folder, error) { return nil, errors.ErrUnsupported }

// Folder is a folder that was read.
type Folder struct{}

// Keep does nothing.
func (*Folder) Keep(int) {}

// Leave does nothing.
func (*Folder) Leave() {}

// Fixed is false.
func (*Folder) Fixed() bool { return false }

// Elsewhere is none.
func (*Folder) Elsewhere() (int, string) { return 0, "" }

// Close does nothing.
func (*Reader) Close() {}

// Dated fails as Open does.
func Dated(string) (bool, error) { return false, errors.ErrUnsupported }

// Unnamed fails as Open does: the caller gives the file a name then.
func Unnamed(string, uint32, string) (*os.File, error) { return nil, errors.ErrUnsupported }

// Name is not reached without Unnamed.
func Name(*os.File, string) error { return errors.ErrUnsupported }

// Lock does nothing.
func Lock(*os.File, bool) error { return nil }
