package host

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Now reads what the computer does: the load from /proc/loadavg, its CPUs from
// /sys/devices/system/cpu/online, and the memory from /proc/meminfo. What cannot be read is 0.
func Now() Busy {
	var b Busy
	if s, err := os.ReadFile("/proc/loadavg"); err == nil {
		fmt.Sscan(string(s), &b.Load)
	}
	if s, err := os.ReadFile("/sys/devices/system/cpu/online"); err == nil {
		b.CPUs = online(string(s))
	}
	if s, err := os.ReadFile("/proc/meminfo"); err == nil {
		b.Used = used(s)
	}
	return b
}

// online counts the CPUs in a list such as "0-3,8-11": numbers and ranges of them. One it
// cannot read is 0.
func online(list string) int {
	n := 0
	for part := range strings.SplitSeq(strings.TrimSpace(list), ",") {
		from, to, ranged := strings.Cut(part, "-")
		if !ranged {
			to = from
		}
		a, errA := strconv.Atoi(from)
		b, errB := strconv.Atoi(to)
		if errA != nil || errB != nil || b < a {
			return 0
		}
		n += b - a + 1
	}
	return n
}

// used is the share of the memory in use in the text of /proc/meminfo: what is not
// available to start programs with.
func used(meminfo []byte) float64 {
	var total, available float64
	told := false
	for line := range bytes.Lines(meminfo) {
		name, value, _ := bytes.Cut(line, []byte(":"))
		fields := bytes.Fields(value)
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseFloat(string(fields[0]), 64)
		if err != nil {
			continue
		}
		switch string(name) {
		case "MemTotal":
			total = n
		case "MemAvailable":
			available, told = n, true
		}
	}
	// Linux before 3.14 does not tell what is available, and that is not none.
	if total <= 0 || !told || available > total {
		return 0
	}
	return 1 - available/total
}

// What the kernel calls the class of a program that may use a disk only when nobody else
// does, and how it is given.
const (
	whoThread = 1
	idleClass = 3
	classAt   = 13
)

// StepBack gives each thread of this program the lowest priority for CPUs and the idle
// one for disks. Threads made later take it from the one that makes them. duxt does not
// raise it again.
func StepBack() error {
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	// A thread that was not lowered yet can make another one meanwhile, which then has the
	// old priority: the list is read again until it has no thread that is new.
	done := map[int]bool{}
	for range 100 {
		tids, err := threads()
		if err != nil {
			return err
		}
		fresh := 0
		for _, tid := range tids {
			if !done[tid] {
				done[tid] = true
				fresh++
				if err := lowered(tid); err != nil {
					keep(err)
				}
			}
		}
		if fresh == 0 {
			break
		}
	}
	return first
}

// threads lists the threads of this program by their numbers. A test gives another list.
var threads = func() ([]int, error) {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return nil, err
	}
	tids := make([]int, 0, len(tasks))
	for _, t := range tasks {
		// Every name there is a number; one that is not is no thread.
		if tid, err := strconv.Atoi(t.Name()); err == nil {
			tids = append(tids, tid)
		}
	}
	return tids, nil
}

// lowered is lower, or what a test puts in its place.
var lowered = lower

// lower gives one thread the lowest priority for CPUs and the idle one for disks. One that
// ended meanwhile is no error.
func lower(tid int) error {
	var first error
	// For one thread: a group would take in the programs of the same pipe.
	if err := unix.Setpriority(unix.PRIO_PROCESS, tid, 19); err != nil && err != unix.ESRCH {
		first = err
	}
	// The disk is asked even when the CPUs were refused.
	if _, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, whoThread, uintptr(tid), idleClass<<classAt); errno != 0 && errno != unix.ESRCH && first == nil {
		first = errno
	}
	return first
}
