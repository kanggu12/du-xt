package mounts

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Absolute is a path from the root, as filepath.Abs makes it, but for one with a ".." in it.
// That leads to what is above the folder behind a link for the system, and to what is above the
// link in the letters of the path. Where both are the same folder, the letters stay: a folder is
// known by the path that people see for it.
func Absolute(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil || !slices.Contains(strings.Split(path, "/"), "..") {
		return abs, err
	}
	// What is not there is an error when it is read, with the path that was given.
	given, err := os.Stat(path)
	if err != nil {
		return abs, nil
	}
	if i, err := os.Stat(abs); err == nil && os.SameFile(i, given) {
		return abs, nil
	}
	if real, err := resolved(path); err == nil {
		return real, nil
	}
	return abs, nil
}

// resolved is a path from the root and without links, as the table of mounts has it.
func resolved(path string) (string, error) {
	// The links go first: what is above one is not what is above the folder behind it.
	real, err := filepath.EvalSymlinks(path)
	if err != nil || filepath.IsAbs(real) {
		return real, err
	}
	// A shell that went through a link knows the folder it is in by that path.
	in, err := os.Getwd()
	if err != nil {
		return "", err
	}
	// One above it can be closed to this user, as with sudo -u in a folder of root's. The
	// path is most often without links then too.
	if to, err := filepath.EvalSymlinks(in); err == nil {
		in = to
	}
	return filepath.Join(in, real), nil
}
