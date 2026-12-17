// Package mounts tells which filesystem holds a folder and how full it is.
package mounts

import "strings"

// Mount is one line of a mount table: a folder of a filesystem, at a place in the tree
// of files that a program sees.
type Mount struct {
	// ID is the mount's number, which every open file has as well, and Parent that of the
	// mount it is on.
	ID, Parent int
	// FS is the number of the filesystem. stat gives it for the files as well on
	// most. On Btrfs each subvolume has another number there, and this one is the
	// same for all of them.
	FS uint64
	// Root is the folder of the filesystem that is mounted, and Point where.
	Root, Point string
	// Source and Type are what the table says of the filesystem.
	Source, Type string
	options      string
}

// Inside is the path of a file from the top of its filesystem, for a path below Point.
func (m Mount) Inside(path string) string { return join(m.Root, below(path, m.Point)) }

// Outside is where the mount shows a file, from its path in the filesystem. ok is false
// when the file is not in the folder that is mounted.
func (m Mount) Outside(inside string) (path string, ok bool) {
	if !within(inside, m.Root) {
		return "", false
	}
	return join(m.Point, below(inside, m.Root)), true
}

// Holds reports whether a path is at the mount's point or below it.
func (m Mount) Holds(path string) bool { return within(path, m.Point) }

// option is the value of one of the filesystem's options.
func (m Mount) option(name string) (string, bool) {
	for o := range strings.SplitSeq(m.options, ",") {
		if v, ok := strings.CutPrefix(o, name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// within reports whether path is point or below it.
func within(path, point string) bool {
	return point == "/" || path == point || strings.HasPrefix(path, point+"/")
}

// Below are the places in a folder where something is mounted. path is from the root and
// without links, as the table has them.
func Below(table []Mount, path string) (points []string) {
	for _, m := range table {
		if m.Point != path && within(m.Point, path) {
			points = append(points, m.Point)
		}
	}
	return points
}

// Shown are the places that show a folder, or one in it, once more: it is the source of a bind
// mount. path is on the mount with the number id, and from the root without links.
func Shown(table []Mount, id int, path string) (points []string) {
	place, ok := PlaceOf(table, id, path)
	if !ok {
		return nil
	}
	for _, m := range table {
		if m.ID != id && place.ShownBy(m) {
			points = append(points, m.Point)
		}
	}
	return points
}

// Place is where a file or a folder is, whatever mount it is seen through: two paths can lead
// to one.
type Place struct {
	// FS is the number of the filesystem in the table of mounts, and Inside the path from its
	// top.
	FS     uint64
	Inside string
}

// PlaceOf is the place of a path on the mount with the number id. ok is false when the table
// does not have the mount.
func PlaceOf(table []Mount, id int, path string) (p Place, ok bool) {
	for _, m := range table {
		if m.ID == id {
			return Place{m.FS, m.Inside(path)}, true
		}
	}
	return Place{}, false
}

// ShownBy reports whether a mount shows the folder, or one in it.
func (p Place) ShownBy(m Mount) bool { return m.FS == p.FS && within(m.Root, p.Inside) && !m.gone() }

// Holds reports whether a place is this one, or in it.
func (p Place) Holds(q Place) bool { return q.FS == p.FS && within(q.Inside, p.Inside) }

// On is the place of the folder that a mount is on, from the table that has it. Another
// program's table writes its points from its own root, and the place is the same for all. ok
// is false for the first mount, or one on a mount that the table does not have.
func On(table []Mount, m Mount) (p Place, ok bool) {
	for _, under := range table {
		// The first mount is on itself, or on one of another table.
		if under.ID == m.Parent && under.ID != m.ID {
			return Place{under.FS, under.Inside(m.Point)}, true
		}
	}
	return Place{}, false
}

// gone reports whether what the mount shows was deleted, as the kernel writes behind its path.
// Something else can have the name by now, and the mount does not show that.
func (m Mount) gone() bool {
	// Only for kinds that change on this machine alone: elsewhere the kernel can write it of a
	// folder that it has to look up again.
	switch m.Type {
	case "bcachefs", "btrfs", "ext2", "ext3", "ext4", "f2fs", "overlay", "tmpfs", "xfs":
		return strings.HasSuffix(m.Root, "//deleted")
	}
	return false
}

// below is the rest of a path that is within point, without a slash in front.
func below(path, point string) string {
	return strings.TrimPrefix(strings.TrimPrefix(path, strings.TrimSuffix(point, "/")), "/")
}

// join puts the rest of a path behind a folder.
func join(dir, rest string) string {
	if rest == "" {
		return dir
	}
	return strings.TrimSuffix(dir, "/") + "/" + rest
}

// Disk is one filesystem.
type Disk struct {
	// Path is the folder it was found from.
	Path string
	// FS is its number in the mount table.
	FS uint64
	// Mount is where it is mounted, and Source and Type are what the mount
	// table says of it. They are empty when the table cannot be read.
	Mount, Source, Type string
	// Whole is the place that shows the most of it: Mount, unless that shows only a
	// folder of it and another place the folder above. What happens outside of a
	// mount has no path there.
	Whole string
	// Mounts are all the places where this program sees a folder of it.
	Mounts []Mount
	// Overlays are the overlay filesystems that keep their changes on this
	// one, as containers do. Their files take its space.
	Overlays []Overlay
}

// Overlay is an overlay filesystem whose changes are on another one.
type Overlay struct {
	// FS is its number in the mount table.
	FS uint64
	// Merged is where it is mounted, and Upper the folder that holds what was
	// written to it. A file written in Merged is the same file in Upper.
	Merged, Upper string
}

// Holds reports whether the files on a mount, of any program, take this filesystem's
// space.
func (d Disk) Holds(m Mount) bool {
	_, ok := d.Overlay(m)
	return m.FS == d.FS || ok
}

// Overlay is the overlay filesystem of a mount, if its changes are on this one.
func (d Disk) Overlay(m Mount) (Overlay, bool) {
	for _, o := range d.Overlays {
		if o.FS == m.FS {
			return o, true
		}
	}
	return Overlay{}, false
}

// Here is the path by which this program sees a file that another one sees at path, on
// a mount of its own. ok is false when no folder that is mounted here has it.
func (d Disk) Here(m Mount, path string) (here string, ok bool) {
	if m.FS != d.FS {
		return "", false
	}
	inside := m.Inside(path)
	for _, own := range d.Mounts {
		if here, ok := own.Outside(inside); ok {
			return here, true
		}
	}
	return "", false
}

// Shares reports whether files of this kind of filesystem can have space in common, as a copy
// made with cp --reflink or a snapshot does, or be in a layer below that stays, as with
// overlay. Deleting one gives back less than its size then, and nothing tells how much.
func (d Disk) Shares() bool {
	switch d.Type {
	case "bcachefs", "btrfs", "fuse.fuse-overlayfs", "ocfs2", "overlay", "xfs", "zfs":
		return true
	}
	return false
}

// Usage is how full a filesystem is.
type Usage struct {
	// Used is the space in use, and Free what is left for an ordinary user.
	Used, Free int64
	// Size is the filesystem's size, as df has it. The space kept for root
	// is in it, and in neither Used nor Free.
	Size int64
}
