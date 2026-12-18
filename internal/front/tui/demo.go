package tui

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	pathpkg "path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// Demo is a made-up server's /srv, for trying the screen, the README's pictures and the
// tests: a backup that came in the night, a git server that writes its packs, and a disk
// filling at 2 MB a second. For a frame its clock moves a second at each reading of the
// time, and the length of a look at each look; one to try goes with this computer's.
type Demo struct {
	// mu keeps the calls of the screen apart: they come from more than one goroutine.
	mu sync.Mutex
	// At is when the demo stands, and ticks how many seconds have gone.
	At    time.Time
	ticks int
	// live is a demo to try, whose clock goes on from start as this computer's does: a look
	// of the now screen takes as long as it says.
	live  bool
	start time.Time
	// looks counts the looks of the now screen, and uploaded is how large the upload that
	// they see has become.
	looks    int
	uploaded int64
	// gone are the paths that were deleted from it. Nothing of this computer ever is.
	gone []string
	// freed is the space that came back with them.
	freed int64
}

// NewDemo returns the demo at a fixed time.
func NewDemo() *Demo { return &Demo{At: time.Date(2026, 12, 15, 15, 2, 0, 0, time.Local)} }

// NewLiveDemo returns the demo to try, which starts at the same moment and goes on with
// this computer's clock.
func NewLiveDemo() *Demo {
	d := NewDemo()
	d.live, d.start = true, time.Now()
	return d
}

// elapsed is how long the demo has run on its clock.
func (d *Demo) elapsed() time.Duration {
	if d.live {
		return time.Since(d.start)
	}
	return time.Duration(d.ticks) * time.Second
}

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
func (d *Demo) Scan(ctx context.Context, path string, o scan.Options, p *scan.Progress) (*scan.Result, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scan(ctx, path, o, p)
}

