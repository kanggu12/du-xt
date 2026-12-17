package cli

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/pflag"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/pattern"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/host"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// scanOptions are the options of every command that measures folders.
type scanOptions struct {
	scan.Options
	exclude     []string
	excludeFrom []string
	limit       time.Duration
	allErrors   bool
	// own is set for what du does not have: the commands, the table and the
	// screen. A link given to them is followed, as a person means the folder
	// and not the link. Lines for scripts measure the link, as du does.
	own bool
	// patterns are all the patterns of --exclude and --exclude-from, once
	// prepare has read them.
	patterns []string
	// older is --older-than, for the commands that have it.
	older sinceValue
	// tape is --tape and --no-tape. With neither, it is on for a folder on GPFS.
	tape choice
	// gentle is --gentle and --no-gentle, and the same.
	gentle choice
}

// choice is what a pair of options like --tape and --no-tape say: on or off, and whether
// either was given. The last one given counts.
type choice struct{ on, set bool }

// pair adds the two options of a choice.
func pair(f *pflag.FlagSet, c *choice, name, on, off string) {
	f.VarPF(action(func() { *c = choice{on: true, set: true} }), name, "", on).NoOptDefVal = "true"
	f.VarPF(action(func() { *c = choice{on: false, set: true} }), "no-"+name, "", off).NoOptDefVal = "true"
}

// archive tells a filesystem that keeps files on tape as well, and archiveBelow one mounted
// below a folder. Tests put others in.
var archive, archiveBelow, archives = mounts.Archive, mounts.ArchiveBelow, mounts.Archives

// stepBack lowers the priority of the program once: it is for good.
var stepBack = sync.OnceFunc(func() { _ = host.StepBack() })

// ownFlags adds the options to one of duxt's own commands.
func (o *scanOptions) ownFlags(f *pflag.FlagSet) {
	o.own = true
	o.flags(f)
	// They follow a link without it. It is still taken, for the habit.
	_ = f.MarkHidden("dereference-args")
}

// flags adds the options to a command.
func (o *scanOptions) flags(f *pflag.FlagSet) {
	f.BoolVarP(&o.OneFilesystem, "one-file-system", "x", false, i18n.T("help.one-fs"))
	f.StringArrayVar(&o.exclude, "exclude", nil, i18n.T("help.exclude"))
	f.StringArrayVarP(&o.excludeFrom, "exclude-from", "X", nil, i18n.T("help.exclude-x"))
	f.BoolVarP(&o.Follow, "dereference-args", "D", false, i18n.T("help.dereference"))
	f.VarP((*jobsValue)(&o.Readers), "jobs", "j", i18n.T("help.jobs", scan.DefaultReaders()))
	f.Var((*lengthValue)(&o.limit), "time-limit", i18n.T("help.time-limit"))
	f.BoolVar(&o.allErrors, "errors", false, i18n.T("help.errors"))
	pair(f, &o.gentle, "gentle", i18n.T("help.gentle"), i18n.T("help.no-gentle"))
}

// ageFlag adds --older-than to a command.
func (o *scanOptions) ageFlag(f *pflag.FlagSet) {
	f.Var((*olderValue)(&o.older), "older-than", i18n.T("help.older-than"))
}

// tapeFlag adds --tape and --no-tape to a command that shows what is on tape only.
func (o *scanOptions) tapeFlag(f *pflag.FlagSet) {
	pair(f, &o.tape, "tape", i18n.T("help.tape"), i18n.T("help.no-tape"))
}

// tapeFor reports whether what is on tape only is shown for a folder.
// What the filesystem cannot answer in time is not.
func (o *scanOptions) tapeFor(ctx context.Context, path string) bool {
	if o.tape.set {
		return o.tape.on
	}
	tape, _ := inTime(ctx, func() bool { return o.onTape(path) })
	return tape
}

// onTape reports whether a folder is on GPFS, or one is mounted below it where the scan goes.
func (o *scanOptions) onTape(path string) bool {
	return archive(path) || !o.OneFilesystem && archiveBelow(path)
}

// inTime runs f and waits for it until a moment after ctx ends: a filesystem that a server far
// away has can leave a call hanging, and f does not look at ctx. ok is false then, and f goes on
// by itself.
func inTime[T any](ctx context.Context, f func() T) (v T, ok bool) {
	c := make(chan T, 1)
	go func() { c <- f() }()
	select {
	case v = <-c:
		return v, true
	case <-ctx.Done():
	}
	// One that answers soon after counts: one that had no time at all is asked as well.
	select {
	case v = <-c:
		return v, true
	case <-time.After(inTimeGrace):
		return v, false
	}
}

// inTimeGrace is how long inTime waits once ctx ended, as long as a scan waits for its readers.
const inTimeGrace = 500 * time.Millisecond

