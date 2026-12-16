package scan

import (
	"bytes"
	"cmp"
	"context"
	pathpkg "path"
	"slices"
	"time"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// LargestFile is one of the files that Largest finds.
type LargestFile struct {
	Name string
	Disk int64
	// Length is how long it is, and Links how many names it has.
	Length int64
	Links  uint64
	// Born is when it was made, and Written when it was last written to, or the zero time
	// where that is not recorded.
	Born, Written time.Time
}

// Largest are the n files right in a folder that take the most space, the largest first.
// Nothing further down is read. A scan adds these files up, and this says which they are.
func Largest(ctx context.Context, path string, n int, o Options) ([]LargestFile, error) {
	o.Times = true
	if o.Options.Readers = o.Readers; o.Readers <= 0 {
		o.Options.Readers = DefaultReaders()
	}
	top, err := files.Open(path, o.Options)
	if err != nil {
		return nil, err
	}
	defer top.Close()
	if top.Refused != nil {
		return nil, top.Refused
	}
	defer context.AfterFunc(ctx, top.Stop)()
	var list []tree.Entry
	order := func(a, b tree.Entry) int {
		return cmp.Or(cmp.Compare(b.Disk, a.Disk), bytes.Compare(a.Name, b.Name))
	}
	r := top.Reader()
	defer r.Close()
	dir := pathpkg.Clean(path) + "/"
	skip := func(name []byte) bool { return o.Exclude.Match(dir, name) }
	here, err := r.Read(files.Place{}, skip, func(e tree.Entry, err error) bool {
		if err != nil || e.Folder || len(list) == n && order(e, list[n-1]) >= 0 {
			return ctx.Err() == nil
		}
		// The name is good only until the next one is read.
		e.Name = bytes.Clone(e.Name)
		at, _ := slices.BinarySearchFunc(list, e, order)
		if list = slices.Insert(list, at, e); len(list) > n {
			list = list[:n]
		}
		return ctx.Err() == nil
	})
	here.Keep(0)
	if err == nil {
		err = ctx.Err()
	}
	found := make([]LargestFile, len(list))
	for i, e := range list {
		found[i] = LargestFile{Name: string(e.Name), Disk: max(e.Disk, 0), Length: max(e.Length, 0), Links: e.Links}
		if e.Born != 0 {
			found[i].Born = time.Unix(0, e.Born)
		}
		if e.Written != 0 {
			found[i].Written = time.Unix(0, e.Written)
		}
	}
	return found, err
}
