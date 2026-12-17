package host

import (
	"os"
	"strconv"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

// TestTheMemoryInUseIsRead reads the text of /proc/meminfo, and some that is not.
func TestTheMemoryInUseIsRead(t *testing.T) {
	for text, want := range map[string]float64{
		"MemTotal:       16000000 kB\nMemFree:          100000 kB\nMemAvailable:    4000000 kB\n": 0.75,
		"MemTotal:       16000000 kB\n":                              0,
		"MemAvailable:    4000000 kB\n":                              0,
		"MemTotal:       16000000 kB\nMemFree:          100000 kB\n": 0,
		"MemTotal: x kB\nMemAvailable: 9 kB\n":                       0,
		"MemTotal:       100 kB\nMemAvailable:    200 kB\n":          0,
	} {
		if got := used([]byte(text)); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	if b := Now(); b.Used <= 0 || b.Used >= 1 || b.Load < 0 {
		t.Errorf("%+v", b)
	}
}

// TestLateThreadsAreLoweredToo gives StepBack a list of threads that grows while it lowers
// them: each thread is lowered once, the reading stops when no thread is new, and a list that
// never stops growing is read 100 times at most.
func TestLateThreadsAreLoweredToo(t *testing.T) {
	saved, savedLower := threads, lowered
	t.Cleanup(func() { threads, lowered = saved, savedLower })
	low := map[int]int{}
	lowered = func(tid int) error {
		low[tid]++
		// One refused is told, and the others are lowered all the same.
		if tid == 3 {
			return unix.EPERM
		}
		return nil
	}
	// Two threads more at each of the first three reads.
	reads := 0
	threads = func() ([]int, error) {
		reads++
		var tids []int
		for tid := 1; tid <= 2*min(reads, 3); tid++ {
			tids = append(tids, tid)
		}
		return tids, nil
	}
	if err := StepBack(); err != unix.EPERM || reads != 4 || len(low) != 6 {
		t.Errorf("%v, %d reads, %v", err, reads, low)
	}
	for tid, n := range low {
		if n != 1 {
			t.Errorf("thread %d lowered %d times", tid, n)
		}
	}
	// A new thread at every read.
	reads = 0
	threads = func() ([]int, error) {
		reads++
		return []int{1000 + reads}, nil
	}
	if StepBack(); reads != 100 {
		t.Errorf("%d reads", reads)
	}
	// A list that cannot be read is told.
	threads = func() ([]int, error) { return nil, unix.EACCES }
	if err := StepBack(); err != unix.EACCES {
		t.Errorf("%v", err)
	}
}

// TestEveryThreadStepsBack lowers the priority of this test, then makes threads, and
// asks the kernel about each thread there is.
func TestEveryThreadStepsBack(t *testing.T) {
	if err := StepBack(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatal(err)
	}
	// Goroutines that wait in the kernel make the runtime start threads for others, more
	// than there are.
	var wg sync.WaitGroup
	for range len(before) + 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ts := unix.NsecToTimespec(200e6)
			unix.Nanosleep(&ts, nil)
		}()
	}
	// While they wait.
	ts := unix.NsecToTimespec(100e6)
	unix.Nanosleep(&ts, nil)
	tasks, err := os.ReadDir("/proc/self/task")
	wg.Wait()
	// There have to be threads that were made after it.
	if err != nil || len(tasks) <= len(before) {
		t.Fatalf("%d threads, %d before, %v", len(tasks), len(before), err)
	}
	for _, task := range tasks {
		tid, _ := strconv.Atoi(task.Name())
		// The kernel gives 20 less the value of nice.
		nice, err := unix.Getpriority(unix.PRIO_PROCESS, tid)
		prio, _, errno := unix.Syscall(unix.SYS_IOPRIO_GET, whoThread, uintptr(tid), 0)
		if err != nil || errno != 0 || nice != 1 || prio>>classAt != idleClass {
			t.Errorf("thread %d: priority %d, class %d, %v %v", tid, 20-nice, prio>>classAt, err, errno)
		}
	}
}

// TestTheCPUsOnlineAreCounted reads lists of CPUs as the kernel writes them.
func TestTheCPUsOnlineAreCounted(t *testing.T) {
	for list, want := range map[string]int{"0\n": 1, "0-127\n": 128, "0-3,8-11": 8, "0,2,4-5": 4, "": 0, "3-1": 0, "x": 0} {
		if got := online(list); got != want {
			t.Errorf("%q: %d, want %d", list, got, want)
		}
	}
}
