package cli

import (
	"fmt"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// newNow is `duxt now`.
func newNow(s streams) *cobra.Command {
	var asJSON bool
	watch := 5 * time.Second
	c := &cobra.Command{
		Use:     "now [folder]",
		Short:   i18n.T("help.now.short"),
		Long:    i18n.T("help.now.long"),
		Example: i18n.T("help.now.example"),
	}
	f := c.Flags()
	f.SortFlags = false
	f.Var((*lengthValue)(&watch), "for", i18n.T("help.now.for"))
	f.BoolVar(&asJSON, "json", false, i18n.T("help.json"))
	c.RunE = func(c *cobra.Command, args []string) error {
		paths, err := given(args)
		if err != nil {
			return err
		}
		if len(paths) > 1 {
			return usage(i18n.T("usage.one-folder", "now"))
		}
		// The open files are looked at every second.
		if watch < time.Second {
			return usage(i18n.T("usage.for"))
		}
		var p now.Progress
		// The disk is watched, and not the folder alone.
		disk := paths[0]
		if d, err := mounts.Find(disk); err == nil && d.Mount != "" {
			disk = d.Mount
		}
		hide := showWatch(s, &p, disk, watch)
		r, err := now.Run(c.Context(), paths[0], now.Options{For: watch}, &p)
		hide()
		out, flush := buffered(s)
		if err != nil {
			if asJSON {
				report.NowJSONError(out, paths[0], err)
			}
			if err := flush(); err != nil {
				return err
			}
			return err
		}
		if asJSON {
			report.NowJSON(out, r)
		} else {
			report.NowTable{W: out, Width: s.outWidth, Rows: s.rows(16)}.Add(r)
		}
		if err := flush(); err != nil {
			return err
		}
		if !report.NowComplete(r) {
			return exitError(exitIncomplete)
		}
		return nil
	}
	return c
}

// showWatch writes how far a watch is to the terminal until the function it
// returns is called.
func showWatch(s streams, p *now.Progress, path string, watch time.Duration) (hide func()) {
	if s.errWidth == 0 {
		return func() {}
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		start := time.Now()
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			grew := p.Grew.Load()
			sign := "+"
			if grew < 0 {
				sign, grew = "-", -grew
			}
			left := max(watch-time.Since(start), 0).Round(time.Second)
			line := i18n.T("now.watching", visible.Text(path), sign+units.Show(grew), left)
			// A line as wide as the terminal would move on to the next one.
			fmt.Fprint(s.err, "\r"+ansi.Truncate(line, s.errWidth-1, "…")+"\x1b[K")
			select {
			case <-stop:
				// Back to the start of the line, and clear it.
				fmt.Fprint(s.err, "\r\x1b[K")
				return
			case <-tick.C:
			}
		}
	}()
	return func() {
		close(stop)
		<-stopped
	}
}
