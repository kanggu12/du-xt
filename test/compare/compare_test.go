//go:build linux

// Package compare compares duxt with GNU du and with a slow reference, on
// folders that disk usage tools have measured wrong.
//
// The reference is checked against GNU du, and each case with the faults it has
// to notice. duxt is compared when DUXT names its binary, as `make compare`
// does.
package compare

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

const (
	// envDuxt names the duxt to compare.
	envDuxt = "DUXT"
	// envAll makes a case that cannot run here fail. CI sets it, because a
	// skipped case is easy to miss there.
	envAll = "COMPARE_ALL"
	// envInside is set in a test process started for one case.
	envInside = "COMPARE_INSIDE"
)

func TestTheReferenceAgreesWithGNUdu(t *testing.T) {
	if v, err := reference.GNUVersion(); err != nil {
		cannot(t, "%v", err)
	} else {
		t.Logf("GNU du %s", v)
	}
	each(t, func(t *testing.T, c testCase, tr *fstree.Tree, top string) {
		want := measure(t, top, c.opts, reference.Faults{})
		// The path is an argument to du, which refuses one this long.
		folders := slices.DeleteFunc(sorted(want), func(p string) bool { return len(p) > 4000 || c.topOnly && p != "." })
		got, err := reference.GNU(top, folders, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got.Complete != want.Complete {
			t.Errorf("complete: GNU du says %v, the reference %v", got.Complete, want.Complete)
		}
		old, err := reference.GNUCountsFolderLengths(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range folders {
			g, w := got.Folders[p], want.Folders[p]
			if g.Disk != w.Disk {
				t.Errorf("%q: GNU du says %d bytes on disk, the reference %d", p, g.Disk, w.Disk)
			}
			if g.Inodes != w.Inodes {
				t.Errorf("%q: GNU du says %d files and folders, the reference %d", p, g.Inodes, w.Inodes)
			}
			// Before 9.2 du added the folders' own lengths, so it says more.
			if g.Apparent != w.Apparent && (!old || g.Apparent < w.Apparent) {
				t.Errorf("%q: GNU du says %d bytes long, the reference %d", p, g.Apparent, w.Apparent)
			}
		}
	})
}

func TestEveryCaseCatchesItsFaults(t *testing.T) {
	// Every fault has to be in the list of some case.
	caught := map[string]bool{}
	for _, c := range cases {
		for _, f := range c.catches {
			if _, ok := faults[f]; !ok {
				t.Errorf("%s: there is no fault %q", c.name, f)
			}
			caught[f] = true
		}
	}
	for f := range faults {
		if !caught[f] {
			t.Errorf("no case catches %q", f)
		}
	}
	each(t, func(t *testing.T, c testCase, tr *fstree.Tree, top string) {
		want := measure(t, top, c.opts, reference.Faults{})
		for _, f := range c.catches {
			got := measure(t, top, c.opts, faults[f])
			var left error
			if c.traces != nil {
				left = c.traces(tr)
			}
			if len(differences(want, got)) == 0 && left == nil {
				t.Errorf("a tool that %s passes this case", f)
			}
		}
	})
}

func TestDuxtAgreesWithTheReference(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	each(t, func(t *testing.T, c testCase, tr *fstree.Tree, top string) {
		want := measure(t, top, c.opts, reference.Faults{})
		got := duxt(t, bin, top, c.opts)
		for _, d := range differences(want, got) {
			t.Error(d)
		}
	})
}

// each runs f on every case's tree and on random ones, in the process the
// case needs.
func each(t *testing.T, f func(t *testing.T, c testCase, tr *fstree.Tree, top string)) {
	all := slices.Clone(cases)
	// The seed is in the name of the case, so a tree that fails can be built
	// again.
	for seed := range uint64(8) {
		all = append(all, testCase{
			name:  fmt.Sprintf("random tree %d", seed),
			build: func(t *testing.T, tr *fstree.Tree) { tr.Random(seed, 150) },
		})
	}
	for _, c := range all {
		t.Run(c.name, func(t *testing.T) {
			if !inside(t, c.needs) {
				return
			}
			tr := fstree.New(t)
			c.build(t, tr)
			tr.Settle()
			f(t, c, tr, filepath.Join(tr.Path, c.top))
			if c.traces != nil {
				if err := c.traces(tr); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

// measure asks the reference, with or without a fault.
func measure(t *testing.T, top string, o reference.Options, f reference.Faults) reference.Result {
	t.Helper()
	res, err := reference.Measure(top, o, f)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// differences says where two results disagree, one line each, by folder.
func differences(want, got reference.Result) []string {
	var out []string
	if want.Complete != got.Complete {
		out = append(out, fmt.Sprintf("complete is %v, want %v", got.Complete, want.Complete))
	}
	paths := append(sorted(want), sorted(got)...)
	slices.Sort(paths)
	for _, p := range slices.Compact(paths) {
		w, wanted := want.Folders[p]
		g, given := got.Folders[p]
		switch {
		case !given:
			out = append(out, fmt.Sprintf("%s: missing", short(p)))
		case !wanted:
			out = append(out, fmt.Sprintf("%s: there is no such folder", short(p)))
		default:
			for _, v := range []struct {
				what      string
				want, got int64
			}{
				{"on disk", w.Disk, g.Disk},
				{"long", w.Apparent, g.Apparent},
				{"freed", w.Freed, g.Freed},
				{"as files and folders", w.Inodes, g.Inodes},
			} {
				if v.want != v.got {
					out = append(out, fmt.Sprintf("%s: %d %s, want %d (%+d)", short(p), v.got, v.what, v.want, v.got-v.want))
				}
			}
		}
	}
	return out
}

// short quotes a path, cut in the middle when it is a very long one.
func short(p string) string {
	if len(p) > 120 {
		p = p[:50] + "..." + p[len(p)-50:]
	}
	return strconv.Quote(p)
}

// sorted lists a result's folders in order, the top first.
func sorted(r reference.Result) []string {
	return slices.SortedFunc(maps.Keys(r.Folders), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})
}

// cannot skips a case this machine cannot run, or fails it where every case
// has to run.
func cannot(t *testing.T, format string, args ...any) {
	t.Helper()
	if os.Getenv(envAll) != "" {
		t.Fatalf(format, args...)
	}
	t.Skipf(format, args...)
}

// inside reports whether this process is what the case needs. If not, it runs
// the same case in a process that is, and gives its result.
func inside(t *testing.T, needs runAs) bool {
	t.Helper()
	root := os.Geteuid() == 0
	if needs == anyone || os.Getenv(envInside) != "" || (needs == stranger && !root) {
		return true
	}
	attr := &syscall.SysProcAttr{}
	switch needs {
	case mounter:
		attr.Cloneflags = syscall.CLONE_NEWNS
		// Without root, a user namespace gives the right to mount in it.
		if !root {
			attr.Cloneflags |= syscall.CLONE_NEWUSER
			attr.UidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}}
			attr.GidMappings = []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}}
		}
	case stranger:
		// The user "nobody", who owns nothing.
		attr.Credential = &syscall.Credential{Uid: 65534, Gid: 65534}
	}
	// The test binary and duxt can be in folders that are closed to another
	// user, so both are copied to one that is open.
	dir, err := os.MkdirTemp("", "compare")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	env := append(os.Environ(), envInside+"=1", "TMPDIR="+filepath.Join(dir, "tmp"))
	if err := errors.Join(os.Chmod(dir, 0o755), os.Mkdir(filepath.Join(dir, "tmp"), 0o777), os.Chmod(filepath.Join(dir, "tmp"), 0o777)); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyProgram(t, self, filepath.Join(dir, "compare.test"))
	if bin := os.Getenv(envDuxt); bin != "" {
		copyProgram(t, bin, filepath.Join(dir, "duxt"))
		env = append(env, envDuxt+"="+filepath.Join(dir, "duxt"))
	}
	// The exact case: -test.run takes a pattern for each part of the name.
	var parts []string
	for part := range strings.SplitSeq(t.Name(), "/") {
		parts = append(parts, "^"+quoteMeta(part)+"$")
	}
	cmd := exec.Command(filepath.Join(dir, "compare.test"), "-test.run", strings.Join(parts, "/"), "-test.v")
	cmd.SysProcAttr, cmd.Env, cmd.Dir = attr, env, dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		// Some systems keep user namespaces from ordinary programs.
		cannot(t, "no process for this case: %v", err)
	}
	err = cmd.Wait()
	switch {
	case err != nil:
		t.Errorf("in its own process: %v\n%s", err, out.String())
	// A pattern that matches no test passes as well.
	case !strings.Contains(out.String(), "--- PASS: "+t.Name()):
		t.Errorf("in its own process the case did not run:\n%s", out.String())
	}
	return false
}

// quoteMeta keeps a case's name from being read as a pattern. It covers the
// signs used in the names here.
func quoteMeta(s string) string {
	return strings.NewReplacer("(", `\(`, ")", `\)`, ".", `\.`, "+", `\+`).Replace(s)
}

// copyProgram copies a program to where another user can run it.
func copyProgram(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close(), os.Chmod(to, 0o755)); err != nil {
		t.Fatal(err)
	}
}
