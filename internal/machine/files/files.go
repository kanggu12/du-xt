// Package files reads folders: the names in them and the size of each.
package files

import "github.com/kanggu12/du-xt/internal/core/tree"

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
}

// Skip is asked about every name before it is measured, and leaves it out when it
// returns true.
type Skip func(name []byte) bool

// Each is called for every name in a folder. With an error, only the name is
// known, and whether it is a folder. It returns false to stop reading.
type Each func(e tree.Entry, err error) bool
