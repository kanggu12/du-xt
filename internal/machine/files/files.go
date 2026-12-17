// Package files reads folders: the names in them and the size of each.
package files

import (
	"errors"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// Options say how to read.
type Options struct {
	// Follow reads the folder a symbolic link leads to when the path given is
	// a link. Links found inside are never followed.
	Follow bool
	// OneFilesystem does not read a folder that is on another filesystem than
	// the top.
	OneFilesystem bool
	// Times asks for when each file was made and last written.
	Times bool
	// Rights finds out of each folder whether this user can delete what is in it, for
	// Folder.Fixed.
	Rights bool
	// Readers is how many readers there will be. While some of them have no folder,
	// others can be helped with a large one. 0 is none to help.
	Readers int
	// Unused leaves out the files that were read or written after this moment, in
	// nanoseconds since 1970. Folders stay. 0 leaves out none.
	Unused int64
}

// Place says where a folder below the top is. The zero value is the top.
type Place struct {
	// Path is the way to it from the top, and Name the last part.
	Path, Name string
	// File says which folder it was when its name was read.
	File tree.File
	// In is the folder that has it, as Read returned it.
	In *Folder
}

// ErrMoved is for a folder that its path does not lead to any more, while the folder
// it was in is not there either. It was deleted with that one, or is somewhere else
// now.
var ErrMoved = errors.New("moved or deleted during the scan, or a folder above it was")

// ErrImpossible is for a file that is said to take more space than any disk has.
var ErrImpossible = errors.New("says it takes more space than any disk has")

// ErrStopped is for a folder that was not read to its end because of Top.Stop.
var ErrStopped = errors.New("stopped")

// Skip is asked about every name before it is measured, and leaves it out when it
// returns true.
type Skip func(name []byte) bool

// Each is called for every name in a folder. With an error, only the name is
// known, and whether it is a folder. It returns false to stop reading.
type Each func(e tree.Entry, err error) bool