// timed is ctx with the time limit, when there is one.
func (o *scanOptions) timed(ctx context.Context) (context.Context, context.CancelFunc) {
	if o.limit > 0 {
		return context.WithTimeout(ctx, o.limit)
	}
	return ctx, func() {}
}

// prepare checks the options and reads the patterns.
func (o *scanOptions) prepare() error {
	patterns := o.exclude
	for _, name := range o.excludeFrom {
		var b []byte
		var err error
		// "-" is stdin, as in du.
		if name == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(name)
		}
		if err != nil {
			return usageError{err}
		}
		for line := range strings.Lines(string(b)) {
			// White space at the end is no part of the pattern, as in du. It
			// comes from an editor, or from Windows line ends.
			if line = strings.TrimRight(line, " \t\r\n\v\f"); line != "" {
				patterns = append(patterns, line)
			}
		}
	}
	o.Exclude = pattern.New(patterns)
	o.patterns = patterns
	if o.older.set {
		// From the moment the command starts, as --since.
		from, err := parseSince(o.older.text, time.Now())
		if err != nil {
			return usageError{err}
		}
		// 0 is none, and 1970 itself leaves out nothing either.
		o.Unused = max(from.UnixNano(), 1)
	}
	return nil
}

// leftOut is an error when the patterns leave out every folder given. Nothing would be
// measured then, and a script would take that for an answer.
func (o *scanOptions) leftOut(paths []string) error {
	for _, path := range paths {
		if !o.Excluded(cmp.Or(o.As, path)) {
			return nil
		}
	}
	return usage(i18n.T("usage.left-out", visible.Text(paths[0])))
}

// following is the options for one path. A link that leads nowhere is measured as
// itself, so that duxt * shows it.
func (o *scanOptions) following(path string) scan.Options {
	opts := o.Options
	if _, err := os.Stat(path); o.own && err == nil {
		opts.Follow = true
	}
	// A scan that goes on to other filesystems reaches one mounted below as well.
	tape := o.onTape(path)
	opts.Tape = o.tape.on || (!o.tape.set && tape)
	// On by itself, it is for GPFS alone, and the sparse files of the other filesystems that
	// the scan goes through are not on tape. --tape asks for them as well.
	if opts.Tape && !o.tape.set {
		// Without the table of mounts GPFS is the folder's own filesystem, as statfs said.
		if opts.TapeOn = archives(); len(opts.TapeOn) == 0 {
			if info, err := os.Stat(path); err == nil {
				opts.TapeOn = []uint64{files.Device(info)}
			}
		}
	}
	// A filesystem that many computers share answers all of them. The program steps back
	// for good, and the folders after this one are read with as few readers.
	if o.gentle.on || (!o.gentle.set && tape) {
		stepBack()
		if o.Readers == 0 {
			o.Readers = host.Readers(host.Now())
		}
		opts.Readers = o.Readers
	}
	return opts
}

// each measures the folders one after the other and passes every result on. failed
// is called for a folder that could not be measured at all. The error is an
// exitError when something is missing.
func (o *scanOptions) each(ctx context.Context, paths []string, s streams, done func(*scan.Result), failed func(path string, err error)) error {
	ctx, cancel := o.timed(ctx)
	defer cancel()
	whole, unstarted := true, 0
	late := func() bool { return errors.Is(ctx.Err(), context.DeadlineExceeded) }
	for _, path := range paths {
		if o.Excluded(cmp.Or(o.As, path)) {
			continue
		}
		if ctx.Err() != nil {
			unstarted++
			failed(path, i18n.E("error.stopped"))
			continue
		}
		var p scan.Progress
		hide := show(s, &p)
		// What is asked of the folder before it is read does not look at ctx. It is asked of
		// a copy, which is left to it when it does not answer in time.
		type asked struct {
			opts    scan.Options
			readers int
		}
		got, ok := inTime(ctx, func() asked {
			own := *o
			opts := own.following(path)
			return asked{opts, own.Readers}
		})
		opts := got.opts
		var r *scan.Result
		var err error
		if ok {
			o.Readers = got.readers
			r, err = scan.Run(ctx, path, opts, &p)
		}
		hide()
		if !ok || errors.Is(err, scan.ErrUnanswered) {
			unstarted++
			failed(path, i18n.E("error.stopped"))
			continue
		}
		if err != nil {
			whole = false
			fmt.Fprintln(s.err, "duxt:", i18n.T("problem.folder", visible.Text(path), err))
			failed(path, err)
			continue
		}
		whole = whole && report.Complete(r)
		o.tell(r, s, late())
		done(r)
	}
	if unstarted > 0 {
		// Once for all of them: there can be thousands.
		whole = false
		n := report.Count(int64(unstarted))
		if late() {
			fmt.Fprintln(s.err, "duxt:", i18n.T("unstarted.limit", n))
		} else {
			fmt.Fprintln(s.err, "duxt:", i18n.T("unstarted.asked", n))
		}
	}
	if !whole {
		return exitError(exitIncomplete)
	}
	return nil
}

