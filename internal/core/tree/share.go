package tree

import (
	"cmp"
	"encoding/binary"
	"hash/fnv"
	"slices"
)

// link is one name of a file that has others.
type link struct {
	File
	disk, length int64
	// links is how many names the file has anywhere.
	links uint64
	node  ID
	ages  age
	// owner is the file's user or group, when the tree adds them up.
	owner uint32
	// name tells the names apart with Options.Twice, and is 0 without.
	name uint64
	// holed is set when its holes are counted, as Contents.holed says.
	holed bool
}

// shared collects the files with several names. A backup can hold each file under
// dozens of them, so a name takes 8 bytes and the rest is kept once for the file.
type shared struct {
	at    map[File]uint32
	files []sharedFile
	names []sharedName
	// keys and known are only there with Options.Twice: what tells each of names
	// from the others, and those that were added.
	keys  []uint64
	known map[uint64]bool
}

// sharedFile is one file. Its names are a list through shared.names, from last
// backwards.
type sharedFile struct {
	File
	disk, length int64
	links        uint64
	last         uint32
	ages         age
	owner        uint32
	// again is set when one of its names was found twice.
	again bool
	// holed is set when its holes are counted: when they are for every name.
	holed bool
}

// sharedName is a folder that holds a name of a file. before is the place of the
// file's name that was found before it, counted from 1, or 0 for none.
type sharedName struct {
	node   ID
	before uint32
}

// add records one name.
func (s *shared) add(l link) {
	i, known := s.at[l.File]
	if !known {
		if s.at == nil {
			s.at = map[File]uint32{}
		}
		i = uint32(len(s.files))
		s.at[l.File] = i
		s.files = append(s.files, sharedFile{File: l.File, owner: l.owner, holed: true})
	}
	f := &s.files[i]
	// The names are measured at different moments, and the file can have changed
	// in between.
	f.disk, f.length, f.links = max(f.disk, l.disk), max(f.length, l.length), max(f.links, l.links)
	f.ages = f.ages.newer(l.ages)
	f.holed = f.holed && l.holed
	if l.name != 0 {
		if s.known == nil {
			s.known = map[uint64]bool{}
		}
		f.again = f.again || s.known[l.name]
		s.known[l.name] = true
		s.keys = append(s.keys, l.name)
	}
	s.names = append(s.names, sharedName{l.node, f.last})
	f.last = uint32(len(s.names))
}

// share counts the files that have several names. In every folder such a file
// counts once, however many of its names are below it, and it is freed with the
// folder only when all of its names are.
//
// For this, the file's size is added at each folder that holds a name. Where the
// ways up from two of them meet, it would count twice from there on, so it is
// taken away once. The result does not depend on the order the names were found
// in.
func (t *Tree) share() {
	var c climber
	var names []ID
	for _, f := range t.shared.files {
		names = names[:0]
		for at := f.last; at > 0; at = t.shared.names[at-1].before {
			names = append(names, t.shared.names[at-1].node)
		}
		// The deepest place first, as climber needs them.
		slices.SortFunc(names, func(a, b ID) int { return cmp.Compare(b, a) })
		t.place(c.spots(t, names), f)
		// The file is one, whatever the number of its names.
		if t.owners != NoOwners {
			sum := t.owned[f.owner]
			sum.add(amount{disk: f.disk, apparent: f.length, inodes: 1}, 0)
			t.owned[f.owner] = sum
		}
		if t.keepLinked {
			n := len(names)
			// One that two mounts show is there twice.
			if f.again {
				n = t.namesIn(Top, f)
			}
			t.linked = append(t.linked, Linked{f.File, f.disk, f.length, uint64(n), f.links})
		}
	}
	// The sums hold everything now.
	t.shared = shared{}
}

