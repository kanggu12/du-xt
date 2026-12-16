package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// newDelete is `duxt delete`. It shows what goes, and deletes it when the word is typed.
func newDelete(s streams) *cobra.Command {
	var dry, yes, asJSON, all bool
	c := &cobra.Command{
		Use:     "delete path ...",
		Short:   i18n.T("help.delete.short"),
		Long:    i18n.T("help.delete.long"),
		Example: i18n.T("help.delete.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.BoolVarP(&dry, "dry-run", "n", false, i18n.T("help.delete.dry"))
	f.BoolVar(&yes, "yes", false, i18n.T("help.delete.yes"))
	f.BoolVar(&asJSON, "json", false, i18n.T("help.delete.json"))
	f.BoolVar(&all, "errors", false, i18n.T("help.delete.errors"))
	c.RunE = func(c *cobra.Command, args []string) error {
		// Everywhere else no folder is the one you are in. Not here.
		if len(args) == 0 {
			return usage(i18n.T("usage.delete-what"))
		}
		for _, a := range args {
			// A variable that is not set, most of the time.
			if a == "" {
				return usage(i18n.T("usage.empty-name"))
			}
		}
		switch {
		case yes && named("--yes"):
			return usage(i18n.T("usage.delete-named"))
		case dry && yes:
			return usage(i18n.T("usage.delete-both"))
		case asJSON && !dry && !yes:
			return usage(i18n.T("usage.delete-json"))
		// Nobody is there to read what goes and to type the word.
		case !dry && !yes && !s.screen:
			return usage(i18n.T("usage.delete-ask"))
		}
		var look scan.Progress
		hide := show(s, &look)
		p, err := remove.Look(c.Context(), args, remove.Options{}, &look)
		hide()
		out, flush := buffered(s)
		if err != nil {
			stopped := errors.Is(err, context.Canceled)
			if stopped {
				err = i18n.E("error.stopped")
			}
			if asJSON {
				report.RemoveJSONError(out, dry, err)
			}
			if err := flush(); err != nil {
				return err
			}
			if stopped {
				fmt.Fprintln(s.err, "duxt:", i18n.T("delete.nothing"))
				return exitError(exitIncomplete)
			}
			return err
		}
		defer p.Close()
		t := report.RemoveTable{W: out, Width: s.outWidth, Few: few}
		if all {
			t.Few = 0
		}
		// What is known to stay: one that was asked for, or something in one.
		refused := len(p.Staying()) > 0
		part := slices.ContainsFunc(p.Items, (*remove.Item).Part)
		if !asJSON {
			t.Plan(p)
		}
		// Nothing goes before the list is written: the disk that is full can be the one that
		// the output goes to.
		if err := flush(); err != nil {
			fmt.Fprintln(s.err, "duxt:", i18n.T("delete.nothing"))
			return err
		}
		// end writes the object for programs, and gives what the command ends with.
		end := func(r *remove.Result, whole bool) error {
			if asJSON {
				report.RemoveJSON(out, p, dry, r)
			}
			if err := flush(); err != nil {
				return err
			}
			if !whole {
				return exitError(exitIncomplete)
			}
			return nil
		}
		switch {
		// Looking was all.
		case dry:
			return end(nil, !refused && !part)
		case len(p.Going()) > 0 && yes && (refused || part):
			// Nobody reads what stays before the others go, so none of them does.
			fmt.Fprintln(s.err, "duxt:", i18n.T("delete.nothing-yes"))
			return end(nil, false)
		case len(p.Going()) == 0, !yes && !confirmed(c.Context(), s, p):
			fmt.Fprintln(s.err, "duxt:", i18n.T("delete.nothing"))
			return end(nil, false)
		}
		var now remove.Progress
		hide = showDelete(s, &now)
		r := p.Delete(c.Context(), &now)
		hide()
		if !asJSON {
			if !yes {
				fmt.Fprintln(out)
			}
			t.Result(p, r)
		}
		return end(r, !refused && r.Whole())
	}
	return c
}

// named reports whether a file in the current folder is called like an option, as --yes or
// --yes=true. A * gives its name as one, and nobody would be asked.
func named(option string) bool {
	found, _ := filepath.Glob(option + "*")
	return len(found) > 0
}

// confirmed asks for the word. Anything else is a no, as are Ctrl-C and the end of the input.
func confirmed(ctx context.Context, s streams, p *remove.Plan) bool {
	// What was typed while it was measured was typed before anybody could read it.
	if s.forget != nil {
		s.forget()
	}
	n, _ := p.Inodes().Min()
	fmt.Fprintln(s.out)
	fmt.Fprint(s.out, i18n.TN("delete.ask", int(n), report.Count(n)))
	answer := make(chan string, 1)
	// Reading cannot be ended, so it is left behind when Ctrl-C comes.
	go func() {
		line, err := bufio.NewReader(s.in).ReadString('\n')
		if err != nil {
			line = ""
		}
		answer <- line
	}()
	select {
	case line := <-answer:
		if line == "" {
			fmt.Fprintln(s.out)
		}
		return strings.TrimSpace(line) == "yes" && ctx.Err() == nil
	case <-ctx.Done():
		fmt.Fprintln(s.out)
		return false
	}
}

// showDelete writes how far a deletion is to the terminal until the function it returns is
// called.
func showDelete(s streams, p *remove.Progress) (hide func()) {
	if s.errWidth == 0 {
		return func() {}
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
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
			line := i18n.T("delete.progress", report.Count(p.Items.Load()), units.Show(p.Disk.Load()), visible.Text(p.Where()))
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
