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
	var snapshot, keys, theme string
	var demo bool
	c := &cobra.Command{
		Use:   "browse [folder]",
		Short: "Open the screen: the folders by size, with what grew lately",
		Long: `Open the screen: the folders by size, with what each grew lately, how fast
the disk fills, and what grows it now. duxt with no folder in a terminal opens
it too.`,
		Example: `  duxt browse /data
  duxt browse -x /`,
	}
	f := c.Flags()
	f.SortFlags = false
	o.flags(f)
	f.StringVar(&theme, "theme", "", "dark or light: the colors of the screen (default: what the terminal says)")
	// For the tests and the README's pictures: one frame, written out.
	f.StringVar(&snapshot, "snapshot", "", "write one frame of `WxH` and end")
	f.StringVar(&keys, "keys", "", "with --snapshot, the keys to press first, like down,right")
	f.BoolVar(&demo, "demo", false, "with --snapshot, a made-up server instead of this computer")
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
		if theme != "" && theme != "dark" && theme != "light" {
			return usagef("--theme is dark or light")
		}
		if err := o.prepare(); err != nil {
			return err
		}
		return browse(c, s, paths[0], o, theme, snapshot, keys, demo)
	}
	return c
}

// browse opens the screen on a folder, or writes one frame of it.
func browse(c *cobra.Command, s streams, top string, o scanOptions, theme, snapshot, keys string, demo bool) error {
	var b tui.Backend = tui.Machine{Options: o.Options}
	if demo {
		b = tui.NewDemo()
	}
	if snapshot != "" {
		w, h, ok := screenSize(snapshot)
		if !ok {
			return usagef("--snapshot is a size like 120x32")
		}
		var list []string
		if keys != "" {
			list = strings.Split(keys, ",")
		}
		frame, err := tui.Snapshot(b, top, w, h, theme != "light", list)
		if err != nil {
			return usageError{err}
		}
		_, err = fmt.Fprintln(s.out, frame)
		return err
	}
	if !s.screen {
		return errors.New("the screen needs a terminal; duxt FOLDER writes the same as lines")
	}
	return tui.Run(c.Context(), b, top, tui.Options{Theme: theme})
}

// screenSize reads a size like 120x32.
func screenSize(s string) (w, h int, ok bool) {
	a, b, found := strings.Cut(s, "x")
	w, errW := strconv.Atoi(a)
	h, errH := strconv.Atoi(b)
	return w, h, found && errW == nil && errH == nil && w > 0 && h > 0 && w <= 1000 && h <= 1000
}
