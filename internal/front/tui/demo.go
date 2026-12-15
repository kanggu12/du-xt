package tui

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Demo is a made-up server's /srv, for the README's pictures and the tests: a
// backup that came in the night, a git server that writes its packs, and a
// disk filling at 2 MB a second. Its clock moves a second at each reading of
// the time, and the length of a look at each look.
type Demo struct {
	// At is when the demo stands, and ticks how many seconds have gone.
	At    time.Time
	ticks int
	// looks counts the looks of the now screen, and uploaded is how large the upload that
	// they see has become.
	looks    int
	uploaded int64
}

// NewDemo returns the demo at a fixed time.
func NewDemo() *Demo { return &Demo{At: time.Date(2026, 12, 15, 15, 2, 0, 0, time.Local)} }

// Sizes of the demo.
const (
	kb = int64(1) << 10
	mb = kb << 10
	gb = mb << 10
)

// node is a folder of the demo, with its files as sums.
type node struct {
	name string
	// files is the space of the files directly in it, and count how many.
	files int64
	count int
	// born and written are how long ago its files were made and written.
	born, written time.Duration
	folders       []node
}

// srv is the demo's tree.
func srv() node {
	day, hour, minute := 24*time.Hour, time.Hour, time.Minute
	old := 400 * day
	return node{name: "/srv", files: 2 * gb, count: 3, born: old, written: old, folders: []node{
		{name: "backup", born: old, written: old, folders: []node{
			{name: "daily", born: old, written: old, folders: []node{
				// The one of tonight, which is being written.
				{name: "2026-12-15", born: 3 * minute, written: 3 * minute, folders: []node{
					{name: "db", files: 24 * mb, count: 1, born: 3 * minute, written: minute},
				}},
				{name: "2026-12-14", born: 20 * hour, written: 20 * hour, folders: []node{
					{name: "db", files: 40*gb + 200*mb, count: 12, born: 20 * hour, written: 20 * hour},
				}},
				{name: "2026-12-13", born: 44 * hour, written: 44 * hour, folders: []node{
					{name: "db", files: 39*gb + 600*mb, count: 12, born: 44 * hour, written: 44 * hour},
				}},
				{name: "2026-12-12", files: 30 * gb, count: 12, born: 68 * hour, written: 68 * hour},
			}},
			{name: "monthly", files: 22 * gb, count: 8, born: 40 * day, written: 40 * day},
			{name: "weekly", files: 10 * gb, count: 4, born: 9 * day, written: 9 * day},
			{name: "wal", files: 5600 * mb, count: 350, born: 3 * day, written: 3 * day, folders: []node{
				{name: "current", files: 800 * mb, count: 50, born: 40 * minute, written: 2 * minute},
			}},
		}},
		{name: "docker", born: old, written: old, folders: []node{
			{name: "overlay2", files: 36 * gb, count: 410_000, born: 120 * day, written: 120 * day},
			{name: "volumes", files: 8400 * mb, count: 9_100, born: 200 * day, written: hour},
			{name: "image", files: 1100 * mb, count: 300, born: 120 * day, written: 120 * day},
		}},
		{name: "git", born: old, written: old, folders: []node{
			{name: "mirror", files: 40 * gb, count: 61_204, born: 200 * day, written: 30 * day},
			{name: "lfs", files: 4*gb + 100*mb, count: 2_311, born: 90 * day, written: 90 * day, folders: []node{
				{name: "objects", files: 1400 * mb, count: 3, born: 5 * hour, written: 10 * minute},
			}},
		}},
		{name: "postgres", files: 31 * gb, count: 6_200, born: 300 * day, written: minute},
		{name: "minio", files: 14200 * mb, count: 88_000, born: 70 * day, written: 70 * day},
		{name: "home", files: 6300 * mb, count: 40_000, born: old, written: old},
		{name: "www", files: 200 * mb, count: 1_022, born: 60 * day, written: 60 * day, folders: []node{
			{name: "logs", files: 2900 * mb, count: 6, born: 30 * day, written: 10 * minute},
			{name: "uploads", files: 900 * mb, count: 17_000, born: 50 * day, written: 50 * day, folders: []node{
				{name: "2026-12", files: 310 * mb, count: 412, born: 9 * hour, written: 9 * hour},
			}},
		}},
		{name: "cache", files: 3100 * mb, count: 12_000, born: 2 * day, written: 2 * day},
		{name: "mail", files: 2200 * mb, count: 30_000, born: 300 * day, written: 3 * minute},
		{name: "tmp", files: 600 * mb, count: 40, born: 6 * hour, written: 6 * hour},
		{name: "lost+found", born: old, written: old},
	}}
}

// demos are the trees made so far, by where they stand and what was asked. Nothing
// changes in a tree once it is finished, and the tests draw hundreds of frames of one.
var demos sync.Map

// Scan builds the demo's tree with the moments asked for.
func (d *Demo) Scan(_ context.Context, path string, o scan.Options, p *scan.Progress) (*scan.Result, error) {
	key := fmt.Sprint(path, d.At.UnixNano(), o.Since)
	made, ok := demos.Load(key)
	if !ok {
		made, _ = demos.LoadOrStore(key, d.build(path, o))
	}
	t := made.(*tree.Tree)
	if p != nil {
		p.Disk.Store(least(t.Sizes(tree.Top).Disk))
		p.Inodes.Store(least(t.Sizes(tree.Top).Inodes))
	}
	return &scan.Result{Path: path, Tree: t}, nil
}

