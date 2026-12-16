// Package procs lists the files that running programs hold open.
package procs

import "github.com/kanggu12/du-xt/internal/machine/mounts"

// Open is one file a program holds open.
type Open struct {
	PID int
	// Path is the path the program sees. A program in a container sees the
	// files of its own root, and Contained is then set. Apart is set as well
	// when only its mounts are its own, as those of a service with a /tmp of its
	// own are: the path can lead to another file here.
	Path             string
	Contained, Apart bool
	// Unnamed is set when the name it was opened by was deleted, and when the path is
	// too long for the kernel to tell. It is empty then.
	Unnamed bool
	// Mount is the mount it was opened on, as the program sees it.
	Mount mounts.Mount
	// Writing is set when the program opened it for writing.
	Writing bool
	// Dev and Ino say which file it is. Links is 0 for a file that was deleted
	// and takes its space until the last program closes it.
	Dev, Ino uint64
	Links    uint64
	// Disk is the space it takes, and Born when it was made in nanoseconds
	// since 1970, or 0 where the filesystem does not record that.
	Disk int64
	Born int64
}

// Apart is a program with mounts of its own, and the table of them.
type Apart struct {
	PID    int
	Mounts []mounts.Mount
}
