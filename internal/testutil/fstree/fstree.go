//go:build linux

// Package fstree makes folders of files for tests, by hand or from random
// operations.
package fstree

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Tree is a folder a test fills. An operation that fails ends the test, so no
// case runs on a tree other than the one it describes.
type Tree struct {
	// Path is the folder, as an absolute path.
	Path string

	t testing.TB
	// root reaches files one path element at a time, so a path may be longer
	// than the system takes in one call.
	root *os.Root
}

// New makes an empty tree, removed when the test ends.
func New(t testing.TB) *Tree {
	t.Helper()
	return At(t, t.TempDir())
}

// At wraps a folder that is there already.
func At(t testing.TB, path string) *Tree {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return &Tree{Path: path, t: t, root: root}
}

// must ends the test on an error from building the tree.
func (tr *Tree) must(err error) {
	tr.t.Helper()
	if err != nil {
		tr.t.Fatalf("building the tree: %v", err)
	}
}

// Dir makes a folder and the ones above it.
func (tr *Tree) Dir(path string) {
	tr.t.Helper()
	tr.must(tr.root.MkdirAll(path, 0o755))
}

// File writes size bytes of data that does not compress, so a filesystem with
// compression gives the file as many blocks as any other.
func (tr *Tree) File(path string, size int64) {
	tr.t.Helper()
	tr.Dir(filepath.Dir(path))
	f, err := tr.root.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	tr.must(err)
	_, err = io.CopyN(f, noise(size), size)
	tr.must(err)
	tr.must(f.Close())
}

// Append adds size bytes to the end of a file.
func (tr *Tree) Append(path string, size int64) {
	tr.t.Helper()
	f, err := tr.root.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	tr.must(err)
	_, err = io.CopyN(f, noise(size), size)
	tr.must(err)
	tr.must(f.Close())
}

// Resize cuts a file off, or makes it longer without giving it blocks.
func (tr *Tree) Resize(path string, size int64) {
	tr.t.Helper()
	f, err := tr.root.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	tr.must(err)
	tr.must(f.Truncate(size))
	tr.must(f.Close())
}

// Punch takes the blocks under part of a file away and leaves its length.
func (tr *Tree) Punch(path string, at, size int64) {
	tr.t.Helper()
	f, err := tr.root.OpenFile(path, os.O_WRONLY, 0)
	tr.must(err)
	// FALLOC_FL_KEEP_SIZE and FALLOC_FL_PUNCH_HOLE. On a filesystem without
	// hole punching the file keeps its blocks.
	if err := syscall.Fallocate(int(f.Fd()), 0x1|0x2, at, size); err != nil && err != syscall.EOPNOTSUPP {
		tr.must(err)
	}
	tr.must(f.Close())
}

// Link gives a file a second name.
func (tr *Tree) Link(path, linked string) {
	tr.t.Helper()
	tr.Dir(filepath.Dir(linked))
	tr.must(tr.root.Link(path, linked))
}

// Symlink makes a symbolic link to target, which need not be there.
func (tr *Tree) Symlink(target, path string) {
	tr.t.Helper()
	tr.Dir(filepath.Dir(path))
	tr.must(tr.root.Symlink(target, path))
}

// Pipe makes a named pipe. Opening one to look at it would wait forever.
func (tr *Tree) Pipe(path string) {
	tr.t.Helper()
	tr.Dir(filepath.Dir(path))
	tr.must(syscall.Mkfifo(filepath.Join(tr.Path, path), 0o644))
}

// Socket makes a Unix socket file, as running services leave all over /run.
func (tr *Tree) Socket(path string) {
	tr.t.Helper()
	tr.Dir(filepath.Dir(path))
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(tr.Path, path), Net: "unix"})
	tr.must(err)
	// Keep the file when the listener goes: the file is what is measured.
	l.SetUnlinkOnClose(false)
	tr.must(l.Close())
}

// Mode sets a file's or folder's permissions.
func (tr *Tree) Mode(path string, mode os.FileMode) {
	tr.t.Helper()
	tr.must(tr.root.Chmod(path, mode))
}

// Touch sets a file's last access and write to t.
func (tr *Tree) Touch(path string, t time.Time) {
	tr.t.Helper()
	tr.must(tr.root.Chtimes(path, t, t))
}

// Settle has the filesystem write everything out. Delayed allocation can still
// change block counts until then, and the tools compared run one after another.
func (tr *Tree) Settle() {
	tr.t.Helper()
	d, err := os.Open(tr.Path)
	tr.must(err)
	defer d.Close()
	// syncfs: this filesystem only, not every disk of the machine.
	if _, _, errno := syscall.Syscall(sysSyncfs, d.Fd(), 0, 0); errno != 0 {
		tr.must(errno)
	}
}

// noise is a stream of bytes that look random and are the same every time.
func noise(seed int64) io.Reader {
	var key [32]byte
	// The length seeds it, so files of different lengths differ from the
	// first byte and no filesystem stores their blocks once.
	copy(key[:], fmt.Sprint(seed))
	return rand.NewChaCha8(key)
}
