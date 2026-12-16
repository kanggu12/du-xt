package files

import "errors"

// What keeps a folder or a file from being deleted, besides what the system says.
var (
	// ErrNoName is for a path that ends in no name of its own, as "/" and ".." do.
	ErrNoName = errors.New("not the name of a folder or a file in another one")
	// ErrMounted is for a place where another filesystem is mounted, or a folder of this
	// one once more, and for a subvolume. What is there belongs to something else.
	ErrMounted = errors.New("another filesystem is mounted there, or a folder of another place")
	// ErrAnother is for a name that something else has by now.
	ErrAnother = errors.New("something else has this name by now")
	// ErrFilling is for a folder that gets new files as fast as it is emptied.
	ErrFilling = errors.New("new files were made in it while it was emptied")
)
