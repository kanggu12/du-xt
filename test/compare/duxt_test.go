//go:build linux

package compare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kanggu12/du-xt/internal/testutil/fstree"
	"github.com/kanggu12/du-xt/internal/testutil/reference"
)

// Exit codes of duxt. 1 is also GNU du's for "some of it could not be read".
const (
	exitDone       = 0 // everything was measured
	exitIncomplete = 1 // part of it was not, or the command failed
	exitUsage      = 2 // the command line is wrong
	exitOver       = 3 // `duxt check`: measured, and over the limit
)

// report is duxt's --json output, as far as the comparison reads it.
type report struct {
	Schema   int  `json:"schema"`
	Complete bool `json:"complete"`
	Folders  []struct {
		// Path is from the folder measured, "." for that folder itself.
		Path string `json:"path"`
		// PathBase64 has the bytes of a path that is not UTF-8, which JSON text
		// cannot hold. Path is then an approximation for reading.
		PathBase64 []byte `json:"path_base64"`
		Disk       size   `json:"disk"`
		Apparent   size   `json:"apparent"`
		Freed      size   `json:"freed"`
		Inodes     size   `json:"inodes"`
	} `json:"folders"`
}

// size is one range of bytes. An end that is not known is null.
type size struct {
	Min *int64   `json:"min"`
	Max *int64   `json:"max"`
	Why []string `json:"why"`
}

// check returns the lowest value. A size has to be exact, or open above with a
// reason.
func (s size) check() (int64, error) {
	switch {
	case s.Min == nil:
		return 0, errors.New("has no lowest value")
	case s.Max != nil && *s.Max == *s.Min && len(s.Why) == 0:
		return *s.Min, nil
	case s.Max == nil && len(s.Why) > 0:
		return *s.Min, nil
	}
	return *s.Min, fmt.Errorf("is neither exact nor open with a reason (max %v, why %q)", s.Max, s.Why)
}

// start runs duxt and returns its output and exit code. The trees here are
// small, so a run of 30 seconds is stuck.
func start(t *testing.T, bin, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	// Keep the settings and saved scans of this user out of the test.
	home := filepath.Join(t.TempDir(), "home")
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_STATE_HOME="+home, "XDG_CONFIG_HOME="+home, "LC_ALL=C.UTF-8")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("duxt %q: %v", args, err)
	}
	if ctx.Err() != nil {
		t.Fatalf("duxt %q did not end", args)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

// duxt measures a folder with duxt.
func duxt(t *testing.T, bin, top string, o reference.Options) reference.Result {
	t.Helper()
	args := []string{"--json"}
	if o.OneFilesystem {
		args = append(args, "-x")
	}
	for _, e := range o.Exclude {
		args = append(args, "--exclude="+e)
	}
	stdout, stderr, code := start(t, bin, filepath.Dir(top), append(args, "--", top)...)
	if !utf8.ValidString(stdout) {
		t.Error("the JSON is not UTF-8")
	}
	var r report
	if err := json.Unmarshal([]byte(stdout), &r); err != nil {
		t.Fatalf("no JSON: %v\nexit code %d, stderr: %s", err, code, stderr)
	}
	// The exit code and the JSON have to agree.
	if want := map[bool]int{true: exitDone, false: exitIncomplete}[r.Complete]; code != want {
		t.Errorf("exit code %d with complete %v, want %d", code, r.Complete, want)
	}
	res := reference.Result{Folders: map[string]reference.Sizes{}, Complete: r.Complete}
	for _, f := range r.Folders {
		p := f.Path
		if f.PathBase64 != nil {
			p = string(f.PathBase64)
		}
		if _, twice := res.Folders[p]; twice {
			t.Errorf("%s is there twice", short(p))
		}
		var s reference.Sizes
		for _, v := range []struct {
			name string
			from size
			to   *int64
		}{{"disk", f.Disk, &s.Disk}, {"apparent", f.Apparent, &s.Apparent}, {"freed", f.Freed, &s.Freed}, {"inodes", f.Inodes, &s.Inodes}} {
			n, err := v.from.check()
			if err != nil {
				t.Errorf("%s: %s %v", short(p), v.name, err)
			}
			// The unread part is below the top, so its total cannot be exact.
			if !r.Complete && p == "." && v.from.Max != nil {
				t.Errorf("%s is given as exact for a folder that was not read whole", v.name)
			}
			*v.to = n
		}
		res.Folders[p] = s
	}
	return res
}

// TestDuxtAnswersItsCaller checks what scripts depend on: the options, the exit
// codes and the messages on stderr.
func TestDuxtAnswersItsCaller(t *testing.T) {
	bin := os.Getenv(envDuxt)
	if bin == "" {
		t.Skipf("%s does not name a duxt to compare: make compare does", envDuxt)
	}
	// Enough folders that a scan takes longer than a microsecond.
	tr := fstree.New(t)
	for i := range 300 {
		tr.File(fmt.Sprintf("many/%03d/file", i), 5*kb)
	}
	tr.Settle()

	for _, c := range []struct {
		name string
		args []string
		code int
		// says is text that stderr has to contain: the exit code alone would
		// also fit a run that failed for another reason.
		says string
	}{
		{"a folder", []string{"."}, exitDone, ""},
		{"short options run together, as du takes them", []string{"-sh", "."}, exitDone, ""},
		{"a number right after its option", []string{"-j4", "-s", "."}, exitDone, ""},
		{"a folder that is not there", []string{"gone"}, exitIncomplete, "gone"},
		// One folder that fails makes the run fail.
		{"one folder there, one not", []string{"-s", ".", "gone"}, exitIncomplete, "gone"},
		{"an option that does not exist", []string{"--no-such-option"}, exitUsage, "--no-such-option"},
		{"a time limit it cannot keep", []string{"-s", "--time-limit=1us", "."}, exitIncomplete, "time limit"},
		{"the same with JSON", []string{"--json", "--time-limit=1us", "."}, exitIncomplete, "time limit"},
		{"under a limit", []string{"check", "--max=1G", "."}, exitDone, ""},
		{"over a limit", []string{"check", "--max=100K", "."}, exitOver, ""},
		// The output format does not change the exit code.
		{"over a limit, with JSON", []string{"check", "--json", "--max=100K", "."}, exitOver, ""},
		{"a limit that is no size", []string{"check", "--max=lots", "."}, exitUsage, "lots"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := start(t, bin, tr.Path, c.args...)
			if code != c.code {
				t.Errorf("duxt %q: exit code %d, want %d\nstdout: %.300s\nstderr: %.300s", c.args, code, c.code, stdout, stderr)
			}
			// Errors go to stderr, apart from the output.
			if !strings.Contains(stderr, c.says) {
				t.Errorf("stderr is %q, want %q in it", stderr, c.says)
			}
			if slices.Contains(c.args, "--json") && !json.Valid([]byte(stdout)) {
				t.Errorf("not JSON: %.300s", stdout)
			}
		})
	}
}
