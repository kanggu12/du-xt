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
	"strings"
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
	if len(rest) > 0 {
		read(bytes.NewReader(ask([2]string{"passwd", "group"}[which], rest...)), want, names)
	}
	return names
}

// ask asks the name service about some keys, and returns its lines.
func ask(db string, keys ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, getent, append([]string{db}, keys...)...)
	// The output is read before the end, which a program that hangs never
	// reaches: the wait ends it.
	cmd.WaitDelay = wait
	// getent ends with 2 when some numbers have no name, and writes the others.
	out, _ := cmd.Output()
	return out
}

// Home returns the home folder of a user, who is given by name or by number, or nothing
// where nobody knows it.
func Home(user string) string {
	if user == "" {
		return ""
	}
	if f, err := os.Open(files[0]); err == nil {
		defer f.Close()
		if home := homeIn(f, user); home != "" {
			return home
		}
	}
	return homeIn(bytes.NewReader(ask("passwd", user)), user)
}

// lines reads a list line by line. A group has all of its members in one, which can be more than
// a Scanner takes by itself: it would end there, and the names after it would be missing.
func lines(r io.Reader) *bufio.Scanner {
	s := bufio.NewScanner(r)
	s.Buffer(nil, 1<<30)
	return s
}

// homeIn finds the home folder of a user in lines in the form of /etc/passwd.
func homeIn(r io.Reader, user string) string {
	s := lines(r)
	for s.Scan() {
		// The name, a password, the number, the group's, a remark, the folder and the shell.
		if f := strings.Split(s.Text(), ":"); len(f) >= 6 && (f[0] == user || f[2] == user) {
			return f[5]
		}
	}
	return ""
}

// read takes the names of the numbers wanted from lines in the form of
// /etc/passwd and /etc/group: the name, a password, the number, and more.
func read(r io.Reader, want map[uint32]bool, names map[uint32]string) {
	s := lines(r)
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
