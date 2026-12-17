package files

import (
	"io/fs"
	"syscall"
)

// Used is when a file was last read or written, in nanoseconds since 1970, as a reader with
// Options.Unused takes it. 0 is not known.
func Used(info fs.FileInfo) int64 {
	// Only what Lstat and ReadDir give has these.
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return max(st.Atim.Nano(), st.Mtim.Nano())
	}
	return 0
}

// Device is the filesystem a file is on, numbered as in Entry.Dev. 0 is not known.
func Device(info fs.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Dev
	}
	return 0
}