// build makes the demo's tree.
func (d *Demo) build(path string, o scan.Options) *tree.Tree {
	at := d.At.UnixNano()
	s := srv()
	t := tree.New(tree.Entry{Name: []byte(path), Folder: true, Disk: 4 * kb, Born: at - int64(400*24*time.Hour)}, tree.Options{Since: o.Since, Files: true})
	var fill func(id tree.ID, n node)
	fill = func(id tree.ID, n node) {
		c := t.Contents()
		for _, f := range n.folders {
			c.Add(tree.Entry{Name: []byte(f.name), Folder: true, Disk: 4 * kb, Born: at - int64(f.born), Written: at - int64(f.born)}, false)
		}
		// The files of a folder, as one of each size: what the sums show.
		for i := range n.count {
			size := n.files / int64(n.count)
			if i == 0 {
				size += n.files % int64(n.count)
			}
			c.Add(tree.Entry{Name: []byte("f"), Links: 1, Disk: size, Length: size, Born: at - int64(n.born), Written: at - int64(n.written)}, false)
		}
		first, _ := t.Fill(id, &c)
		for i, f := range n.folders {
			fill(first+tree.ID(i), f)
		}
	}
	fill(tree.Top, s)
	t.Finish(ledger.Interrupted)
	return t
}

// Disk is the demo's filesystem.
func (d *Demo) Disk(path string) (mounts.Disk, error) {
	return mounts.Disk{Path: path, Mount: "/srv", Type: "ext4", Source: "/dev/sdb1"}, nil
}

// The demo's disk is /srv itself, so more of it is used than /srv holds: the filesystem
// keeps some for itself.
const demoUsed, demoFree = 304 * gb, 18 * gb

// demoFiles are the largest files right in some folders of the demo, by path. They add up to
// what the folder has.
var demoFiles = map[string][]scan.LargestFile{
	"/srv":          {{Name: "restore-test.img", Disk: 1600 * mb}, {Name: "packages.tar.zst", Disk: 420 * mb}, {Name: "README", Disk: 8 * kb}},
	"/srv/www/logs": {{Name: "access.log", Disk: 2 * gb}, {Name: "access.log.2.gz", Disk: 410 * mb}, {Name: "error.log", Disk: 280 * mb}, {Name: "access.log.3.gz", Disk: 160 * mb}},
	"/srv/tmp":      {{Name: "export-2026-12-15.csv", Disk: 512 * mb}, {Name: "core.18233", Disk: 88 * mb}},
}

// Files lists the files of the demo that have names.
func (d *Demo) Files(_ context.Context, path string, n int) ([]scan.LargestFile, error) {
	list := slices.Clone(demoFiles[path])
	for i := range list {
		list[i].Born = d.At.Add(-90 * 24 * time.Hour)
	}
	return list[:min(n, len(list))], nil
}

// Usage fills the demo's disk by 2 MB a second of its clock.
func (d *Demo) Usage(mounts.Disk) (mounts.Usage, error) {
	grew := int64(d.ticks) * 2 * mb
	return mounts.Usage{Used: demoUsed + grew, Free: demoFree - grew, Size: demoUsed + demoFree}, nil
}

// Watch is what `duxt now` would see on the demo's disk.
func (d *Demo) Watch(_ context.Context, path string, o now.Options) (*now.Result, error) {
	java := []now.Proc{{PID: 2481, Name: "java"}}
	backup := []now.Proc{{PID: 3310, Name: "backup-agent"}}
	// The disk fills by 1 to 4 MB a second, a different rate at each look.
	d.looks++
	took := o.For
	// A look takes its length on the demo's clock, so the looks on the now
	// screen are as far apart as they say: the call to Now that dates it adds
	// the last second.
	d.ticks += int(took/time.Second) - 1
	grew := int64(took/time.Second) * []int64{2, 3, 1, 2, 4, 2}[d.looks%6] * mb
	// The upload goes on from look to look, and the backup writes a new part in each.
	d.uploaded += grew / 2
	r := &now.Result{
		Disk:   mounts.Disk{Path: path, Mount: "/srv", Type: "ext4", Source: "/dev/sdb1"},
		Took:   took,
		Before: mounts.Usage{Used: demoUsed, Free: demoFree},
		After:  mounts.Usage{Used: demoUsed + grew, Free: demoFree - grew},
		Files: []now.File{
			{Path: "/srv/git/lfs/objects/incoming.tmp", New: d.looks == 1, Grew: ledger.Exactly(grew / 2), Disk: d.uploaded, By: []now.Proc{{PID: 907, Name: "git-lfs"}}},
			{Path: "/srv/www/logs/access.log", Grew: ledger.Exactly(grew / 4), Disk: 2 * gb, By: java},
			{Path: "/srv/www/logs/access.log.1", Deleted: true, Grew: ledger.Exactly(grew / 8), Disk: 900 * mb, By: java},
			{Path: fmt.Sprintf("/srv/backup/daily/2026-12-15/db/part-%04d", d.looks), New: true, Grew: ledger.Exactly(grew / 8), Disk: grew / 8, By: backup},
		},
		Held: []now.File{{Path: "/srv/www/logs/access.log.1", Deleted: true, Disk: 900 * mb, By: java}},
	}
	return r, nil
}

// Now is the demo's clock, a second later at each call.
func (d *Demo) Now() time.Time {
	d.ticks++
	return d.At.Add(time.Duration(d.ticks) * time.Second)
}

// least is the lowest value of a size.
func least(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}
