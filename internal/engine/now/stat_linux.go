package now

import "golang.org/x/sys/unix"

// found is what stat says of a file.
type found struct {
	key   key
	disk  int64
	born  int64
	links uint64
}

// stat looks at a regular file by its path. ok is false for anything else.
func stat(path string) (found, bool) {
	var st unix.Statx_t
	if unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_TYPE|unix.STATX_INO|unix.STATX_NLINK|unix.STATX_BLOCKS|unix.STATX_BTIME, &st) != nil {
		return found{}, false
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return found{}, false
	}
	f := found{key: key{dev: unix.Mkdev(st.Dev_major, st.Dev_minor), ino: st.Ino}, disk: int64(st.Blocks) * 512, links: uint64(st.Nlink)}
	if st.Mask&unix.STATX_BTIME != 0 {
		f.born = st.Btime.Sec*1e9 + int64(st.Btime.Nsec)
		f.key.born = f.born
	}
	return f, true
}
