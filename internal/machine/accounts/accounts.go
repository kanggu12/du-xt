// Package accounts names users and groups by their numbers.
package accounts

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// Places the names are read from. Tests change them.
var (
	// files are the local lists, of users and of groups.
	files = [2]string{"/etc/passwd", "/etc/group"}
	// getent asks the system's name service, which knows the users of a
	// directory such as LDAP as well.
	getent = "getent"
	// wait is how long the name service may take. A directory that does not
	// answer leaves the numbers.
	wait = 2 * time.Second
)

// Names returns the names of users, or of groups, by their numbers. A number
// without a name is left out.
func Names(ids []uint32, groups bool) map[uint32]string {
	which := 0
	if groups {
		which = 1
	}
	names := map[uint32]string{}
	want := map[uint32]bool{}
	for _, id := range ids {
		want[id] = true
	}
	if f, err := os.Open(files[which]); err == nil {
		read(f, want, names)
		f.Close()
	}
	// What the local list does not have, the name service is asked about at
	// once.
	var rest []string
	for id := range want {
		if _, ok := names[id]; !ok {
			rest = append(rest, strconv.FormatUint(uint64(id), 10))
		}
	}
	if len(rest) == 0 {
		return names
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	db := [2]string{"passwd", "group"}[which]
	cmd := exec.CommandContext(ctx, getent, append([]string{db}, rest...)...)
	// The output is read before the end, which a program that hangs never
	// reaches: the wait ends it.
	cmd.WaitDelay = wait
	// getent ends with 2 when some numbers have no name, and writes the others.
	out, _ := cmd.Output()
	read(bytes.NewReader(out), want, names)
	return names
}

// read takes the names of the numbers wanted from lines in the form of
// /etc/passwd and /etc/group: the name, a password, the number, and more.
func read(r io.Reader, want map[uint32]bool, names map[uint32]string) {
	s := bufio.NewScanner(r)
	for s.Scan() {
		f := bytes.SplitN(s.Bytes(), []byte(":"), 4)
		if len(f) < 3 || len(f[0]) == 0 || f[0][0] == '#' || f[0][0] == '+' || f[0][0] == '-' {
			continue
		}
		id, err := strconv.ParseUint(string(f[2]), 10, 32)
		if err != nil || !want[uint32(id)] {
			continue
		}
		// The first line with a number names it, as the C library does.
		if _, ok := names[uint32(id)]; !ok {
			names[uint32(id)] = string(f[0])
		}
	}
}
