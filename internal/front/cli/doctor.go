package cli

import (
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/engine/doctor"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/report"
)

// newDoctor is `duxt doctor`.
func newDoctor(s streams) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "doctor [folder]",
		Short: "Show what duxt can see of a folder, and how fast its filesystem answers",
		Long: `Show what duxt can see of a folder: its filesystem and how full it is, whether
the filesystem records when files are made, which duxt grew needs, whether
duxt now can watch it, the scans saved of it, and how fast the filesystem
answers about the folder's names.`,
		Example: `  duxt doctor /data
  duxt doctor --json /data`,
	}
	c.Flags().BoolVar(&asJSON, "json", false, "write JSON")
	c.RunE = func(c *cobra.Command, args []string) error {
		if len(args) > 1 {
			return usagef("doctor looks at one folder")
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		top, err := filepath.Abs(paths[0])
		if err != nil {
			return err
		}
		store, storeErr := snap.DefaultStore()
		r := doctor.Run(top, store, storeErr)
		// Nothing can be said of a folder that is not there, but to a program.
		if r.DiskErr != nil && !asJSON {
			// With the path as it was given.
			if e := (*fs.PathError)(nil); errors.As(r.DiskErr, &e) {
				return &fs.PathError{Op: e.Op, Path: paths[0], Err: e.Err}
			}
			return r.DiskErr
		}
		out, flush := buffered(s)
		if asJSON {
			report.DoctorJSON(out, r)
		} else {
			report.Doctor(out, r, time.Now())
		}
		if err := flush(); err != nil {
			return err
		}
		// A folder that cannot be read is a failure; what a filesystem cannot
		// do is only an answer.
		if r.DiskErr != nil || r.ProbeErr != nil {
			return exitError(exitIncomplete)
		}
		return nil
	}
	return c
}
