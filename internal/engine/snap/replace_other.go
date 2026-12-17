//go:build !unix

package snap

// replace does nothing where there are no owners and links to keep apart: the scan is copied
// into the file.
func (d *Draft) replace() bool { return false }
