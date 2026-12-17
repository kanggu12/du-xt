package host

import (
	"runtime"
	"testing"
)

// TestReadersStepBackForOthers asks for the readers of a gentle scan on a computer that
// is idle, busy, and short of memory, and on one of many CPUs that this program has a few of.
func TestReadersStepBackForOthers(t *testing.T) {
	cpus := runtime.GOMAXPROCS(0)
	for b, want := range map[Busy]int{
		{}:                              min(cpus, Most),
		{Load: 1000}:                    1,
		{Load: 0.4, Used: 0.61}:         1,
		{Load: 0.4, Used: 0.59}:         min(cpus, Most),
		{Load: float64(cpus) - 1.6}:     min(2, Most),
		{Load: 1000, CPUs: 1000 * cpus}: max(min(cpus-1, Most), 1),
		// Four fifths of the computer are busy, so four fifths of this program's CPUs are.
		{Load: 6.4 * float64(cpus), CPUs: 8 * cpus}: max(min(cpus-int(0.8*float64(cpus)+0.5), Most), 1),
	} {
		if got := Readers(b); got != want {
			t.Errorf("%+v: %d, want %d", b, got, want)
		}
	}
}
