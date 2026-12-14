//go:build linux

package reference

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// gnu finds GNU du once and returns its name and its version, like "9.4".
// BusyBox's and the BSDs' du count differently and are not used. Ubuntu 26.04
// installs uutils' du as du and GNU's as gnudu.
var gnu = sync.OnceValues(func() ([2]string, error) {
	for _, name := range []string{"du", "gnudu"} {
		out, err := exec.Command(name, "--version").Output()
		if err != nil {
			continue
		}
		first, _, _ := strings.Cut(string(out), "\n")
		if v, ok := strings.CutPrefix(first, "du (GNU coreutils) "); ok {
			return [2]string{name, v}, nil
		}
	}
	return [2]string{}, errors.New("no GNU du on this machine")
})

// GNUVersion is the version of the machine's GNU du, or why there is none.
func GNUVersion() (string, error) {
	found, err := gnu()
	return found[1], err
}

// GNU measures with GNU du, one run per folder. In a single run du counts a
// file with several links only in the folder it meets first. Run on its own,
// each folder includes the whole file. Freed stays 0, because du does not
// report it.
//
// folders are the paths to measure, from top.
func GNU(top string, folders []string, o Options) (Result, error) {
	res := Result{Folders: map[string]Sizes{}, Complete: true}
	for _, p := range folders {
		disk, ok, err := run(top, p, o)
		if err != nil {
			return Result{}, err
		}
		length, _, err := run(top, p, o, "--apparent-size")
		if err != nil {
			return Result{}, err
		}
		inodes, _, err := run(top, p, o, "--inodes")
		if err != nil {
			return Result{}, err
		}
		res.Folders[p] = Sizes{Disk: disk, Apparent: length, Inodes: inodes}
		res.Complete = res.Complete && ok
	}
	return res, nil
}

// run asks du for one folder. ok is false when du said it could not read all
// of it.
func run(top, folder string, o Options, extra ...string) (n int64, ok bool, err error) {
	found, err := gnu()
	if err != nil {
		return 0, false, err
	}
	// NUL-ended output: a name can hold a line break.
	args := append([]string{"--summarize", "--block-size=1", "--null"}, extra...)
	if o.OneFilesystem {
		args = append(args, "--one-file-system")
	}
	for _, e := range o.Exclude {
		args = append(args, "--exclude="+e)
	}
	cmd := exec.Command(found[0], append(args, "--", folder)...)
	// Run inside the tree, so that the paths given to du are short.
	cmd.Dir = top
	fi, err := os.Lstat(top)
	if err != nil {
		return 0, false, err
	}
	// The top is a file: start in the folder that holds it.
	if !fi.IsDir() {
		cmd.Dir = filepath.Dir(top)
		cmd.Args[len(cmd.Args)-1] = "./" + filepath.Base(top)
	}
	// du's own variables (DU_BLOCK_SIZE, POSIXLY_CORRECT) change its units.
	cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH")}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	runErr := cmd.Run()
	var exit *exec.ExitError
	// du exits with 1 when it could not read everything, and still prints the
	// sizes it has. Any other failure means that it did not run.
	if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1 || out.Len() == 0) {
		return 0, false, fmt.Errorf("du %q: %v: %s", cmd.Args, runErr, errOut.String())
	}
	digits, _, _ := strings.Cut(out.String(), "\t")
	n, err = strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("du %q printed %q", cmd.Args, out.String())
	}
	return n, runErr == nil, nil
}

// GNUCountsFolderLengths reports whether this du adds the length of folders to
// --apparent-size, as versions before 9.2 do: it looks at an empty one.
func GNUCountsFolderLengths(empty string) (bool, error) {
	n, _, err := run(empty, ".", Options{}, "--apparent-size")
	return n > 0, err
}

// GNUCommand is du with arguments of the caller's, to compare its output as text.
func GNUCommand(dir string, args ...string) (*exec.Cmd, error) {
	found, err := gnu()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(found[0], args...)
	cmd.Dir = dir
	cmd.Env = []string{"LC_ALL=C.UTF-8", "PATH=" + os.Getenv("PATH")}
	return cmd, nil
}
