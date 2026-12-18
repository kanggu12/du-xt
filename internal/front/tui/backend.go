package tui

import (
	"context"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Backend is what the screen asks of the machine: the commands ask the same of
// the same packages, so the screen shows what they would.
type Backend interface {
	// Scan measures a folder, as `duxt folder` and `duxt grew` do.
	Scan(ctx context.Context, path string, o scan.Options, p *scan.Progress) (*scan.Result, error)
	// Files are the n largest files right in a folder, as `duxt folder` lists them.
	Files(ctx context.Context, path string, n int) ([]scan.LargestFile, error)
	// Disk finds the filesystem a folder is on.
	Disk(path string) (mounts.Disk, error)
	// Usage is how full it is now.
	Usage(d mounts.Disk) (mounts.Usage, error)
	// Watch watches the filesystem of a folder for a while, as `duxt now`.
	Watch(ctx context.Context, path string, o now.Options) (*now.Result, error)
	// Look measures what is to be deleted and finds what has to stay, as `duxt delete`. All of
	// it is in the folder top.
	Look(ctx context.Context, top string, paths []string, p *scan.Progress) (*remove.Plan, error)
	// Delete deletes what a plan has.
	Delete(ctx context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result
	// Now is the time. The demo's moves a second at each reading for a frame, and with the
	// computer's clock when it is tried.
	Now() time.Time
}

// Machine is the Backend of this computer.
type Machine struct {
	// Scan are the options of every scan, as the command line gave them.
	Options scan.Options
	// Limit ends each scan after this long, as --time-limit, with what it
	// measured until then. 0 is no limit.
	Limit time.Duration
}

// Scan measures a folder with the command line's options and the moments
// asked for.
func (m Machine) Scan(ctx context.Context, path string, o scan.Options, p *scan.Progress) (*scan.Result, error) {
	opts := m.Options
	opts.Since = o.Since
	// The table has a row for the files right in the open folder.
	opts.Files = true
	// A scan the limit ends shows what it measured, as Esc does.
	if m.Limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, m.Limit)
		defer cancel()
	}
	return scan.Run(ctx, path, opts, p)
}

// Files lists the largest files right in a folder.
func (m Machine) Files(ctx context.Context, path string, n int) ([]scan.LargestFile, error) {
	return scan.Largest(ctx, path, n, m.Options)
}

// Disk finds the filesystem a folder is on.
func (Machine) Disk(path string) (mounts.Disk, error) { return mounts.Find(path) }

// Usage is how full a filesystem is now.
func (Machine) Usage(d mounts.Disk) (mounts.Usage, error) { return d.Usage() }

// Watch watches a filesystem, as `duxt now` does.
func (Machine) Watch(ctx context.Context, path string, o now.Options) (*now.Result, error) {
	return now.Run(ctx, path, o, &now.Progress{})
}

// Look measures what is to be deleted, whatever the options leave out of the screen.
func (m Machine) Look(ctx context.Context, top string, paths []string, p *scan.Progress) (*remove.Plan, error) {
	return remove.Look(ctx, paths, remove.Options{Top: top, Readers: m.Options.Readers}, p)
}

// Delete deletes what a plan has.
func (Machine) Delete(ctx context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result {
	return plan.Delete(ctx, p)
}

// Now is the time.
func (Machine) Now() time.Time { return time.Now() }