// scan is Scan, with mu held.
func (d *Demo) scan(_ context.Context, path string, o scan.Options, p *scan.Progress) (*scan.Result, error) {
	key := fmt.Sprint(path, d.At.UnixNano(), o.Since, d.gone)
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
	s := without(srv(), path, d.gone)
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

// without is a folder of the demo after some paths were deleted.
func without(n node, at string, gone []string) node {
	for _, f := range demoFiles[at] {
		if slices.Contains(gone, at+"/"+f.Name) {
			n.files, n.count = n.files-f.Disk, n.count-1
		}
	}
	folders := n.folders
	n.folders = nil
	for _, f := range folders {
		if in := at + "/" + f.name; !slices.Contains(gone, in) {
			n.folders = append(n.folders, without(f, in, gone))
		}
	}
	return n
}

// Look is what `duxt delete` would say of some paths of the demo.
func (d *Demo) Look(ctx context.Context, _ string, paths []string, p *scan.Progress) (*remove.Plan, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	r, err := d.scan(ctx, "/srv", scan.Options{}, p)
	if err != nil {
		return nil, err
	}
	at := d.At.Add(d.elapsed())
	var items []*remove.Item
	for _, path := range paths {
		it := &remove.Item{Given: path, Path: path, Kind: remove.File, Err: fs.ErrNotExist}
		n, found := srv(), true
		id := tree.Top
		for _, name := range strings.Split(strings.TrimPrefix(path, "/srv/"), "/") {
			i := slices.IndexFunc(n.folders, func(f node) bool { return f.name == name })
			if found = i >= 0; !found {
				break
			}
			n = n.folders[i]
			first, count := r.Tree.Children(id)
			for j := range count {
				if string(r.Tree.Name(first+tree.ID(j))) == name {
					id = first + tree.ID(j)
				}
			}
		}
		if found {
			it.Kind, it.Err, it.Sizes, it.Written = remove.Folder, nil, r.Tree.Sizes(id), at.Add(-n.latest())
		}
		dir, name := pathpkg.Split(path)
		for _, f := range demoFiles[strings.TrimSuffix(dir, "/")] {
			if f.Name == name {
				it.Err, it.Written = nil, at.Add(-30*24*time.Hour)
				it.Sizes = tree.Sizes{Disk: ledger.Exactly(f.Disk), Apparent: ledger.Exactly(f.Disk), Freed: ledger.Exactly(f.Disk), Inodes: ledger.Exactly(1)}
			}
		}
		// The programs that write to a file in it, which keeps its space until they close it.
		for _, h := range d.held(path) {
			it.Programs = append(it.Programs, h.By...)
		}
		// Its files are linked into the containers.
		if path == "/srv/docker/overlay2" || path == "/srv/docker" {
			it.Err, it.Where = files.ErrMounted, "/srv/docker/overlay2/8f1c/merged"
		}
		items = append(items, it)
	}
	disk, _ := d.Disk("/srv")
	return remove.MadeUp(items, disk, d.usage(), at), nil
}

// latest is how long ago the last of its files was written.
func (n node) latest() time.Duration {
	last := n.written
	for _, f := range n.folders {
		last = min(last, f.latest())
	}
	return last
}

// demoLog and demoUpload are the files that programs of the demo keep open and write to. The
// upload is not in the measured folders: it began with the first look of the now screen.
const demoLog, demoUpload = "/srv/www/logs/access.log", "/srv/git/lfs/objects/incoming.tmp"

// demoOpen are the programs that have them.
var demoOpen = []struct {
	path string
	by   remove.Program
}{
	{path: demoLog, by: remove.Program{PID: 2481, Name: "java", Files: 1}},
	{path: demoUpload, by: remove.Program{PID: 907, Name: "git-lfs", Files: 1}},
}

// removed says whether a path of the demo, or a folder it is in, was deleted. With mu held.
func (d *Demo) removed(path string) bool {
	return slices.ContainsFunc(d.gone, func(g string) bool { return path == g || strings.HasPrefix(path, g+"/") })
}

// held are the open files in a path that were not deleted yet, with their space and the
// program that has each. With mu held.
func (d *Demo) held(path string) []remove.Held {
	var list []remove.Held
	for _, o := range demoOpen {
		disk := int64(2 * gb)
		if o.path == demoUpload {
			disk = d.uploaded
		}
		if disk > 0 && !d.removed(o.path) && (o.path == path || strings.HasPrefix(o.path, path+"/")) {
			list = append(list, remove.Held{Path: o.path, Disk: disk, By: []remove.Program{o.by}})
		}
	}
	return list
}

// Delete takes what a plan has out of the demo. It touches no file.
func (d *Demo) Delete(_ context.Context, plan *remove.Plan, p *remove.Progress) *remove.Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := &remove.Result{Took: 1900 * time.Millisecond}
	// What a program writes to keeps its space until that closes it. The upload was never
	// in what was measured, so none of it was counted as freed.
	var kept int64
	for _, it := range plan.Going() {
		for _, h := range d.held(it.Path) {
			r.Held = append(r.Held, h)
			if h.Path != demoUpload {
				kept += h.Disk
			}
		}
		d.gone = append(d.gone, it.Path)
		r.Gone = append(r.Gone, it)
		r.Items += least(it.Sizes.Inodes)
		r.Disk += least(it.Sizes.Disk)
	}
	p.Items.Store(r.Items)
	p.Disk.Store(r.Disk)
	for _, disk := range plan.Disks {
		disk.After = disk.Before
		disk.After.Free += least(plan.Freed()) - kept
		d.freed += disk.After.Free - disk.Before.Free
	}
	return r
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
	d.mu.Lock()
	defer d.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(demoFiles[path]), func(f scan.LargestFile) bool { return slices.Contains(d.gone, path+"/"+f.Name) })
	at := d.At.Add(d.elapsed())
	for i := range list {
		list[i].Born = d.At.Add(-90 * 24 * time.Hour)
		list[i].Written, list[i].Length, list[i].Links = list[i].Born, list[i].Disk, 1
		// The logs are written to: java's all the time, the errors now and then.
		switch path + "/" + list[i].Name {
		case demoLog:
			list[i].Written = at
		case "/srv/www/logs/error.log":
			list[i].Written = at.Add(-3 * time.Hour)
		}
	}
	return list[:min(n, len(list))], nil
}

// Usage fills the demo's disk by 2 MB a second of its clock.
func (d *Demo) Usage(mounts.Disk) (mounts.Usage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.usage(), nil
}

