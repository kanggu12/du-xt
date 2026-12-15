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
	// leave is the longest wait for the other readers to finish the folders they are in.
	// One with a million files can take minutes, and the trial has to be another time.
	leave = 10 * time.Second
	// again is the time to the next try when one was not clear, and sure when one reader
	// was faster. Each wait is twice the one before it, so the tries of a long scan take a
	// small part of it.
	again = 10 * time.Second
	sure  = 40 * time.Second
	// parts is how many times the names are counted in a trial.
	parts = 5
)

// pace lets one reader work alone for a while when the scan is slow, and leaves it at that
// when more was read in the time than before and after it. It asks again later, as the next
// folders can be on another disk. It ends with the scan, which all says.
func (s *scan) pace(all <-chan struct{}, most func(int)) {
	// pause waits, and says whether the scan goes on. One that was stopped can have a
	// reader that hangs, on a server that does not answer.
	pause := func(d time.Duration) bool {
		select {
		case <-all:
			return false
		case <-time.After(d):
			return !s.stopped.Load()
		}
	}
	// rate is how many names a second were read in a trial: the middle one of its parts,
	// as one large folder in it says nothing of the disk.
	rate := func() (names int64, ok bool) {
		var list [parts]int64
		for i := range list {
			before := s.progress.Inodes.Load()
			if !pause(trial / parts) {
				return 0, false
			}
			list[i] = s.progress.Inodes.Load() - before
		}
		slices.Sort(list[:])
		return list[parts/2] * parts * int64(time.Second) / int64(trial), true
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
	// left waits until no more than one is reading. Before that a trial of one would count
	// what the others read.
	left := func() (alone, ok bool) {
		for range leave / settle {
			if !pause(settle) {
				return false, false
			}
			s.mu.Lock()
			busy := s.busy
			s.mu.Unlock()
			if busy <= 1 {
				return true, true
			}
		}
		return false, true
	}
	// try looks at many readers, at one, and at many again: a scan gets faster as it goes
	// on, with more of the disk in the cache, and one reader would look better for that
	// alone. It leaves many at work, and says how many names a second one gave.
	try := func() (better answer, one int64, ok bool) {
		before, ok := rate()
		// The first part can be in the cache, and the disk comes after it.
		for ok && before > slow {
			before, ok = rate()
		}
		if !ok {
			return unclear, 0, false
		}
		limit(1)
		alone, ok := left()
		if alone {
			one, ok = rate()
		}
		limit(0)
		if !ok || !alone {
			return unclear, 0, ok
		}
		if !pause(settle) {
			return unclear, 0, false
		}
		after, ok := rate()
		switch {
		// A little more can be chance, as folders differ.
		case one > after+after/10 && one > before:
			return oneReader, one, ok
		case one < min(before, after)*2/3:
			return manyReaders, one, ok
		}
		return unclear, one, ok
	}
	for wait := again; ; wait *= 2 {
		better, one, ok := try()
		if !ok || better == manyReaders {
			return
		}
		if better == oneReader {
			limit(1)
			wait = max(wait, sure)
		}
		for waited := time.Duration(0); waited < wait; waited += trial {
			now, ok := rate()
			if !ok {
				return
			}
			// So much more is another disk, and many can be better there.
			if better == oneReader && now > 4*one {
				break
			}
		}
		if better == oneReader {
			limit(0)
			if !pause(settle) {
				return
			}
		}
	}
}

// answer is what a try found out.
type answer int

const (
	unclear answer = iota
	oneReader
	manyReaders
)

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
