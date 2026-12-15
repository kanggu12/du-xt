// Package mounts tells which filesystem holds a folder and how full it is.
package mounts

// Disk is one filesystem.
type Disk struct {
	// Path is the folder it was found from.
	Path string
	// Dev is its device number, as stat gives it for every file on it.
	Dev uint64
	// Mount is where it is mounted, and Source and Type are what the mount
	// table says of it. They are empty when the table cannot be read.
	Mount, Source, Type string
	// Overlays are the overlay filesystems that keep their changes on this
	// one, as containers do. Their files take its space.
	Overlays []Overlay
}

// Overlay is an overlay filesystem whose changes are on another one.
type Overlay struct {
	// Dev is its device number.
	Dev uint64
	// Merged is where it is mounted, and Upper the folder that holds what was
	// written to it. A file written in Merged is the same file in Upper.
	Merged, Upper string
}

// Holds reports whether a file on device dev takes this filesystem's space.
func (d Disk) Holds(dev uint64) bool {
	_, ok := d.Overlay(dev)
	return dev == d.Dev || ok
}

// Overlay is the overlay filesystem with device dev, if its changes are on this
// one.
func (d Disk) Overlay(dev uint64) (Overlay, bool) {
	for _, o := range d.Overlays {
		if o.Dev == dev {
			return o, true
		}
	}
	return Overlay{}, false
}

// Usage is how full a filesystem is.
type Usage struct {
	// Used is the space in use, and Free what is left for an ordinary user.
	Used, Free int64
	// Size is the filesystem's size, as df has it. The space kept for root
	// is in it, and in neither Used nor Free.
	Size int64
}
