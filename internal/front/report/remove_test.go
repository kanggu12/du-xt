package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// inUse is one that a container has mounted.
func inUse() *remove.Item {
	return &remove.Item{Given: "data", Path: "/srv/data", Err: remove.ErrInUse, Where: "/inside", Programs: []remove.Program{{PID: 907, Name: "postgres"}, {PID: 2481, Name: "java"}}}
}

// TestWhoHasItMountedIsSaid names the containers, for people and for programs.
func TestWhoHasItMountedIsSaid(t *testing.T) {
	if got := Stays(inUse()); got != "it, or a folder in it, is mounted at /inside in a container or a service: postgres 907 +1" {
		t.Error(got)
	}
	// Mounted by the time it was to be deleted.
	it := inUse()
	if got := Reason(&remove.SeenError{Err: it.Err, Where: it.Where, Programs: it.Programs}, ""); got != Stays(it) {
		t.Error(got)
	}
	if got := Reason(&remove.SeenError{Err: remove.ErrShown, Where: "/home/data"}, ""); got != "it, or a folder in it, is also in use at /home/data, by a bind mount" {
		t.Error(got)
	}
	var b bytes.Buffer
	RemoveJSON(&b, remove.MadeUp([]*remove.Item{inUse()}, mounts.Disk{}, mounts.Usage{}, time.Now()), true, nil)
	if want := `"error":"a container or a service has it mounted","where":"/inside","programs":[{"pid":907,"name":"postgres","files":0},{"pid":2481,"name":"java","files":0}]}`; !strings.Contains(b.String(), want) || !json.Valid(b.Bytes()) {
		t.Errorf("%s", b.String())
	}
}

// TestTheSumSaysWhatStays has something in a folder that cannot be deleted, and programs that
// could not be asked.
func TestTheSumSaysWhatStays(t *testing.T) {
	some := ledger.Exactly(4096)
	for fixed, most := range map[int]string{0: `"at_most":false`, 1: `"at_most":true`} {
		it := &remove.Item{Path: "/srv/a", Sizes: tree.Sizes{Disk: some, Apparent: some, Freed: some, Inodes: some}, Fixed: fixed, FixedAt: "/srv/a/locked"}
		p := remove.MadeUp([]*remove.Item{it}, mounts.Disk{Type: "ext4"}, mounts.Usage{}, time.Now())
		p.Unseen = 4
		var b bytes.Buffer
		RemoveJSON(&b, p, true, nil)
		if n := strings.Count(b.String(), most); n != 2 || !strings.Contains(b.String(), most+`,"unseen":4,"disks"`) || !json.Valid(b.Bytes()) {
			t.Errorf("%d fixed: %s", fixed, b.String())
		}
	}
}

// TestANameIsExact has names that are to be told from others.
func TestANameIsExact(t *testing.T) {
	for _, c := range []struct {
		it   remove.Item
		want string
	}{
		{remove.Item{Path: "/a b"}, "/a b/"},
		{remove.Item{Path: "/a "}, `/a\x20/`},
		{remove.Item{Path: "/a ", Kind: remove.File}, `/a\x20`},
		{remove.Item{Path: `/a\x20`, Kind: remove.File}, `/a\\x20`},
		{remove.Item{Path: "/a\u3000", Kind: remove.Link}, `/a\u3000 (a link)`},
	} {
		if got := ItemName(&c.it); got != c.want {
			t.Errorf("%q: %q, want %q", c.it.Path, got, c.want)
		}
	}
}
