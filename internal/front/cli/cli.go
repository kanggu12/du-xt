// Package cli is duxt's command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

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
)

// usageError is a mistake in how the command was called.
type usageError struct{ error }

// Unwrap gives the mistake itself.
func (e usageError) Unwrap() error { return e.error }

// errNotYet is the error for every folder until the scan is built, so that a
// script sees a failure and not an empty result.
var errNotYet = errors.New("this build cannot measure folders yet")

// Execute runs the command line and returns the exit code.
func Execute() int { return run(os.Args[1:], os.Stdout, os.Stderr) }

// run runs one command line, writing to out and errOut.
func run(args []string, out, errOut io.Writer) int {
	// Ctrl-C ends a scan early but in order, so what was measured can still
	// be shown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	root := newRoot()
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(errOut)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return exitDone
	}
	fmt.Fprintln(errOut, "duxt:", err)
	var usage usageError
	if errors.As(err, &usage) {
		fmt.Fprintln(errOut, "Try 'duxt --help'.")
		return exitUsage
	}
	return exitIncomplete
}

// newRoot builds the command and everything under it.
func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "duxt [folder ...]",
		Short: "Show what fills a disk",
		// A folder can have any name, so a word that is no command is one.
		Args:    cobra.ArbitraryArgs,
		Version: version.String(),
		RunE:    func(*cobra.Command, []string) error { return errNotYet },
		// run prints errors itself, once, without cobra's page of usage.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate("duxt {{.Version}}\n")
	// Only a wrong option reaches this: every other error comes from RunE.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	// The completion command is left out until there is a release to install.
	root.CompletionOptions.DisableDefaultCmd = true
	root.AddCommand(&cobra.Command{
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
	})
	return root
}