// place adds one file at the spots where its names meet.
func (t *Tree) place(spots []spot, f sharedFile) {
	for i, s := range spots {
		add := amount{disk: f.disk, apparent: f.length, inodes: 1}
		names := s.names
		// Names that two mounts show are in there twice, so it is this many at most. To
		// tell them apart takes a look at each, which is for where it matters only.
		if f.again && uint64(names) >= f.links {
			names = t.namesIn(s.node, f)
		}
		if uint64(names) >= f.links {
			add.freed = f.disk
		}
		t.put(s.node, add)
		t.addHoles(s.node, f.hole())
		t.age(s.node, f.ages)
		// The next spot up adds the file itself, so it must not arrive there
		// from here.
		if s.up >= 0 {
			t.put(spots[s.up].node, amount{-add.disk, -add.apparent, -add.freed, -add.inodes})
			t.addHoles(spots[s.up].node, -f.hole())
			t.age(spots[s.up].node, f.ages.negated())
		}
		if t.files {
			t.meetAt(spots, i, f, add.freed)
		}
	}
}

// namesIn counts the names of a file in a folder and below, each once however many places
// show it.
func (t *Tree) namesIn(id ID, f sharedFile) int {
	in := map[uint64]bool{}
	for at := f.last; at > 0; at = t.shared.names[at-1].before {
		// A folder has a higher ID than the one it is in.
		node := t.shared.names[at-1].node
		for node > id {
			node = t.at(node).parent
		}
		if node == id {
			in[t.shared.keys[at-1]] = true
		}
	}
	return len(in)
}

// nameKey tells a name from all others: the folder that it is in, and the name.
func nameKey(dir File, name []byte) uint64 {
	h := fnv.New64a()
	var b [16]byte
	binary.LittleEndian.PutUint64(b[:], dir.Dev)
	binary.LittleEndian.PutUint64(b[8:], dir.Ino)
	h.Write(b[:])
	h.Write(name)
	// 0 is for no key.
	return max(h.Sum64(), 1)
}

// meet is what Files adds back at one folder, beyond what its sum less its
// subfolders' sums says: the files with several links that meet there.
type meet struct {
	sum amount
	// holes are the holes of the files of sum, with Options.Holes.
	holes int64
	// over is set for ages that did not fit.
	over uint8
	// ages are in the layout of a node's ages.
	ages []int64
}

// hole is what of the file's length has no space on the disk, where that is counted.
func (f sharedFile) hole() int64 {
	if !f.holed {
		return 0
	}
	return hole(f.disk, f.length)
}

// meetAt records what one spot of a file means for Files. Each subfolder a
// way comes up from counts the file, and the folder counts it once, so the
// folder's sum less the subfolders' is short by the file for each way but
// one. At a spot with a name of the file right in it, the file is one of its
// own files, and one way more is added back.
//
// freed is the space that the file gives back with the folder of the spot. It gives
// that back with the folder's own files only when all of its names are among them.
func (t *Tree) meetAt(spots []spot, i int, f sharedFile, freed int64) {
	s := spots[i]
	if freed > 0 && (!s.here || slices.ContainsFunc(spots, func(below spot) bool { return below.up == i })) {
		t.meetAdd(s.node, amount{freed: -freed}, 0, age{})
	}
	// What the file is in a sum.
	one, holes := amount{disk: f.disk, apparent: f.length, inodes: 1}, f.hole()
	if s.up >= 0 {
		// The way from this spot is one that arrives at the spot above.
		t.meetAdd(spots[s.up].node, one, holes, f.ages)
	}
	if !s.here {
		// No name here: every way up is a subfolder's, so one is taken back.
		t.meetAdd(s.node, amount{-one.disk, -one.apparent, 0, -one.inodes}, -holes, f.ages.negated())
	}
}

