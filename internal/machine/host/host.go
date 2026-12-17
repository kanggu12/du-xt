// Package host looks at how busy the computer is, and lets this program step back for
// the others on it.
package host

import "runtime"

// Busy is what the computer does besides this program.
type Busy struct {
	// Load is the number of programs that wanted a CPU in the last minute, on average.
	Load float64
	// CPUs is how many CPUs the computer has, of which Load is. 0 is not known.
	CPUs int
	// Used is the share of the memory in use, from 0 to 1. It is 0 where it is not known.
	Used float64
}

// Most is how many readers a gentle scan has at most. A filesystem on a server answers
// every computer that mounts it, and more questions at once only take more of its time.
const Most = 8

// crowded is the share of the memory in use above which a gentle scan has a single reader:
// each one keeps folders open and their names in memory.
const crowded = 0.6

// Readers is how many folders a gentle scan reads at once: as many as there are CPUs that
// nobody uses, from 1 to Most, and 1 where the memory is crowded.
func Readers(b Busy) int {
	// The CPUs this program may use, which a container or its limit of CPU time can make
	// fewer than those of the computer.
	return readers(b, runtime.GOMAXPROCS(0))
}

// readers is Readers for a program that may use so many CPUs.
func readers(b Busy, ours int) int {
	if b.Used > crowded {
		return 1
	}
	// The load is of the whole computer, and its part on ours as large as theirs is of all.
	busy := b.Load
	if b.CPUs > ours {
		busy = b.Load * float64(ours) / float64(b.CPUs)
	}
	free := ours - int(busy+0.5)
	return min(max(free, 1), Most)
}