// usage is Usage, with mu held. The disk fills evenly with the clock, so the rate in the
// header stays at 2 MB a second, until 1 GB is left: a demo left open is never past full.
func (d *Demo) usage() mounts.Usage {
	grew := int64(min(d.elapsed().Seconds()*2*float64(mb), float64(demoFree-gb))) - d.freed
	return mounts.Usage{Used: demoUsed + grew, Free: demoFree - grew, Size: demoUsed + demoFree}
}

// Watch is what `duxt now` would see on the demo's disk.
func (d *Demo) Watch(ctx context.Context, path string, o now.Options) (*now.Result, error) {
	java := []now.Proc{{PID: 2481, Name: "java"}}
	backup := []now.Proc{{PID: 3310, Name: "backup-agent"}}
	took := o.For
	// One to try waits as long as a look does, and the screen can leave in the meantime.
	if d.live {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(took):
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// The disk fills by 1 to 4 MB a second, a different rate at each look.
	d.looks++
	// A look takes its length on the demo's clock, so the looks on the now
	// screen are as far apart as they say: the call to Now that dates it adds
	// the last second.
	if !d.live {
		d.ticks += int(took/time.Second) - 1
	}
	grew := int64(took/time.Second) * []int64{2, 3, 1, 2, 4, 2}[d.looks%6] * mb
	// The upload goes on from look to look, and the backup writes a new part in each. No new
	// file can be made in a deleted folder: an upload that had not begun does not begin there.
	started := d.uploaded > 0
	uploads := started || !d.removed(demoUpload)
	if uploads {
		d.uploaded += grew / 2
	}
	// A frame stands at the disk as it was; the one to try at the disk as it is.
	before := mounts.Usage{Used: demoUsed, Free: demoFree}
	if d.live {
		before = d.usage()
	}
	r := &now.Result{
		Disk: mounts.Disk{Path: path, Mount: "/srv", Type: "ext4", Source: "/dev/sdb1"},
		Took: took,
		Held: []now.File{{Path: "/srv/www/logs/access.log.1", Deleted: true, Disk: 900 * mb, By: java}},
	}
	// A file deleted from the screen is written to still, as deleted: its program has it open.
	open := []now.File{{Path: demoLog, Grew: ledger.Exactly(grew / 4), Disk: 2 * gb, By: java}}
	if uploads {
		open = slices.Insert(open, 0, now.File{Path: demoUpload, New: !started, Grew: ledger.Exactly(grew / 2), Disk: d.uploaded, By: []now.Proc{{PID: 907, Name: "git-lfs"}}})
	}
	for _, f := range open {
		if f.Deleted = d.removed(f.Path); f.Deleted {
			r.Held = append(r.Held, now.File{Path: f.Path, Deleted: true, Disk: f.Disk, By: f.By})
		}
		r.Files = append(r.Files, f)
	}
	r.Files = append(r.Files, now.File{Path: "/srv/www/logs/access.log.1", Deleted: true, Grew: ledger.Exactly(grew / 8), Disk: 900 * mb, By: java})
	// Nor can the backup write its next part in one.
	if part := fmt.Sprintf("/srv/backup/daily/2026-12-15/db/part-%04d", d.looks); !d.removed(part) {
		r.Files = append(r.Files, now.File{Path: part, New: true, Grew: ledger.Exactly(grew / 8), Disk: grew / 8, By: backup})
	}
	// The disk grew by what the files did.
	var all int64
	for _, f := range r.Files {
		all += least(f.Grew)
	}
	r.Before, r.After = before, mounts.Usage{Used: before.Used + all, Free: before.Free - all}
	// The largest first, as duxt now lists them.
	slices.SortStableFunc(r.Held, func(a, b now.File) int { return cmp.Compare(b.Disk, a.Disk) })
	return r, nil
}

// Now is the demo's clock: for a frame a second later at each call, and for one to try as
// much later as this computer's.
func (d *Demo) Now() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.live {
		return d.At.Add(time.Since(d.start))
	}
	d.ticks++
	return d.At.Add(time.Duration(d.ticks) * time.Second)
}

// least is the lowest value of a size.
func least(b ledger.Bytes) int64 {
	n, _ := b.Min()
	return n
}
