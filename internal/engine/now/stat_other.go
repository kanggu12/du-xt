//go:build !linux

package now

// found is what stat says of a file.
type found struct {
	key   key
	disk  int64
	born  int64
	links uint64
}

// stat finds nothing: Run fails before it is needed.
func stat(string) (found, bool) { return found{}, false }
