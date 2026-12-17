// Package doctor looks at what duxt can see of a folder: its filesystem,
// whether the files there record when they were made, what a watch of it can
// see, the scans saved of it, and how fast the filesystem answers.
package doctor

import (
	"math"
	"slices"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/machine/fanwatch"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/hsm"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/machine/procs"
)

// Asks is how many names of the folder are timed: enough for the slowest of
// a hundred to mean something, and quick on a slow server.
const Asks = 200

// Report is what was found. Each part has the error that kept it from being
// known, and is left out then.
type Report struct {
	// Path is the folder, as an absolute path.
	Path string
	// Disk is its filesystem, and Usage how full that is.
	Disk     mounts.Disk
	DiskErr  error
	Usage    mounts.Usage
	UsageErr error
	// Dated is set when the filesystem records when files are made, which
	// `duxt grew` needs to tell new files from older ones written to.
	Dated    bool
	DatedErr error
	// Events is why fanotify cannot watch the filesystem, or nil when it
	// can. Without it `duxt now` sees only the files held open.
	Events error
	// Refused is how many programs' open files could not be read: those of
	// other users, without root.
	Refused  int
	ProcsErr error
	// Store is where saved scans are kept, and Saved the times of those of
	// the folder, the oldest first.
	Store    string
	Saved    []time.Time
	StoreErr error
	// Probe is how fast the filesystem answered about the folder's names.
	Probe    files.Probe
	ProbeErr error
	// Archive is set for a filesystem that keeps files on tape as well, as GPFS does. Mmlsattr
	// and Eeadm are where the programs of Storage Scale and Storage Archive are for it, or
	// empty where they are not.
	Archive         bool
	Mmlsattr, Eeadm string
}

// archive tells a filesystem that keeps files on tape as well. Tests put another one in.
var archive = mounts.Archive

// Run looks at a folder, given as an absolute path, and at the store of saved
// scans.
func Run(path string, store snap.Store, storeErr error) *Report {
	r := &Report{Path: path, Store: store.Dir, StoreErr: storeErr}
	r.Disk, r.DiskErr = mounts.Find(path)
	if r.DiskErr == nil {
		r.Usage, r.UsageErr = r.Disk.Usage()
		// A watch is started and stopped at once: whether it starts is the
		// answer.
		w, err := fanwatch.Start(r.Disk.Mount)
		if err == nil {
			w.Stop()
		}
		r.Events = err
		_, r.Refused, r.ProcsErr = procs.NewScanner(r.Disk.Holds).Scan()
	} else {
		r.UsageErr, r.Events, r.ProcsErr = r.DiskErr, r.DiskErr, r.DiskErr
	}
	r.Dated, r.DatedErr = files.Dated(path)
	if storeErr == nil {
		saved, err := store.List(path)
		r.StoreErr = err
		for _, s := range saved {
			r.Saved = append(r.Saved, s.At)
		}
	}
	r.Probe, r.ProbeErr = files.Ask(path, Asks)
	if r.Archive = archive(path); r.Archive {
		r.Mmlsattr, r.Eeadm = hsm.Mmlsattr(), hsm.Eeadm()
	}
	return r
}

// Spread is the times of the questions: the time half of them answered
// within, the time 99 in 100 did, and the slowest. With fewer than a hundred,
// the second is the slowest too.
func (r *Report) Spread() (middle, p99, slowest time.Duration) {
	list := slices.Clone(r.Probe.Asks)
	if len(list) == 0 {
		return 0, 0, 0
	}
	slices.Sort(list)
	// The nearest rank: the first time that q of the questions are within.
	at := func(q float64) time.Duration {
		return list[min(max(int(math.Ceil(q*float64(len(list))))-1, 0), len(list)-1)]
	}
	return at(0.5), at(0.99), list[len(list)-1]
}