// few is how many problems are listed without --errors.
const few = 5

// tell writes to stderr what is missing from a result.
func (o *scanOptions) tell(r *scan.Result, s streams, limit bool) {
	say := func(text string) { fmt.Fprintln(s.err, "duxt:", text) }
	list := r.Problems
	if !o.allErrors && len(list) > few+1 {
		list = list[:few]
	}
	for _, p := range list {
		if errors.Is(p.Err, files.ErrImpossible) {
			say(i18n.T("problem.impossible", visible.Text(p.Path)))
		} else if p.Names > 0 {
			say(i18n.TN("problem.names", p.Names, report.Count(int64(p.Names)), visible.Text(p.Path), p.Err))
		} else {
			say(i18n.T("problem.folder", visible.Text(p.Path), p.Err))
		}
	}
	if rest := len(r.Problems) - len(list) + r.More; rest > 0 {
		if o.allErrors {
			// The scan keeps only so many.
			say(i18n.T("problem.lost", report.Count(int64(rest))))
		} else {
			say(i18n.T("problem.more", report.Count(int64(rest))))
		}
	}
	path, top := visible.Text(r.Path), r.Tree.Sizes(tree.Top)
	if top.Disk.Why()&ledger.Interrupted != 0 {
		left := report.Count(int64(r.Left))
		if limit {
			say(i18n.TN("stopped.limit", r.Left, path, left))
		} else {
			say(i18n.TN("stopped.asked", r.Left, path, left))
		}
	}
	why := top.Disk.Why() | top.Apparent.Why()
	if why&ledger.TooLarge != 0 {
		say(i18n.T("too-large", path))
	}
}

// show writes the progress of a scan to the terminal until the function it returns
// is called.
func show(s streams, p *scan.Progress) (hide func()) {
	if s.errWidth == 0 {
		return func() {}
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		start := time.Now()
		// Most scans are over before anybody could read it.
		wait := time.NewTimer(500 * time.Millisecond)
		defer wait.Stop()
		for shown := false; ; shown = true {
			select {
			case <-stop:
				if shown {
					// Back to the start of the line, and clear it.
					fmt.Fprint(s.err, "\r\x1b[K")
				}
				return
			case <-wait.C:
			}
			line := i18n.T("progress", report.Count(p.Inodes.Load()), units.Show(p.Disk.Load()),
				time.Since(start).Truncate(time.Second), visible.Text(p.Where()))
			// A line as wide as the terminal would move on to the next one.
			fmt.Fprint(s.err, "\r"+ansi.Truncate(line, s.errWidth-1, "…")+"\x1b[K")
			wait.Reset(200 * time.Millisecond)
		}
	}()
	return func() {
		close(stop)
		<-stopped
	}
}

// given are the folders on the command line, or the one duxt was started in.
func given(args []string) ([]string, error) {
	if len(args) == 0 {
		return []string{"."}, nil
	}
	paths := make([]string, len(args))
	for i, a := range args {
		if a == "" {
			return nil, usage(i18n.T("usage.empty-name"))
		}
		// One slash at the end has a meaning, as it follows a link. More are a
		// slip, and du writes one as well.
		for strings.HasSuffix(a, "//") {
			a = a[:len(a)-1]
		}
		paths[i] = a
	}
	return paths, nil
}

// others is which folders are given, for adding them up. Those after one that does not answer
// before ctx ends are not, and are not measured either.
func (o *scanOptions) others(ctx context.Context, paths []string) map[tree.File]bool {
	type identified struct {
		f  tree.File
		ok bool
	}
	found := map[tree.File]bool{}
	for _, path := range paths {
		got, answered := inTime(ctx, func() identified {
			f, ok := scan.Identify(path, o.Options)
			return identified{f, ok}
		})
		if !answered {
			break
		}
		if got.ok {
			found[got.f] = true
		}
	}
	return found
}

// buffered returns a writer for a large output, and a function that ends it. The
// function returns the first error of all writes: the disk that duxt is asked about
// can be the one its output goes to.
func buffered(s streams) (*bufio.Writer, func() error) {
	w := bufio.NewWriterSize(s.out, 64<<10)
	return w, func() error {
		err := w.Flush()
		// Nobody reads the rest, as in `duxt / | head`.
		if errors.Is(err, syscall.EPIPE) {
			return exitError(exitIncomplete)
		}
		return err
	}
}
