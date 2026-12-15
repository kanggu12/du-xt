package files

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// Unnamed makes a file in a folder that has no name there, to be written before anybody can
// see it. The kernel takes it away with the program, however that ends. shown is what
// errors call it. Not every filesystem can do this, and without /proc there is no way to
// give the file a name later, which is an error here as well.
func Unnamed(dir string, perm uint32, shown string) (*os.File, error) {
	fd, err := retry(func() (int, error) {
		return unix.Open(dir, unix.O_TMPFILE|unix.O_RDWR|unix.O_CLOEXEC, perm)
	})
	if err != nil {
		return nil, &os.PathError{Op: "create", Path: shown, Err: err}
	}
	var st unix.Stat_t
	if err := unix.Stat(byNumber(fd), &st); err != nil {
		unix.Close(fd)
		return nil, &os.PathError{Op: "create", Path: shown, Err: err}
	}
	return os.NewFile(uintptr(fd), shown), nil
}

// byNumber is the path of an open file that has no other.
func byNumber(fd int) string { return "/proc/self/fd/" + strconv.Itoa(fd) }

// Name gives such a file its name. One that has the name already is an error, and stays.
func Name(f *os.File, path string) error {
	err := unix.Linkat(unix.AT_FDCWD, byNumber(int(f.Fd())), unix.AT_FDCWD, path, unix.AT_SYMLINK_FOLLOW)
	if err != nil {
		return &os.PathError{Op: "create", Path: path, Err: err}
	}
	return nil
}
