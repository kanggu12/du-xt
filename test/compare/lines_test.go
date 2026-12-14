//go:build linux

package compare

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// TestDuxtWritesWhatDuDoes gives both the same arguments. No line here is about
// something that another line counts as well. There duxt means to differ: it
// measures each on its own, and du leaves out what it has counted before.
func TestDuxtWritesWhatDuDoes(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	if _, err := reference.GNUVersion(); err != nil {
		cannot(t, "%v", err)
	}
	tr := fstree.New(t)
	tr.File("data/big", 3*mb+1)
	tr.File("data/sub/small", 100)
	tr.File("data/sub/deep/er/file", 1023*kb)
	tr.File("data/sub/a.log", 40*kb)
	tr.File("pair/one", 50*kb)
	tr.Link("pair/one", "pair/two")
	tr.Resize("data/sparse", 5*mb)
	tr.File("two words/x\ty", 9*kb)
	tr.File("empty file", 0)
	tr.File("other.log", 20*kb)
	tr.File(".hidden/file", 70*kb)
	tr.Dir("data/empty")
	tr.Symlink("data", "link")
	tr.File("patterns", 0)
	if err := os.WriteFile(filepath.Join(tr.Path, "patterns"), []byte("*.log\n\ndeep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr.Settle()
	// Before 9.2 du adds the folders' own lengths.
	old, err := reference.GNUCountsFolderLengths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	both := func(t *testing.T, args []string) (duOut, duxtOut string) {
		cmd, err := reference.GNUCommand(tr.Path, args...)
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.Output()
		code := 0
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		got, _, gotCode := start(t, bin, tr.Path, args...)
		if gotCode != code {
			t.Errorf("exit code %d, du has %d", gotCode, code)
		}
		return string(out), got
	}
	for _, args := range [][]string{
		{},
		{"."},
		{"data"},
		{"data/"},
		{"data//"},
		{"./data/sub"},
		{"-s", "data", "two words", "empty file"},
		{"-a", "data"},
		{"-a", "two words", "data"},
		{"pair"},
		{"-d", "1", "data"},
		{"-d0", "data"},
		{"--max-depth=2", "-a", "data"},
		{"-s", "-d0", "data"},
		{"-h", "data"},
		{"-sh", "data", "other.log", "empty file"},
		{"--si", "data"},
		{"-k", "data"},
		{"-m", "data"},
		{"-m", "-h", "data"},
		{"-h", "-k", "data"},
		{"-B", "4096", "data"},
		{"-BM", "data"},
		{"-B", "1M", "data"},
		{"-B", "KB", "data"},
		{"-B", "MiB", "data"},
		{"-c", "data", "two words"},
		{"-sc", "data", ".hidden"},
		{"-c", "data"},
		{"-t", "100K", "data"},
		{"-t", "-100K", "data"},
		{"-t", "1M", "-a", "data"},
		{"--inodes", "data"},
		{"--inodes", "-h", "data"},
		{"--inodes", "-h", "-k", "data"},
		{"--inodes", "-BM", "data"},
		{"--inodes", "-s", "."},
		{"-0", "two words"},
		{"-a0", "two words"},
		{"-x", "data"},
		{"-s", "link"},
		{"-s", "link/"},
		{"-sD", "link"},
		{"--exclude=*.log", "data"},
		{"--exclude=*.log", "-s", "other.log", "data"},
		{"--exclude=data/sub", "."},
		{"--exclude=./data/sub", "."},
		{"--exclude=*/data/sub", "."},
		{"--exclude=sub/deep", "data"},
		{"--exclude=er", "--exclude=small", "data"},
		{"-X", "patterns", "-a", "data"},
		{"-s", "data", "gone"},
		{"gone"},
		// With the lengths of folders, which depend on the filesystem, only du
		// from 9.2 on gives the same.
		{"-b", "data"},
		{"-sb", "data/big"},
		{"--apparent-size", "data"},
		{"--apparent-size", "-h", "data"},
		{"-b", "-k", "data"},
		{"-a", "--apparent-size", "-B1", "data"},
		{"--apparent-size", "-t", "2M", "-a", "data"},
	} {
		t.Run(fmt.Sprintf("%q", args), func(t *testing.T) {
			length := slices.ContainsFunc(args, func(a string) bool { return a == "--apparent-size" || a == "-b" })
			if old && length {
				t.Skip("du before 9.2 counts the length of folders")
			}
			want, got := both(t, args)
			// The order within a folder is the filesystem's in du.
			if w, g := inOrder(want), inOrder(got); w != g {
				t.Errorf("duxt writes\n%s\ndu writes\n%s", g, w)
			}
		})
	}

	// Given twice, inside each other, or linked: the total counts it once.
	for _, args := range [][]string{
		{"-sc", "data", "data"},
		{"-sc", "data", "data/sub"},
		{"-c", "data/sub", "data", "data/big"},
		{"-sc", "pair/one", "pair/two"},
		{"-sc", "pair/one", "pair"},
		{"-sc", "--inodes", "pair", "pair/two", "data"},
	} {
		t.Run(fmt.Sprintf("the total of %q", args), func(t *testing.T) {
			want, got := both(t, args)
			if w, g := last(want), last(got); w != g {
				t.Errorf("duxt ends with %q, du with %q", g, w)
			}
		})
	}
}

// last is the last line of an output.
func last(out string) string {
	out = strings.TrimSuffix(out, "\n")
	return out[strings.LastIndexByte(out, '\n')+1:]
}

// inOrder sorts the lines of an output, which end in a line break or a zero byte.
func inOrder(out string) string {
	lines := slices.Sorted(strings.FieldsFuncSeq(out, func(r rune) bool { return r == '\n' || r == 0 }))
	// The ends belong to the output as well.
	return fmt.Sprintf("%s\nline breaks %d, zero bytes %d", strings.Join(lines, "\n"), strings.Count(out, "\n"), strings.Count(out, "\x00"))
}
