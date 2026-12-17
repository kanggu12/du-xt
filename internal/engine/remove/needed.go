package remove

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/accounts"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// What is never deleted as a whole. What is in these folders can be, a folder or a file at a
// time.
var (
	// ErrSystem is for a folder that the system keeps its own files in, as /usr, and for what
	// has one.
	ErrSystem = errors.New("the system needs it")
	// ErrHome is for the home folder of the user, also of the one behind sudo, and for what has
	// it.
	ErrHome = errors.New("it is your home folder, or has it")
	// ErrShown is for a folder that a bind mount shows somewhere else too, and for what has
	// one: what is deleted here is gone there. /home can be such a place.
	ErrShown = errors.New("it is mounted somewhere else")
	// ErrInUse is for one that a program with mounts of its own has in them, or something in
	// it: a container, or a service.
	ErrInUse = errors.New("a container or a service has it mounted")
	// ErrUnlisted is for one on a mount that the system does not list, as in a chroot. Where
	// else it is shown is not known then.
	ErrUnlisted = errors.New("its filesystem is not among those the system lists as mounted")
)

// SeenError is for one that was mounted somewhere by the time it was to be deleted, after it
// was looked at: Err is ErrShown or ErrInUse, and Where and Programs are as for an Item.
type SeenError struct {
	Err      error
	Where    string
	Programs []Program
}

func (e *SeenError) Error() string { return e.Err.Error() + ": " + e.Where }

func (e *SeenError) Unwrap() error { return e.Err }

// system are the folders of ErrSystem. One that is not on this system is passed over.
var system = []string{
	"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32", "/media", "/mnt", "/opt", "/proc", "/root", "/run",
	"/sbin", "/srv", "/sys", "/tmp", "/usr", "/var",
	"/usr/bin", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/libexec", "/usr/local", "/usr/sbin", "/usr/share",
	"/usr/lib/*-linux-gnu*", "/usr/lib/systemd", "/usr/local/bin",
	"/var/lib", "/var/lib/dpkg", "/var/lib/rpm", "/var/log", "/var/run", "/var/tmp",
	// Where the whole system is in one of them.
	"/gnu", "/gnu/store", "/nix", "/nix/store", "/ostree", "/snap", "/sysroot",
}

// windows are folders of the Windows that a Linux in WSL runs on. Its disks are folders in /mnt,
// and whoever runs this can delete their own files there.
var windows = []string{"Windows", "Program Files*", "ProgramData", "Users", "Users/*"}

// What tells the system this runs on. Tests change them.
var (
	// disks is where WSL has the disks of Windows, and release the kernel's name, which says
	// whether this is WSL.
	disks, release = "/mnt/[a-z]", "/proc/sys/kernel/osrelease"
	// homeOf finds the home folder of a user by number or by name, and usual are the places
	// where most systems have them.
	homeOf, usual = accounts.Home, "/home/*"
)

// patterns are the folders of ErrSystem here.
func patterns() []string {
	b, _ := os.ReadFile(release)
	if !strings.Contains(strings.ToLower(string(b)), "microsoft") {
		return system
	}
	list := slices.Clone(system)
	for _, name := range windows {
		list = append(list, disks+"/"+name)
	}
	return list
}

// homes are the home folders of whoever runs this. With sudo HOME is that of root, and the one
// who typed it has another.
func homes() []string {
	list := []string{os.Getenv("HOME"), os.Getenv("SUDO_HOME")}
	for _, user := range []string{strconv.Itoa(os.Getuid()), os.Getenv("SUDO_UID"), os.Getenv("PKEXEC_UID"), os.Getenv("DOAS_USER")} {
		if user == "" {
			continue
		}
		if home := homeOf(user); home != "" {
			list = append(list, home)
			continue
		}
		// The directory that has the user may not answer. Then it is whose folder it is.
		paths, _ := filepath.Glob(usual)
		for _, path := range paths {
			at, err := files.Open(path, files.Options{Follow: true})
			if err != nil {
				continue
			}
			if strconv.FormatUint(uint64(at.Entry.UID), 10) == user {
				list = append(list, path)
			}
			at.Close()
		}
	}
	return list
}

// needed finds them by what they are and not by their paths, as a link or a mount can show one
// at another place.
func needed() map[tree.File]error {
	found := map[tree.File]error{}
	mark := func(path string, why error) {
		// /bin can be a link to /usr/bin, and nothing starts without either.
		if f, ok := scan.Identify(path, scan.Options{}); ok && found[f] == nil {
			found[f] = why
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil || !filepath.IsAbs(real) {
			return
		}
		for dir := real; ; dir = filepath.Dir(dir) {
			if f, ok := scan.Identify(dir, scan.Options{Options: files.Options{Follow: true}}); ok && found[f] == nil {
				found[f] = why
			}
			if dir == filepath.Dir(dir) {
				return
			}
		}
	}
	for _, pattern := range patterns() {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			mark(path, ErrSystem)
		}
	}
	for _, home := range homes() {
		if filepath.IsAbs(home) {
			mark(home, ErrHome)
		}
	}
	return found
}
