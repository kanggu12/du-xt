package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/front/tui"
)

// newBrowse is `duxt browse`: the screen. duxt alone in a terminal opens it
// on the folder it is in.
func newBrowse(s streams) *cobra.Command {
	var o scanOptions
	var sf screenFlags
	c := &cobra.Command{
		Use:   "browse [folder]",
		Short: "Open the screen: the folders by size, with what grew lately",
		Long: `Open the screen: the folders by size, with what each grew lately, how fast
the disk fills, and what grows it now. duxt with no folder in a terminal opens
it too.

The screen stays on the disk the folder is on, as du -x does: its free space and
how fast it fills are that disk's.`,
		Example: `  duxt browse /
  duxt browse --cross-file-system /data`,
	}
	f := c.Flags()
	f.SortFlags = false
	o.ownFlags(f)
	f.BoolVar(&sf.cross, "cross-file-system", false, "go into the other filesystems mounted inside too, as du does")
	// -x is what the screen does anyway; it stays for the habit of typing it.
	// --errors is for lines: the screen marks what could not be read itself.
	for _, name := range []string{"one-file-system", "errors"} {
		_ = f.MarkHidden(name)
	}
	f.StringVar(&sf.theme, "theme", "", "dark or light: the colors of the screen (default: what the terminal says)")
	// For the tests and the README's pictures: one frame, written out.
	f.StringVar(&sf.snapshot, "snapshot", "", "write one frame of `WxH` and end")
	f.StringVar(&sf.keys, "keys", "", "with --snapshot, the keys to press first, like down,right")
	f.BoolVar(&sf.demo, "demo", false, "with --snapshot, a made-up server instead of this computer")
	for _, name := range []string{"snapshot", "keys", "demo"} {
		_ = f.MarkHidden(name)
	}
	c.RunE = func(c *cobra.Command, args []string) error {
		if len(args) > 1 {
			return usagef("browse opens one folder")
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		if sf.theme != "" && sf.theme != "dark" && sf.theme != "light" {
			return usagef("--theme is dark or light")
		}
		if sf.cross && o.OneFilesystem {
			return usagef("-x and --cross-file-system say the opposite")
		}
		// The demo's clock and numbers are made for one frame at a time.
		if (sf.demo || sf.keys != "") && sf.snapshot == "" {
			return usagef("--demo and --keys go with --snapshot")
		}
		if err := o.prepare(); err != nil {
			return err
		}
		return browse(c, s, paths[0], o, sf)
	}
	return c
}

// screenFlags are the options of the screen besides those of the scan. duxt
// alone has none of them.
type screenFlags struct {
	theme, snapshot, keys string
	demo, cross           bool
}

// browse opens the screen on a folder, or writes one frame of it.
func browse(c *cobra.Command, s streams, top string, o scanOptions, sf screenFlags) error {
	// The header's free space and rate are those of one disk, so the folders
	// under it are too, unless asked otherwise.
	o.OneFilesystem = !sf.cross
	// duxt alone comes here with the options of the lines.
	o.own = true
	if err := o.leftOut([]string{top}); err != nil {
		return err
	}
	o.Options = o.following(top)
	var b tui.Backend = tui.Machine{Options: o.Options, Limit: o.limit}
	if sf.demo {
		b = tui.NewDemo()
	}
	if sf.snapshot != "" {
		w, h, ok := screenSize(sf.snapshot)
		if !ok {
			return usagef("--snapshot is a size like 120x32")
		}
		var list []string
		if sf.keys != "" {
			list = strings.Split(sf.keys, ",")
		}
		frame, err := tui.Snapshot(b, top, w, h, sf.theme != "light", list)
		if err != nil {
			return usageError{err}
		}
		_, err = fmt.Fprintln(s.out, frame)
		return err
	}
	if !s.screen {
		return errors.New("the screen needs a terminal; duxt with a folder writes the same as lines")
	}
	complete, err := tui.Run(c.Context(), b, top, tui.Options{Theme: sf.theme})
	if err != nil {
		return err
	}
	// The screen ends as duxt with a folder would: 1 when part was not measured.
	if !complete {
		return exitError(exitIncomplete)
	}
	return nil
}

// screenSize reads a size like 120x32.
func screenSize(s string) (w, h int, ok bool) {
	a, b, found := strings.Cut(s, "x")
	w, errW := strconv.Atoi(a)
	h, errH := strconv.Atoi(b)
	return w, h, found && errW == nil && errH == nil && w > 0 && h > 0 && w <= 1000 && h <= 1000
}
