package mounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestFindNamesTheFilesystem(t *testing.T) {
	d, err := Find(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if d.Mount == "" || d.Type == "" || !d.Holds(d.Dev) {
		t.Errorf("%+v", d)
	}
	u, err := d.Usage()
	if err != nil || u.Used <= 0 || u.Free < 0 {
		t.Errorf("%+v, %v", u, err)
	}
	if _, err := Find(filepath.Join(t.TempDir(), "gone")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a path that is not there: %v", err)
	}
}

func TestTheTableIsRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mountinfo")
	text := "36 35 98:0 /mnt1 /mnt\\040two rw,noatime master:1 - ext3 /dev/root rw,errors=continue\n" +
		"604 844 0:77 / /var/lib/docker/x/merged rw shared:329 - overlay overlay rw,lowerdir=/l,upperdir=/var/lib/docker/x/diff,workdir=/w\n" +
		"broken line\n"
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := table(p)
	if err != nil || len(lines) != 2 {
		t.Fatalf("%+v, %v", lines, err)
	}
	if l := lines[0]; l.point != "/mnt two" || l.kind != "ext3" || l.source != "/dev/root" {
		t.Errorf("%+v", l)
	}
	if up, ok := lines[1].option("upperdir"); !ok || up != "/var/lib/docker/x/diff" {
		t.Errorf("upperdir %q", up)
	}
}
