package remove

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// What is never deleted as a whole. What is in these folders can be, a folder or a file at a
// time.
var (
	// ErrSystem is for a folder that the system keeps its own files in, as /usr, and for what
	// has one.
	ErrSystem = errors.New("the system needs it")
	// ErrHome is for the home folder of the user, and for what has it.
	ErrHome = errors.New("it is your home folder, or has it")
)

// system are the folders of ErrSystem. One that is not on this system is passed over.
var system = []string{
	"/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32", "/media", "/mnt", "/opt", "/proc", "/root", "/run",
	"/sbin", "/srv", "/sys", "/tmp", "/usr", "/var",
	"/usr/bin", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/libexec", "/usr/local", "/usr/sbin", "/usr/share",
	"/usr/lib/*-linux-gnu*", "/usr/lib/systemd", "/usr/local/bin",
	"/var/lib", "/var/lib/dpkg", "/var/lib/rpm", "/var/log", "/var/run", "/var/tmp",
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
	for _, pattern := range system {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			mark(path, ErrSystem)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		mark(home, ErrHome)
	}
	return found
}
