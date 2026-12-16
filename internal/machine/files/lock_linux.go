package files

import (
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// lockFor is how long Lock waits for other programs.
var lockFor = time.Minute

// Lock keeps other duxt programs from writing to an open file, and with alone also from reading
// it, until it is closed. It waits for those that have it, and after a minute the error says that
// the file is busy. Where the filesystem has no locks, or the file is a pipe, it does nothing.
//
// The lock belongs to the open file. flock(1), under which a job can run duxt with the same
// file, takes one of another kind.
func Lock(f *os.File, alone bool) error {
	how := unix.Flock_t{Type: unix.F_RDLCK, Whence: io.SeekStart}
	if alone {
		how.Type = unix.F_WRLCK
	}
	for start, wait := time.Now(), time.Millisecond; ; wait = min(2*wait, 100*time.Millisecond) {
		err := unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, &how)
		if err != unix.EAGAIN && err != unix.EINTR {
			return nil
		}
		if time.Since(start) > lockFor {
			return &os.PathError{Op: "lock", Path: f.Name(), Err: unix.EBUSY}
		}
		time.Sleep(wait)
	}
}
