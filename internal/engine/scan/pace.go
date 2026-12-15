package scan

import (
	"container/heap"
	"slices"
	"time"
)

// How a scan finds out that its disk is faster with one reader. A hard disk has one arm,
// which many readers send back and forth: on a made-up one 16 readers took 175 s for what one
// took 33 s for, in the order of sweep. Nothing says which disks are like that. Those of most
// virtual machines say that they turn, and are far away from any arm. So a scan that is slow
// tries it.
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
		// The folders that wait change their order.
		if n == 1 {
			s.sweep.add(s.deep)
			s.deep = nil
		} else {
			s.deep = append(append(s.deep, s.sweep.ahead...), s.sweep.behind...)
			s.sweep = sweep{}
		}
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

// sweep is the folders that wait for a single reader, taken by their inode numbers as an arm
// passes over them. Filesystems put a folder near the place that its number stands for. ahead
// are those from the last one on, and behind those for the next pass.
type sweep struct {
	ahead, behind byNumber
	at            uint64
}

// add puts folders into the sweep.
func (s *sweep) add(list []job) {
	for _, j := range list {
		if j.file.Ino >= s.at {
			heap.Push(&s.ahead, j)
		} else {
			heap.Push(&s.behind, j)
		}
	}
}

// next takes the folder that comes next. There has to be one.
func (s *sweep) next() job {
	if len(s.ahead) == 0 {
		s.ahead, s.behind = s.behind, s.ahead
	}
	j := heap.Pop(&s.ahead).(job)
	s.at = j.file.Ino
	return j
}

// byNumber is a heap of folders with the lowest inode number first.
type byNumber []job

func (h byNumber) Len() int           { return len(h) }
func (h byNumber) Less(a, b int) bool { return h[a].file.Ino < h[b].file.Ino }
func (h byNumber) Swap(a, b int)      { h[a], h[b] = h[b], h[a] }
func (h *byNumber) Push(x any)        { *h = append(*h, x.(job)) }
func (h *byNumber) Pop() any {
	last := len(*h) - 1
	j := (*h)[last]
	// Nothing of it has to stay in memory.
	(*h)[last] = job{}
	*h = (*h)[:last]
	return j
}
