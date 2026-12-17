package host

import (
	"runtime"
	"testing"
)

// TestReadersStepBackForOthers asks for the readers of a gentle scan on a computer that
// is idle, busy, and short of memory.
func TestReadersStepBackForOthers(t *testing.T) {
	for b, want := range map[Busy]int{
		{}:                                      min(runtime.NumCPU(), Most),
		{Load: 1000}:                            1,
		{Load: 0.4, Used: 0.61}:                 1,
		{Load: 0.4, Used: 0.59}:                 min(runtime.NumCPU(), Most),
		{Load: float64(runtime.NumCPU()) - 1.6}: min(2, Most),
	} {
		if got := Readers(b); got != want {
			t.Errorf("%+v: %d, want %d", b, got, want)
		}
	}
}
