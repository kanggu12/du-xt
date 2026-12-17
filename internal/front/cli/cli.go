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
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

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
func usage(text string) error { return usageError{errors.New(text)} }

// exitError ends the program with a code. What there is to say was said already.
type exitError int

// Error is never shown.
func (e exitError) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// streams is where the program writes, and reads an answer.
type streams struct {
	out, err io.Writer
	// in is read for an answer alone, and forget drops what was typed before the question.
	// Without a terminal forget is nil.
	in     io.Reader
	forget func()
	// outWidth and errWidth are the width of the terminal each one leads to, or
	// 0 when it leads to a file or a program. outHeight is the terminal's
	// height.
	outWidth, outHeight, errWidth int
	// screen is set when the program reads keys from a terminal and draws on
	// it, so the screen can open and a question be asked. The tests set it for
	// questions alone.
	screen bool
	// dumb is set for a terminal that only adds text. A question can be asked there.
	dumb bool
}

// draws reports whether the screen can open.
func (s streams) draws() bool { return s.screen && !s.dumb }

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
	s := streams{out: os.Stdout, err: os.Stderr, in: os.Stdin, forget: func() { forgetTyped(os.Stdin) }}
	s.outWidth, s.outHeight = size(os.Stdout)
	s.errWidth, _ = size(os.Stderr)
	s.screen = s.outWidth > 0 && term.IsTerminal(os.Stdin.Fd())
	// No line of progress can be written over there either.
	if term := os.Getenv("TERM"); term == "" || term == "dumb" {
		s.dumb, s.errWidth = true, 0
	}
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
	// shown. So does the signal that timeout(1) and a shutdown send, and the one of
	// a terminal that was closed, unless nohup has the program ignore it: the
	// programs that duxt started end with it.
	ends := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		ends = append(ends, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), ends...)
	defer stop()
	// The second Ctrl-C ends the program at once.
	context.AfterFunc(ctx, stop)

	root := newRoot(s, args)
	root.SetArgs(args)
	root.SetOut(s.out)
	root.SetErr(s.err)
	c, err := root.ExecuteContextC(ctx)
	var code exitError
	var wrong usageError
	switch {
	case err == nil:
		return exitDone
	case errors.As(err, &code):
		return int(code)
	}
	fmt.Fprintln(s.err, "duxt:", describe(err))
	if errors.As(err, &wrong) {
		fmt.Fprintln(s.err, i18n.T("usage.try", c.CommandPath()))
		return exitUsage
	}
	return exitIncomplete
}

// newRoot builds the command and everything under it, for the words of a command line.
func newRoot(s streams, args []string) *cobra.Command {
	var o duOptions
	root := &cobra.Command{
		Use:     "duxt [folder ...]",
		Short:   i18n.T("help.root.short"),
		Long:    i18n.T("help.root.long"),
		Example: i18n.T("help.root.example"),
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
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return usage(wrongOption(root, c, args, err)) })
	// The completion command is left out: its pages are cobra's own, and in English alone.
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(newBrowse(s), newNow(s), newGrew(s), newSave(s), newDiff(s), newBy(s), newCheck(s), newTape(s), newDelete(s), newDoctor(s), newVersion())
	// cobra adds these two with words of its own.
	root.InitDefaultHelpCmd()
	for _, c := range root.Commands() {
		if c.Name() == "help" {
			c.Short, c.Long, c.Run, c.RunE = i18n.T("help.help"), "", nil, help
		}
		c.DisableFlagsInUseLine = true
		c.InitDefaultHelpFlag()
		if f := c.Flags().Lookup("help"); f != nil {
			f.Usage = i18n.T("help.flag")
		}
		c.Flags().VisitAll(bare)
	}
	root.Flags().VisitAll(bare)
	root.DisableFlagsInUseLine = true
	root.SetUsageTemplate(usagePage())
	return root
}

// noValue is an option without a value. pflag would take --all=false for it being left out.
type noValue struct{ pflag.Value }

// Set refuses every value but the one that pflag has for none.
func (v noValue) Set(s string) error {
	if s != "true" {
		return errors.New(i18n.T("usage.no-value"))
	}
	return v.Value.Set(s)
}

// bare makes an option without a value refuse one.
func bare(f *pflag.Flag) {
	if f.Value.Type() == "bool" {
		f.Value = noValue{f.Value}
	}
}

// help is `duxt help COMMAND`. cobra's own shows the main page for a command that is not
// there.
func help(c *cobra.Command, args []string) error {
	about, rest, err := c.Root().Find(args)
	if err != nil || len(rest) > 0 {
		return usage(i18n.T("usage.no-command", visible.Text(strings.Join(args, " "))))
	}
	return about.Help()
}

// usagePage is cobra's page of usage with the words of the language in use.
func usagePage() string {
	return i18n.T("help.usage") + `{{if .Runnable}}
  {{.UseLine}} [option ...]{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if .HasExample}}

` + i18n.T("help.examples") + `
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}

` + i18n.T("help.commands") + `{{range .Commands}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

` + i18n.T("help.options") + `
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableSubCommands}}

` + i18n.T("help.more") + `{{end}}
`
}

// wrongOption says what is wrong with an option on a command line.
func wrongOption(root, c *cobra.Command, args []string, err error) string {
	var none *pflag.NotExistError
	var bare *pflag.ValueRequiredError
	var bad *pflag.InvalidValueError
	switch {
	case errors.As(err, &none):
		name := none.GetSpecifiedName()
		option, known := "--"+name, root.Flags().Lookup(name) != nil
		if none.GetSpecifiedShortnames() != "" {
			option, known = "-"+name, len(name) == 1 && root.Flags().ShorthandLookup(name) != nil
		}
		// duxt -s now: the word was taken for the command, and may be a folder.
		word := slices.Index(args, c.Name())
		if c != root && known && slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) < word {
			return i18n.T("usage.no-option-of", c.Name(), option, c.Name(), c.Name())
		}
		return i18n.T("usage.no-option", option)
	case errors.As(err, &bare):
		option := "--" + bare.GetSpecifiedName()
		if bare.GetSpecifiedShortnames() != "" {
			option = "-" + bare.GetSpecifiedName()
		}
		return i18n.T("usage.needs-value", option)
	case errors.As(err, &bad):
		f := bad.GetFlag()
		if f.Value.Type() == "bool" {
			return i18n.T("usage.bad-value", "--"+f.Name, errors.New(i18n.T("usage.no-value")))
		}
		option := "--" + f.Name
		if f.Shorthand != "" {
			option = "-" + f.Shorthand + ", " + option
		}
		// An empty value, as in --min-tape=, is not written.
		if v := bad.GetValue(); v != "" {
			option += " " + v
		}
		return i18n.T("usage.bad-value", option, bad.Unwrap())
	}
	return err.Error()
}

// newVersion is `duxt version`.
func newVersion() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: i18n.T("help.version"),
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usage(i18n.T("usage.no-words"))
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