// meetAdd adds one file's size, holes and ages to what Files adds back at a folder.
func (t *Tree) meetAdd(id ID, a amount, holes int64, ages age) {
	if t.meets == nil {
		t.meets = map[ID]*meet{}
	}
	m := t.meets[id]
	if m == nil {
		m = &meet{ages: make([]int64, t.ages.width)}
		t.meets[id] = m
	}
	// Going past the end of a number evens out, as in the sums of the folders.
	m.sum.disk += a.disk
	m.sum.apparent += a.apparent
	m.sum.freed += a.freed
	m.sum.inodes += a.inodes
	m.holes += holes
	// A file older than every moment adds to no age.
	if ages.touched != 0 && !addAge(m.ages, ages, len(t.since)) {
		m.over |= overAges
	}
}

// spot is a folder that holds names of a file directly, or in which the ways up
// from two such folders meet.
type spot struct {
	node ID
	// names is how many of the file's names are in this folder and below.
	names int
	// up is the next spot above, or -1 for the highest.
	up int
	// here is set when a name of the file is right in the folder, and not
	// only below it.
	here bool
}

// climber finds the spots. It remembers the last answer, because files are often
// linked together: in a backup with one folder per day, all files of a folder
// have their names in the same places.
type climber struct {
	last  []ID
	found []spot
	// heap is the spots still climbing, the one at the highest ID first.
	heap []climbing
}

// climbing is a spot on its way up: it is at node now.
type climbing struct {
	node ID
	spot int
}

// spots returns where the names of one file meet. names are the folders that hold
// them, the highest ID first.
func (c *climber) spots(t *Tree, names []ID) []spot {
	if slices.Equal(c.last, names) {
		return c.found
	}
	c.last = append(c.last[:0], names...)
	c.found, c.heap = c.found[:0], c.heap[:0]
	for _, id := range names {
		// Several names in one folder are one spot.
		if i := len(c.found) - 1; i >= 0 && c.found[i].node == id {
			c.found[i].names++
			continue
		}
		c.found = append(c.found, spot{node: id, names: 1, up: -1, here: true})
		// Sorted from the highest, which is already the order of a heap.
		c.heap = append(c.heap, climbing{id, len(c.found) - 1})
	}
	// Always move the one with the highest ID. A parent's ID is lower than its
	// child's, so two ways meet at the first folder they share.
	for len(c.heap) > 1 {
		a := c.heap[0]
		a.node = t.at(a.node).parent
		c.heap[0] = a
		c.sink()
		// Every way that has come to this folder is at the front of the heap.
		for len(c.heap) > 1 && c.next() == c.heap[0].node {
			c.join()
		}
	}
	return c.found
}

// next is the node of the second in the heap.
func (c *climber) next() ID {
	if len(c.heap) > 2 {
		return max(c.heap[1].node, c.heap[2].node)
	}
	return c.heap[1].node
}

// join makes one spot of the first two in the heap, which are at the same node.
func (c *climber) join() {
	a := c.heap[0]
	// Take the first out, and the second moves to the front.
	last := len(c.heap) - 1
	c.heap[0], c.heap = c.heap[last], c.heap[:last]
	c.sink()
	b := c.heap[0]
	// One of them may already be a spot at this node: one with a name right
	// here, or one that others joined before.
	if c.found[a.spot].node == a.node {
		a, b = b, a
	}
	if c.found[b.spot].node != b.node {
		c.found = append(c.found, spot{node: b.node, names: c.found[b.spot].names, up: -1})
		c.found[b.spot].up = len(c.found) - 1
		b.spot = len(c.found) - 1
	}
	c.found[a.spot].up = b.spot
	c.found[b.spot].names += c.found[a.spot].names
	c.heap[0] = b
}

// sink moves the first in the heap down to its place.
func (c *climber) sink() {
	h, i := c.heap, 0
	for {
		child := 2*i + 1
		if child >= len(h) {
			return
		}
		if child+1 < len(h) && h[child+1].node > h[child].node {
			child++
		}
		if h[i].node >= h[child].node {
			return
		}
		h[i], h[child] = h[child], h[i]
		i = child
	}
}
