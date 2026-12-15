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
)

// newNow is `duxt now`.
func newNow(s streams) *cobra.Command {
	var asJSON bool
	var watch time.Duration
	c := &cobra.Command{
		Use:   "now [folder]",
		Short: "Show what fills a disk right now, without reading its folders",
		Long: `Show what fills a disk right now, without reading its folders.

duxt watches the disk that holds the folder for a while: how fast it fills, the
files that grew and the programs that wrote them, and the deleted files that
programs still hold open. It looks at the files every program holds open, every
second. With root it also follows each file made and written in between.`,
		Example: `  duxt now                  the disk of this folder, for 5 seconds
  duxt now --for 1m /var
  duxt now --json /data`,
	}
	f := c.Flags()
	f.SortFlags = false
	f.DurationVar(&watch, "for", 5*time.Second, "how long to watch, like 30s or 2m; Ctrl-C ends it early")
	f.BoolVar(&asJSON, "json", false, "write JSON")
	c.RunE = func(c *cobra.Command, args []string) error {
		paths, err := given(args)
		if err != nil {
			return err
		}
		if len(paths) > 1 {
			return usagef("now watches one disk: give one folder on it")
		}
		// The open files are looked at every second.
		if watch < time.Second {
			return usagef("--for needs at least a second, like 5s")
		}
		var p now.Progress
		hide := showWatch(s, &p, paths[0], watch)
		r, err := now.Run(c.Context(), paths[0], now.Options{For: watch}, &p)
		hide()
		if err != nil {
			return err
		}
		out, flush := buffered(s)
		if asJSON {
			report.NowJSON(out, r)
		} else {
			report.NowTable{W: out, Width: s.outWidth, Rows: max(s.outHeight-16, 5)}.Add(r)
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
