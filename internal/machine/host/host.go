// Package host looks at how busy the computer is, and lets this program step back for
// the others on it.
package host

import "runtime"

// Busy is what the computer does besides this program.
type Busy struct {
	// Load is the number of programs that wanted a CPU in the last minute, on average.
	Load float64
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
	if b.Used > crowded {
		return 1
	}
	free := runtime.NumCPU() - int(b.Load+0.5)
	return min(max(free, 1), Most)
}
