package scan

import (
	"slices"
	"time"
)

// How a scan finds out that its disk is faster with one reader. A hard disk has one arm,
// which many readers send back and forth: on a made-up one 16 readers took 63 s for what one
// took 47 s for. Nothing says which disks are like that. Those of most virtual machines say
// that they turn, and are far away from any arm. So a scan that is slow tries it.
const (
	// slow is the number of names a second below which a scan tries. An SSD with
	// nothing in the cache gives a hundred times as many.
	slow = 3000
	// trial is how long each of the two ways is looked at, and settle the time that
	// the readers have to come to rest in between.
	trial  = 3 * time.Second
	settle = time.Second
	// again is the time to the next try when one was not clear.
	again = 10 * time.Second
	// parts is how many times the names are counted in a trial.
	parts = 5
)

// pace lets one reader work alone for a while when the scan is slow, and leaves it at that
// when more was read in the time than before and after it. It ends with the scan, which all
// says.
func (s *scan) pace(all <-chan struct{}, most func(int)) {
	// rate is how many names a second were read in a trial: the middle one of its parts,
	// as one large folder in it says nothing of the disk.
	rate := func(d time.Duration) (names int64, ok bool) {
		var list [parts]int64
		for i := range list {
			before := s.progress.Inodes.Load()
			select {
			case <-all:
				return 0, false
			case <-time.After(d / parts):
				list[i] = s.progress.Inodes.Load() - before
			}
		}
		slices.Sort(list[:])
		return list[parts/2] * parts * int64(time.Second) / int64(d), true
	}
	// limit sets how many may read.
	limit := func(n int) {
		most(n)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.most = n
		s.ready.Broadcast()
	}
	// try looks at many readers, at one, and at many again: a scan gets faster as it goes
	// on, with more of the disk in the cache, and one reader would look better for that
	// alone. better says which way was, and 0 that it is not clear.
	try := func() (better int, ok bool) {
		before, ok := rate(trial)
		// The first part can be in the cache, and the disk comes after it.
		for ok && before > slow {
			before, ok = rate(trial)
		}
		if !ok {
			return 0, false
		}
		limit(1)
		_, ok = rate(settle)
		one, ok1 := rate(trial)
		limit(0)
		_, ok2 := rate(settle)
		after, ok3 := rate(trial)
		switch {
		case !ok || !ok1 || !ok2 || !ok3:
			return 0, false
		// A little more can be chance, as folders differ.
		case one > after+after/10 && one > before:
			return 1, true
		case one < min(before, after)*2/3:
			return many, true
		}
		return 0, true
	}
	for range 3 {
		better, ok := try()
		if better == 1 {
			limit(1)
		}
		if better != 0 || !ok {
			return
		}
		if _, ok = rate(again); !ok {
			return
		}
	}
}

// many stands for all readers.
const many = 2
