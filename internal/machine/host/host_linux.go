package host

import (
	"bytes"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// Now reads what the computer does: the load from /proc/loadavg, and the memory from
// /proc/meminfo. What cannot be read is 0.
func Now() Busy {
	var b Busy
	if s, err := os.ReadFile("/proc/loadavg"); err == nil {
		fmt.Sscan(string(s), &b.Load)
	}
	if s, err := os.ReadFile("/proc/meminfo"); err == nil {
		b.Used = used(s)
	}
	return b
}

// used is the share of the memory in use in the text of /proc/meminfo: what is not
// available to start programs with.
func used(meminfo []byte) float64 {
	var total, available float64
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
			available = n
		}
	}
	if total <= 0 || available > total {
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
// one for disks. Threads made later take it from the one that makes them. It is for
// good: a program may lower its own priority, and only root may raise it again.
func StepBack() error {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return err
	}
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	for _, t := range tasks {
		tid, err := strconv.Atoi(t.Name())
		if err != nil {
			continue
		}
		// For one thread: a group would take in the programs of the same pipe.
		if err := unix.Setpriority(unix.PRIO_PROCESS, tid, 19); err != nil && err != unix.ESRCH {
			keep(err)
		}
		if _, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, whoThread, uintptr(tid), idleClass<<classAt); errno != 0 && errno != unix.ESRCH {
			keep(errno)
		}
	}
	return first
}
