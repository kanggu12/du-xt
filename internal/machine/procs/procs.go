// Package procs lists the files that running programs hold open.
package procs

// Open is one file a program holds open.
type Open struct {
	PID int
	// Path is the path the program sees. A program in a container sees the
	// files of its own root, and Contained is then set.
	Path      string
	Contained bool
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
