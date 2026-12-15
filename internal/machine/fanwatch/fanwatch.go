// Package fanwatch follows what is made, written and deleted on a filesystem,
// with fanotify. It needs root.
package fanwatch

// Change is what happened to one path while it was watched.
type Change struct {
	// Made is set when a file was made there, and Moved when one was moved
	// there. The later of them counts.
	Made, Moved bool
	// Written is set when a program closed it after writing.
	Written bool
	// Deleted is set when the file that was there before the watch was
	// deleted. Moving it away frees nothing, and is left out.
	Deleted bool
	// First is the space an older file took when the first event about it
	// was read, and Measured is set when it was. Only what came before that
	// is unknown.
	First    int64
	Measured bool
	// PID and Name are the last program that changed it. Name is empty when
	// the program ended before it was looked up.
	PID  int
	Name string
}
