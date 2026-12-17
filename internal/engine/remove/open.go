package remove

import (
	"cmp"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
	"github.com/kanggu12/du-xt/internal/machine/procs"
)

// Program has files open.
type Program struct {
	// PID is 0 for a disk such as loop0, whose content is a file. The kernel holds it.
	PID int
	// Name is empty when it ended before it was looked up.
	Name string
	// Files is how many it has open, or runs from.
	Files int
}

// Held is a deleted file that programs hold open.
type Held struct {
	Path string
	Disk int64
	By   []Program
}

// openFile says which file it is. Its inode number is given to another file soon after it is
// deleted, so when it was made is a part of it.
type openFile struct {
	tree.File
	born int64
}

// opens lists the files that programs have open in what goes.
func (p *Plan) opens(each func(it *Item, path string, o procs.Open)) (unseen int) {
	going := map[string]bool{}
	items := map[string]*Item{}
	for _, it := range p.Items {
		// After the deletion as well as before.
		if it.Goes() {
			going[it.Path], items[it.Path] = true, it
		}
	}
	if len(going) == 0 {
		return 0
	}
	programs := procs.NewScanner(func(m mounts.Mount) bool {
		return slices.ContainsFunc(p.Disks, func(d *Disk) bool { return d.Holds(m) })
	})
	list, unseen, err := programs.Scan()
	if err != nil {
		return 0
	}
	// One that a program has open and in its memory is one file.
	type use struct {
		pid  int
		file openFile
	}
	told := map[use]bool{}
	// This program holds each file that it is to delete, only for that.
	me, held := os.Getpid(), map[tree.File]bool{}
	for _, it := range items {
		if it.target != nil && !it.target.Entry.Folder {
			held[it.target.Entry.File()] = true
		}
	}
	for _, o := range append(list, programs.Mapped()...) {
		u := use{o.PID, openFile{tree.File{Dev: o.Dev, Ino: o.Ino}, o.Born}}
		if told[u] || o.PID == me && held[u.file.File] {
			continue
		}
		told[u] = true
		for _, path := range p.places(o) {
			if in := within(path, going); in != "" {
				each(items[in], path, o)
				break
			}
		}
	}
	return unseen
}

// places are where this program sees a file that another one has open. One with a root or
// mounts of its own calls it something else.
func (p *Plan) places(o procs.Open) (paths []string) {
	if o.Path == "" {
		return nil
	}
	if !o.Apart {
		paths = append(paths, o.Path)
	}
	for _, d := range p.Disks {
		if here, ok := d.Here(o.Mount, o.Path); ok {
			paths = append(paths, here)
		}
		// A container writes into a folder of the disk.
		if over, ok := d.Overlay(o.Mount); ok {
			if o.Contained {
				paths = append(paths, over.Upper+o.Path)
			} else if rest, ok := strings.CutPrefix(o.Path, over.Merged+"/"); ok {
				paths = append(paths, over.Upper+"/"+rest)
			}
		}
	}
	return paths
}

// loops are the disks whose content is a file, others the programs with mounts of their own,
// and mounted the table of this one's. Tests change them.
var loops, others, mounted = procs.Loops, procs.Others, mounts.Whole

// programs finds who has files open in what goes.
func (p *Plan) programs() {
	p.gone = map[openFile]bool{}
	type user struct {
		it  *Item
		pid int
	}
	count := map[user]int{}
	p.Unseen = p.opens(func(it *Item, _ string, o procs.Open) {
		// One that was deleted before goes with nothing here.
		if o.Links == 0 {
			p.gone[openFile{tree.File{Dev: o.Dev, Ino: o.Ino}, o.Born}] = true
			return
		}
		count[user{it, o.PID}]++
	})
	for u, n := range count {
		u.it.Programs = append(u.it.Programs, Program{u.pid, procs.Name(u.pid), n})
	}
	for name, path := range loops() {
		for _, it := range p.Items {
			if it.Goes() && within(path, map[string]bool{it.Path: true}) != "" {
				it.Programs = append(it.Programs, Program{Name: name, Files: 1})
			}
		}
	}
	for _, it := range p.Items {
		sortPrograms(it.Programs)
	}
}

// sortPrograms puts those with the most files first.
func sortPrograms(list []Program) {
	slices.SortFunc(list, func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.Files, a.Files), cmp.Compare(a.PID, b.PID), cmp.Compare(a.Name, b.Name))
	})
}

// held finds the files that this deletion deleted and that are still open.
func (p *Plan) held() []Held {
	found := map[openFile]*Held{}
	p.opens(func(_ *Item, path string, o procs.Open) {
		f := openFile{tree.File{Dev: o.Dev, Ino: o.Ino}, o.Born}
		if o.Links > 0 || p.gone[f] {
			return
		}
		h := found[f]
		if h == nil {
			h = &Held{Path: path, Disk: o.Disk}
			found[f] = h
		}
		h.By = append(h.By, Program{o.PID, procs.Name(o.PID), 1})
	})
	list := make([]Held, 0, len(found))
	for h := range maps.Values(found) {
		sortPrograms(h.By)
		list = append(list, *h)
	}
	slices.SortFunc(list, func(a, b Held) int { return cmp.Or(cmp.Compare(b.Disk, a.Disk), cmp.Compare(a.Path, b.Path)) })
	return list
}
