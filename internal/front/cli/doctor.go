package cli

import (
	"errors"
	"io/fs"
	"time"

	"github.com/spf13/cobra"

	"github.com/kanggu12/du-xt/internal/engine/doctor"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/front/report"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// newDoctor is `duxt doctor`.
func newDoctor(s streams) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:     "doctor [folder]",
		Short:   i18n.T("help.doctor.short"),
		Long:    i18n.T("help.doctor.long"),
		Example: i18n.T("help.doctor.example"),
	}
	c.Flags().BoolVar(&asJSON, "json", false, i18n.T("help.json"))
	c.RunE = func(c *cobra.Command, args []string) error {
		if len(args) > 1 {
			return usage(i18n.T("usage.one-folder", "doctor"))
		}
		paths, err := given(args)
		if err != nil {
			return err
		}
		top, err := mounts.Absolute(paths[0])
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
