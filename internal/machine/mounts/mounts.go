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
	// Overlays are the devices of overlay filesystems that keep their changes
	// on this one, as containers do. Their files take its space.
	Overlays []uint64
}

// Holds reports whether a file on device dev takes this filesystem's space.
func (d Disk) Holds(dev uint64) bool {
	if dev == d.Dev {
		return true
	}
	for _, o := range d.Overlays {
		if dev == o {
			return true
		}
	}
	return false
}

// Usage is how full a filesystem is.
type Usage struct {
	// Used is the space in use, and Free what is left for an ordinary user.
	Used, Free int64
}
