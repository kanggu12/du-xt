package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/hsm"
	"github.com/kanggu12/du-xt/internal/version"
)

// tasksTime is how long eeadm task list may take, which can ask another computer.
var tasksTime = 10 * time.Second

// newTape is `duxt tape`.
func newTape(s streams) *cobra.Command {
	var o scanOptions
	var asJSON, asCSV, resident, tasks bool
	var tasksCmd, punch, pool string
	var sample int
	c := &cobra.Command{
		Use:     "tape [folder]",
		Short:   i18n.T("help.tape.short"),
		Long:    i18n.T("help.tape.long"),
		Example: i18n.T("help.tape.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	// The default is in the help, in the words of its language.
	sample = 10
	f.Var((*sampleValue)(&sample), "sample", i18n.T("help.tape.sample", sample))
	f.BoolVar(&resident, "resident", false, i18n.T("help.tape.resident"))
	f.BoolVar(&tasks, "tasks", false, i18n.T("help.tape.tasks"))
	f.StringVar(&tasksCmd, "tasks-cmd", "", i18n.T("help.tape.tasks-cmd"))
	f.StringVar(&punch, "punch", "", i18n.T("help.tape.punch"))
	f.StringVar(&pool, "pool", "", i18n.T("help.tape.pool"))
	o.ownFlags(f)
	o.ageFlag(f)
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json"))
	f.BoolVar(&asCSV, "csv", false, i18n.T("help.csv"))
	c.RunE = func(c *cobra.Command, args []string) error {
		switch {
		case asJSON && asCSV:
			return usage(i18n.T("usage.formats", "--json, --csv"))
		case punch != "" && !hsm.PoolName(pool):
			return usage(i18n.T("usage.pool"))
		case punch == "" && pool != "":
			return usage(i18n.T("usage.pool-alone"))
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		if len(paths) > 1 {
			return usage(i18n.T("usage.one-folder", "tape"))
		}
		if err := o.prepare(); err != nil {
			return err
		}
		if err := o.leftOut(paths); err != nil {
			return err
		}
		if punch != "" {
			// The policy is for all of the folder, which the patterns would make another one.
			if !o.Exclude.Empty() {
				return usage(i18n.T("usage.punch-exclude"))
			}
			// Before the scan, which can take long on GPFS. mmapplypolicy takes a folder.
			if _, err := os.Lstat(punch); err == nil {
				return i18n.E("error.punch-exists", visible.Text(punch))
			}
			if info, err := os.Stat(paths[0]); err != nil {
				return err
			} else if !info.IsDir() {
				return usage(i18n.T("usage.punch-folder", visible.Text(paths[0])))
			}
		}
		mmlsattr := hsm.Mmlsattr()
		if resident && (mmlsattr == "" || sample == 0) {
			return usage(i18n.T("usage.resident"))
		}
		// The command is about tape, wherever the folder is.
		o.tape = choice{on: true, set: true}
		// Every entry right in the folder is a row, the files as well.
		o.FilesTo, o.Files = 1, true
		out, flush := buffered(s)
		// --time-limit holds for asking mmlsattr and eeadm as well.
		ctx, cancel := o.timed(c.Context())
		defer cancel()
		// Set when mmlsattr or eeadm did not tell all that was asked.
		incomplete := false
		// Whether a folder is on GPFS is asked before it is read, while there is time left.
		archive := map[string]bool{}
		for _, path := range paths {
			archive[path], _ = inTime(ctx, func() bool { return o.onTape(path) })
		}
		err = o.each(ctx, paths, s, func(r *scan.Result) {
			taped := &report.Taped{Result: r, Rows: entries(r), Mmlsattr: mmlsattr != "", Archive: archive[r.Path]}
			if mmlsattr != "" && sample > 0 {
				taped.Sample = sample
				taped.Complaint = states(ctx, mmlsattr, taped, sample, o.sampled(r.Path))
			}
			// The folder itself stays, with what all of it has.
			if resident {
				kept := slices.DeleteFunc(taped.Rows[1:], func(row report.TapedRow) bool { return row.States[hsm.Resident] == 0 })
				taped.Rows = taped.Rows[:1+len(kept)]
			}
			if tasks || tasksCmd != "" {
				taped.Tasks, taped.TasksErr = taskList(ctx, tasksCmd)
			}
			incomplete = taped.Rows[0].States[hsm.Unknown] > 0 || taped.TasksErr != nil
			switch {
			case asJSON:
				report.TapedJSON(out, taped)
			case asCSV:
				report.TapedCSV(out, taped)
			default:
				report.TapedTable{W: out, Width: s.outWidth}.Add(taped)
			}
		}, func(path string, err error) {
			if asJSON {
				report.JSONError(out, path, err)
			}
		})
		if ferr := flush(); ferr != nil {
			return ferr
		}
		// The policy does not depend on what the scan met, and the folder is there. Ctrl-C,
		// or a signal that ends duxt, stops all of it, as when the options were wrong.
		switch {
		case punch != "" && c.Context().Err() == nil:
			if err := writePunch(s, punch, paths[0], pool, o.older); err != nil {
				return err
			}
		case punch != "":
			fmt.Fprintln(s.err, "duxt:", i18n.T("tape.unpunched", visible.Text(punch)))
			if err == nil {
				return exitError(exitIncomplete)
			}
		}
		if err == nil && incomplete {
			return exitError(exitIncomplete)
		}
		return err
	}
	return c
}

// entries are the rows of a folder: the folder itself, then what is right in it, the largest
// first.
func entries(r *scan.Result) []report.TapedRow {
	tr := r.Tree
	first, n := tr.Children(tree.Top)
	rows := []report.TapedRow{{ID: tree.Top}}
	for i := range n {
		rows = append(rows, report.TapedRow{ID: first + tree.ID(i)})
	}
	slices.SortFunc(rows[1:], func(a, b report.TapedRow) int {
		return cmp.Or(
			cmp.Compare(atLeast(tr.Sizes(b.ID).Disk), atLeast(tr.Sizes(a.ID).Disk)),
			slices.Compare(tr.Name(a.ID), tr.Name(b.ID)),
		)
	})
	return rows
}

// states asks mmlsattr where up to n files of each row are, and counts them. The folder
// itself has the sum. keep leaves out of the samples what the scan left out. It returns what
// mmlsattr said of a file it could not read.
func states(ctx context.Context, mmlsattr string, t *report.Taped, n int, keep func(string, fs.FileInfo) bool) string {
	top, err := filepath.Abs(t.Result.Path)
	if err != nil {
		top = t.Result.Path
	}
	var all []string
	samples := make([][]string, len(t.Rows))
	// A file given itself is its only row, and asked about itself.
	alone := t.Result.Tree.IsFile(tree.Top)
	for i, row := range t.Rows {
		if i == 0 && !alone {
			continue
		}
		path := top
		if i > 0 {
			path = filepath.Join(top, string(t.Result.Tree.Name(row.ID)))
		}
		switch {
		// mmlsattr writes a line for each name, and a line break in one would read as two.
		case strings.Contains(path, "\n"):
		case t.Result.Tree.IsFile(row.ID):
			// A link is no file of its own: mmlsattr would tell of what it leads to.
			if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && keep(path, info) {
				samples[i] = []string{path}
			}
		default:
			samples[i] = hsm.Sample(ctx, path, n, keep)
		}
		all = append(all, samples[i]...)
	}
	found, complaint, err := hsm.States(ctx, mmlsattr, all)
	// One that hangs says nothing, so duxt says it.
	switch {
	case errors.Is(err, hsm.ErrSlow):
		complaint = i18n.T("tape.slow", strconv.FormatFloat(hsm.RunLimit.Seconds(), 'f', -1, 64))
	case complaint == "" && ctx.Err() != nil:
		complaint = i18n.T("tape.stopped")
	// It could not be run, as when it is not a program.
	case complaint == "" && err != nil:
		complaint = err.Error()
	}
	for i, files := range samples {
		for _, f := range files {
			t.Rows[i].States[found[f]]++
		}
	}
	if !alone {
		t.Rows[0].States = sum(t.Rows[1:])
	}
	return complaint
}

// sampled leaves out of a sample what the scan of a folder leaves out: what --exclude names,
// the files used after --older-than, and with -x the folders on another filesystem.
func (o *scanOptions) sampled(given string) func(path string, info fs.FileInfo) bool {
	top, err := filepath.Abs(given)
	if err != nil {
		top = given
	}
	var device uint64
	if info, err := os.Stat(given); err == nil {
		device = files.Device(info)
	}
	return func(path string, info fs.FileInfo) bool {
		if !o.Exclude.Empty() {
			// The patterns see a path as the scan does, from the folder as it was given.
			seen := scan.Join(cmp.Or(o.As, given), strings.TrimPrefix(strings.TrimPrefix(path, top), "/"))
			cut := strings.LastIndexByte(seen, '/') + 1
			if o.Exclude.Match(seen[:cut], []byte(seen[cut:])) {
				return false
			}
		}
		if info.IsDir() {
			return !o.OneFilesystem || files.Device(info) == device
		}
		return o.Unused == 0 || files.Used(info) <= o.Unused
	}
}

// sum adds up the states of rows.
func sum(rows []report.TapedRow) (all [4]int) {
	for _, r := range rows {
		for i, n := range r.States {
			all[i] += n
		}
	}
	return all
}

// taskList asks about the tasks of Storage Archive: with the command given, or the one in
// DUXT_EE_TASKS_CMD, or eeadm itself.
func taskList(given context.Context, command string) (*hsm.Tasks, error) {
	ctx, cancel := context.WithTimeout(given, tasksTime)
	defer cancel()
	t, err := hsm.TaskList(ctx, cmp.Or(command, os.Getenv("DUXT_EE_TASKS_CMD")))
	switch {
	case errors.Is(err, hsm.ErrNoEeadm):
		return nil, i18n.E("error.no-eeadm")
	// Stopped by --time-limit or Ctrl-C, and not for being slow.
	case given.Err() != nil:
		return nil, i18n.E("error.tasks-stopped")
	case errors.Is(err, context.DeadlineExceeded):
		return nil, i18n.E("error.tasks-late", strconv.FormatFloat(tasksTime.Seconds(), 'f', -1, 64))
	case err != nil:
		return nil, err
	}
	return &t, nil
}

// writePunch writes the script that stubs the premigrated files, into a file that is not there
// yet: it is run by root, and what was in the file is not overwritten.
func writePunch(s streams, name, top, pool string, older sinceValue) error {
	whole, err := filepath.Abs(top)
	if err != nil {
		return err
	}
	p := hsm.Punch{Top: whole, Pool: pool, At: time.Now(), By: "duxt " + version.String()}
	if older.set {
		from, err := parseSince(older.text, p.At)
		if err != nil {
			return usageError{err}
		}
		// Whole days, up: no file is taken that was used later than asked.
		p.Days = int(math.Ceil(p.At.Sub(from).Hours() / 24))
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	switch {
	case errors.Is(err, fs.ErrExist):
		return i18n.E("error.punch-exists", visible.Text(name))
	case err != nil:
		// It was to be written, and not read.
		return &fs.PathError{Op: "create", Path: name, Err: errors.Unwrap(err)}
	}
	// A script cut short is not left behind: this program made the file.
	if err := errors.Join(p.Write(f), f.Close()); err != nil {
		os.Remove(name)
		return err
	}
	fmt.Fprintln(s.err, "duxt:", i18n.TN("tape.punched", strings.Count(pool, ",")+1, visible.Text(name), visible.Text(pool)))
	return nil
}
