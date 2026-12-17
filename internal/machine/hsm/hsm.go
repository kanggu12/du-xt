// Package hsm asks IBM Storage Scale, once called GPFS, where the files of a folder are when
// IBM Storage Archive keeps them on tape: on the disk alone, on both, or on tape alone. It
// runs the programs that come with them, and writes a policy for the last step, which only
// an administrator can take.
package hsm

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"strings"
	"time"
)

// State is where a file is.
type State int

const (
	// Unknown is a file that mmlsattr told nothing of.
	Unknown State = iota
	// Resident is on the disk alone.
	Resident
	// Premigrated is on the disk and on tape. Its space on the disk can be given back
	// without a copy.
	Premigrated
	// Migrated is on tape alone, with a stub of no blocks on the disk. Reading it waits
	// for the tape.
	Migrated
)

// Where the programs are when they are not in PATH: sudo leaves that folder out of it.
const (
	mmlsattrAt = "/usr/lpp/mmfs/bin/mmlsattr"
	eeadmAt    = "/opt/ibm/ltfsee/bin/eeadm"
)

// Mmlsattr is the path of mmlsattr, or empty where there is none.
func Mmlsattr() string { return program("mmlsattr", mmlsattrAt) }

// Eeadm is the path of eeadm, or empty where there is none.
func Eeadm() string { return program("eeadm", eeadmAt) }

// program finds a program in PATH, or where it is installed.
func program(name, at string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	if st, err := os.Stat(at); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
		return at
	}
	return ""
}

// Sample is up to n files below a folder: those right in a folder first, then those in the
// folders inside it. Links are left out, as mmlsattr would tell of what they lead to, and
// paths with a line break in them, which its lines cannot tell apart. keep leaves out more,
// as a scan does: it is asked of each file and folder, and nil keeps all. A folder that
// cannot be read is passed over. It looks at lookMost names for each file it is to find at
// most, so that one that keep leaves out nearly all of does not read a large folder again.
func Sample(ctx context.Context, dir string, n int, keep func(path string, info fs.FileInfo) bool) []string {
	looked := 0
	// kept asks keep, with what Lstat says of the file.
	kept := func(path string, e fs.DirEntry) bool {
		if keep == nil {
			return true
		}
		info, err := e.Info()
		return err == nil && keep(path, info)
	}
	var files []string
	var walk func(dir string)
	walk = func(dir string) {
		f, err := os.Open(dir)
		if err != nil {
			return
		}
		defer f.Close()
		var below []string
		// In parts, as a folder can have millions of names and only a few are needed.
		for len(files) < n && looked < lookMost*n && ctx.Err() == nil {
			entries, err := f.ReadDir(256)
			looked += len(entries)
			for _, e := range entries {
				path := dir + "/" + e.Name()
				switch {
				case len(files) == n, strings.Contains(path, "\n"):
				case e.Type().IsRegular() && kept(path, e):
					files = append(files, path)
				case e.IsDir() && kept(path, e):
					below = append(below, path)
				}
			}
			if err != nil {
				break
			}
		}
		for _, d := range below {
			if len(files) == n || looked >= lookMost*n || ctx.Err() != nil {
				return
			}
			walk(d)
		}
	}
	walk(strings.TrimSuffix(dir, "/"))
	return files
}

// lookMost is how many names Sample looks at for each file it is to find.
const lookMost = 100

// RunLimit is how long one run of mmlsattr may take. A thousand files take seconds; a run
// that waits for a node that lost its cluster would hold the command for good.
var RunLimit = time.Minute

// ErrSlow is why States stopped when a run of mmlsattr did not end in RunLimit. The files
// after it were not asked about.
var ErrSlow = errors.New("mmlsattr did not end in time")

// most is how many files one run of mmlsattr is given, and how long their names are at most
// together: far below what Linux takes for the arguments of a program.
const (
	most      = 1000
	mostBytes = 512 << 10
)

// States asks mmlsattr where each file is. A file that it tells nothing of is not in the
// map. complaint is the first line it wrote about a file it could not read.
func States(ctx context.Context, mmlsattr string, files []string) (states map[string]State, complaint string, err error) {
	states = map[string]State{}
	for len(files) > 0 && ctx.Err() == nil {
		n, size := 0, 0
		for n < len(files) && n < most && size+len(files[n]) < mostBytes {
			size += len(files[n]) + 1
			n++
		}
		// A name longer than all others together still goes, alone.
		n = max(n, 1)
		var out, errs bytes.Buffer
		run, cancel := context.WithTimeout(ctx, RunLimit)
		// The paths are whole, so none of them starts with a dash.
		cmd := exec.CommandContext(run, mmlsattr, append([]string{"-L"}, files[:n]...)...)
		cmd.Stdout, cmd.Stderr = &out, &errs
		// It can be a script that runs another program.
		apart(cmd)
		// A program that it started could hold on to the output after it was stopped.
		cmd.WaitDelay = time.Second
		runErr := cmd.Run()
		// One that ended by itself told all it had to: also with an error, when one of the
		// files could not be read, and when a program that it left behind held on to the
		// output past the limit. One that did not was stopped.
		ended := cmd.ProcessState != nil && cmd.ProcessState.Exited()
		slow := !ended && run.Err() != nil && ctx.Err() == nil
		cancel()
		// What a run that did not end well left behind goes, as what it started goes when it
		// is stopped: it can hold on to the output, or still run.
		if runErr != nil {
			stopLeft(cmd)
		}
		maps.Copy(states, parse(&out))
		if complaint == "" {
			complaint = firstLine(errs.String())
		}
		switch {
		case slow:
			return states, complaint, ErrSlow
		case !ended && ctx.Err() != nil:
			return states, complaint, ctx.Err()
		case !ended && runErr != nil:
			return states, complaint, runErr
		}
		files = files[n:]
	}
	return states, complaint, ctx.Err()
}

