package accounts

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake replaces the lists and the name service for a test. service is a shell
// script.
func fake(t *testing.T, users, groups, service string) {
	t.Helper()
	dir := t.TempDir()
	old, oldGetent, oldWait := files, getent, wait
	t.Cleanup(func() { files, getent, wait = old, oldGetent, oldWait })
	files = [2]string{filepath.Join(dir, "passwd"), filepath.Join(dir, "group")}
	getent, wait = filepath.Join(dir, "getent"), 300*time.Millisecond
	for name, text := range map[string]string{files[0]: users, files[1]: groups, getent: "#!/bin/sh\n" + service} {
		if err := os.WriteFile(name, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNamesComeFromTheListsAndTheService(t *testing.T) {
	fake(t, `# a comment
root:x:0:0:root:/root:/bin/sh

+nis:x:7::::
broken line
no:x:number:1::
kang:x:1000:1000::/home/kang:/bin/sh
second:x:1000:1000::/:/bin/sh
`, "staff:x:50:\n", `
# Asked for the users that the lists do not have, as getent would be.
[ "$1" = passwd ] || exit 9
for id in "$@"; do
	[ "$id" = 4242 ] && echo "dir.user:*:4242:4242::/home/dir.user:/bin/sh"
done
exit 2
`)
	got := Names([]uint32{0, 1000, 4242, 7, 99}, false)
	if want := map[uint32]string{0: "root", 1000: "kang", 4242: "dir.user"}; !maps.Equal(got, want) {
		t.Errorf("users %v, want %v", got, want)
	}
	if got := Names([]uint32{50, 51}, true); !maps.Equal(got, map[uint32]string{50: "staff"}) {
		t.Errorf("groups %v", got)
	}
}

// TestAGroupWithThousandsOfMembers has a line of 100 KB, as a university has for its students.
func TestAGroupWithThousandsOfMembers(t *testing.T) {
	fake(t, "", "before:x:1:\nstudents:x:2:"+strings.Repeat("a-student,", 10_000)+"last\nafter:x:3:\n", "exit 2\n")
	want := map[uint32]string{1: "before", 2: "students", 3: "after"}
	if got := Names([]uint32{1, 2, 3}, true); !maps.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestAServiceThatDoesNotAnswerLeavesTheNumbers(t *testing.T) {
	fake(t, "root:x:0:0::/:/bin/sh\n", "", "exec sleep 30\n")
	start := time.Now()
	got := Names([]uint32{0, 4242}, false)
	if !maps.Equal(got, map[uint32]string{0: "root"}) || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %v", got, time.Since(start))
	}
}

func TestTheNamesOfThisSystem(t *testing.T) {
	if got := Names([]uint32{0}, false); got[0] != "root" {
		t.Errorf("%v", got)
	}
}

// TestAHomeComesFromTheListAndTheService asks for users by name and by number.
func TestAHomeComesFromTheListAndTheService(t *testing.T) {
	fake(t, "# a comment\nkang:x:1000:1000::/home/kang:/bin/sh\nshort:x:1001\n", "", `
[ "$1" = passwd ] || exit 9
case "$2" in 4242|dir.user) echo "dir.user:*:4242:4242::/home/dir.user:/bin/sh" ;; *) exit 2 ;; esac
`)
	for user, want := range map[string]string{"1000": "/home/kang", "kang": "/home/kang", "4242": "/home/dir.user", "dir.user": "/home/dir.user", "1001": "", "99": "", "nobody here": "", "": ""} {
		if got := Home(user); got != want {
			t.Errorf("%q: %q, want %q", user, got, want)
		}
	}
}
