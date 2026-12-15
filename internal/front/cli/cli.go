// Package cli is duxt's command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/version"
)

// Exit codes. Scripts act on them, so a code never changes its meaning.
const (
	// exitDone: everything asked for was measured.
	exitDone = 0
	// exitIncomplete: part of it could not be, or the command failed. GNU du
	// ends with the same code for the same reason.
	exitIncomplete = 1
	// exitUsage: the command line is wrong, and nothing was done.
	exitUsage = 2
	// exitOver: `duxt check` measured more than the limit.
	exitOver = 3
)

// usageError is a mistake in how the command was called.
type usageError struct{ error }

// Unwrap gives the mistake itself.
func (e usageError) Unwrap() error { return e.error }

// usagef makes a usageError.
func usagef(format string, args ...any) error { return usageError{fmt.Errorf(format, args...)} }

// exitError ends the program with a code. What there is to say was said already.
type exitError int

// Error is never shown.
func (e exitError) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// streams is where the program writes.
type streams struct {
	out, err io.Writer
	// outWidth and errWidth are the width of the terminal each one leads to, or
	// 0 when it leads to a file or a program. outHeight is the terminal's
	// height.
	outWidth, outHeight, errWidth int
	// screen is set when the program reads keys from a terminal and draws on
	// it, so the screen can open. The tests never set it.
	screen bool
}

// rows is how many entries a table shows: what fits in the terminal with the
// other lines it has, or all of them in a file or a pipe.
func (s streams) rows(other int) int {
	if s.outWidth == 0 {
		return 0
	}
	return max(s.outHeight-other, 5)
}

// Execute runs the command line and returns the exit code.
func Execute() int {
	i18n.Init()
	s := streams{out: os.Stdout, err: os.Stderr}
	s.outWidth, s.outHeight = size(os.Stdout)
	s.errWidth, _ = size(os.Stderr)
	s.screen = s.outWidth > 0 && term.IsTerminal(os.Stdin.Fd())
	return run(os.Args[1:], s)
}

// size is the size of the terminal f leads to, or 0.
func size(f *os.File) (width, height int) {
	if !term.IsTerminal(f.Fd()) {
		return 0, 0
	}
	width, height, err := term.GetSize(f.Fd())
	// Some terminals do not know their size, such as a serial line.
	if err != nil || width <= 0 {
		return 80, 24
	}
	return width, height
}

// run runs one command line.
func run(args []string, s streams) int {
	// Ctrl-C ends a scan early but in order, so what was measured can still be
	// shown. So does the signal that timeout(1) and a shutdown send.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The second Ctrl-C ends the program at once.
	context.AfterFunc(ctx, stop)

	root := newRoot(s)
	root.SetArgs(args)
	root.SetOut(s.out)
	root.SetErr(s.err)
	err := root.ExecuteContext(ctx)
	var code exitError
	var usage usageError
	switch {
	case err == nil:
		return exitDone
	case errors.As(err, &code):
		return int(code)
	}
	fmt.Fprintln(s.err, "duxt:", describe(err))
	if errors.As(err, &usage) {
		fmt.Fprintln(s.err, "Try 'duxt --help'.")
		return exitUsage
	}
	return exitIncomplete
}

// newRoot builds the command and everything under it.
func newRoot(s streams) *cobra.Command {
	var o duOptions
	root := &cobra.Command{
		Use:   "duxt [folder ...]",
		Short: "Show what fills a disk",
		Long: `Show what fills a disk.

In a terminal, duxt alone opens a screen on the folder it is in, and duxt with
a folder shows what is in it, the largest first. With any of du's output
options, or into a file or a program, it writes lines as du does.`,
		Example: `  duxt                    the screen, in the folder you are in
  duxt /data              what is in /data, the largest first
  duxt -x /               the root disk, without other disks mounted in it
  duxt -sh /data/*        as du -sh
  duxt --json /data       every folder, for a program
  duxt check --max=500G /data`,
		// A folder can have any name, so a word that is no command is one.
		Args:    cobra.ArbitraryArgs,
		Version: version.String(),
		RunE:    func(c *cobra.Command, args []string) error { return o.run(c, args, s) },
		// run prints errors itself, once, without cobra's page of usage.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	o.flags(root)
	root.SetVersionTemplate("duxt {{.Version}}\n")
	// Only a wrong option reaches this: every other error comes from RunE.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	// The completion command is left out until there is a release to install.
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(newBrowse(s), newNow(s), newGrew(s), newSave(s), newDiff(s), newBy(s), newCheck(s), newDoctor(s), newVersion())
	return root
}

// newVersion is `duxt version`.
func newVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args: func(c *cobra.Command, args []string) error {
			if err := cobra.NoArgs(c, args); err != nil {
				return usageError{err}
			}
			return nil
		},
		RunE: func(c *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(c.OutOrStdout(), "duxt", version.String())
			return err
		},
	}
}

// writes are the names that Go gives to what can fail in writing a file.
var writes = []string{"write", "create", "sync", "close", "rename", "mkdir", "chmod"}

// describe is an error for people. One about a file says what could not be done and why,
// in the same words for every command, and not which system call it was.
func describe(err error) string {
	e := (*fs.PathError)(nil)
	if !errors.As(err, &e) {
		return visible.Text(err.Error())
	}
	// A path can have anything in it.
	path := visible.Text(e.Path)
	if slices.Contains(writes, e.Op) {
		return i18n.T("problem.write", path, e.Err)
	}
	return i18n.T("problem.folder", path, e.Err)
}