// parse reads what mmlsattr -L writes: a block for each file, which starts with its name.
//
//	file name:            /gpfs/a/data.bin
//	metadata replication: 1 max 2
//	...
//	Windows attributes:   ARCHIVE OFFLINE
//
// Other versions of Storage Scale call the last line Misc attributes. The states are told
// by words that IBM Storage Archive puts there: PREMIGRATED for a file on both, and MIGRATED or
// OFFLINE for one on tape alone, which version 1.3.4.2 writes as OFFLINE.
func parse(r io.Reader) map[string]State {
	states := map[string]State{}
	s := bufio.NewScanner(r)
	s.Buffer(nil, 1<<20)
	name := ""
	for s.Scan() {
		label, value, ok := strings.Cut(s.Text(), ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "file name":
			// Only the spaces that line the names up: a path starts with a slash, and can
			// end with a space.
			name = strings.TrimLeft(value, " \t")
		case "misc attributes", "windows attributes":
			if name == "" {
				continue
			}
			words := strings.ToUpper(strings.TrimSpace(value))
			switch {
			// Before MIGRATED, which is part of it.
			case strings.Contains(words, "PREMIGRATED"):
				states[name] = Premigrated
			case strings.Contains(words, "MIGRATED"), strings.Contains(words, "OFFLINE"):
				states[name] = Migrated
			default:
				states[name] = Resident
			}
			name = ""
		}
	}
	return states
}

// ErrNoEeadm is for asking about the tasks of Storage Archive where there is no eeadm, and
// no command was given in its place.
var ErrNoEeadm = errors.New("no eeadm here")

// Tasks are the tasks of Storage Archive that run: what it copies to tape or back.
type Tasks struct {
	// Running is how many there are, and IDs the first few of their numbers.
	Running int
	IDs     []string
}

// TaskList runs eeadm task list, or a command given in its place, such as one that asks
// another computer over ssh. The command is run by sh.
func TaskList(ctx context.Context, command string) (Tasks, error) {
	var cmd *exec.Cmd
	switch {
	case command != "":
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
	case Eeadm() != "":
		cmd = exec.CommandContext(ctx, Eeadm(), "task", "list")
	default:
		return Tasks{}, ErrNoEeadm
	}
	apart(cmd)
	cmd.WaitDelay = time.Second
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	ended := cmd.ProcessState != nil && cmd.ProcessState.Exited()
	// What a list that did not end well left behind goes, as what it started goes when it
	// is stopped.
	if err != nil {
		stopLeft(cmd)
	}
	switch {
	// A program that it left behind can hold on to the output after the list ended well,
	// until the time is over.
	case err == nil, ended && cmd.ProcessState.Success():
		return parseTasks(out.Bytes()), nil
	case !ended && ctx.Err() != nil:
		// Stopped, or out of time: what it wrote so far can be part of the list.
		return Tasks{}, ctx.Err()
	}
	if why := reason(errs.String(), out.String()); why != "" {
		return Tasks{}, fmt.Errorf("%w: %s", err, why)
	}
	return Tasks{}, err
}

// reason is why a list failed, as the command wrote it: the last line of its errors, which
// ssh writes after its warnings, or else the last line of the list, where eeadm writes its
// own. The line of heads is no reason.
func reason(errs, out string) string {
	if why := lastLine(errs); why != "" {
		return why
	}
	if why := lastLine(out); !strings.HasPrefix(why, "TaskID") {
		return why
	}
	return ""
}

// lastLine is the last line of a text that has more than spaces, or nothing.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// firstLine is the first line of a text that has more than spaces.
func firstLine(text string) string {
	for line := range strings.Lines(text) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// shownIDs is how many numbers of running tasks are kept.
const shownIDs = 3

// parseTasks reads the table that eeadm task list writes: a line of heads, then a task on each
// line with its number first. A task that runs says "running" in a column of its own.
func parseTasks(out []byte) Tasks {
	var t Tasks
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		running := false
		for _, f := range fields[min(1, len(fields)):] {
			running = running || strings.EqualFold(f, "running")
		}
		if !running {
			continue
		}
		t.Running++
		if len(t.IDs) < shownIDs {
			t.IDs = append(t.IDs, fields[0])
		}
	}
	return t
}
