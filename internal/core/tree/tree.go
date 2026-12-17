// Package tree keeps the folders of one scan and adds up their sizes.
//
// Several readers fill the folders in, in any order, and the sizes come out the
// same. Only folders are kept, and the files with more than one link, so the
// memory a scan takes depends on those and not on the number of files.
//
// The package does no I/O.
package tree

import (
	"cmp"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/kanggu12/du-xt/internal/core/ledger"
)

// ID is a folder's place in the tree. A folder has a higher ID than the one it
// is in.
type ID uint32

// Top is the folder asked about.
const Top ID = 0

// Entry is one name found in a folder.
type Entry struct {
	// Name is valid only until the next entry is read.
	Name   []byte
	Folder bool
	// Link is set for a symbolic link. It counts as any other file.
	Link bool
	// Fixed is set for one that cannot be deleted by anybody, and neither can what is in it:
	// it is locked, as chattr +i does. A reader that asks for rights sets it for one of another
	// user as well, where only owners delete.
	Fixed bool
	// Out is set for a file given itself that a filter leaves out. It counts nothing, as such a
	// file in a folder is not read at all, and has no owner, time or other names.
	Out bool
	// Dev and Ino say which file it is: two names with the same pair are links
	// to one file.
	Dev, Ino uint64
	// Links is how many names the file has anywhere.
	Links uint64
	// Disk is the space it takes, and Length the length of its data. One below 0
	// is not known: what the filesystem said cannot be.
	Disk, Length int64
	// Born is when the file was made, and Written when its data last changed,
	// in nanoseconds since 1970. Only a tree with Options.Since looks at them.
	//
	// Born is 0 where the filesystem does not record it. Written is then the
	// last change of the file's information as well, which is when a file
	// unpacked with an old time of writing was made.
	Born, Written int64
	// UID and GID are the file's owner and group. Only a tree with
	// Options.Owners looks at them.
	UID, GID uint32
	// Used is when the file was last read or written, in nanoseconds since 1970, where a
	// reader was asked to leave out what was used lately. 0 is not known.
	Used int64
}

// File says which file it is.
func (e Entry) File() File { return File{e.Dev, e.Ino} }

// amount is the sizes of one folder as plain numbers.
type amount struct{ disk, apparent, freed, inodes int64 }

// Bits for the sums of an amount that are too large for a number, and for those that
// lack a file whose own number cannot be.
const (
	overDisk = 1 << iota
	overApparent
	overFreed
	overInodes
	overAges
	oddDisk
	oddApparent
)

// ranged is a sum with what its bits say: over for one that did not fit, odd for one
// that lacks a file, and why for what was not read. None of them can make the true
// sum smaller, as no part of it is below zero.
func ranged(sum int64, bits, over, odd uint8, why ledger.Reason) ledger.Bytes {
	if bits&odd != 0 {
		why |= ledger.Impossible
	}
	if bits&over != 0 {
		return ledger.AtLeast(ledger.Limit, why|ledger.TooLarge)
	}
	if why != 0 {
		return ledger.AtLeast(sum, why)
	}
	return ledger.Exactly(sum)
}

// add adds b and returns the bits of the sums that did not fit.
func (a *amount) add(b amount) (over uint8) {
	if !plus(&a.disk, b.disk) {
		over |= overDisk
	}
	if !plus(&a.apparent, b.apparent) {
		over |= overApparent
	}
	if !plus(&a.freed, b.freed) {
		over |= overFreed
	}
	if !plus(&a.inodes, b.inodes) {
		over |= overInodes
	}
	return over
}

// plus adds n to a sum, or leaves the sum and returns false when the result
// does not fit.
func plus(to *int64, n int64) bool {
	sum := *to + n
	// A sum that wrapped around went the wrong way.
	if (n > 0) != (sum > *to) && n != 0 {
		return false
	}
	*to = sum
	return true
}

// wraps is how often each sum of a folder went past the end of a number on the way, up less down:
// disk, apparent, freed and inodes.
type wraps [4]int64

// put adds to the sum of a folder. A file with several names is added at each of them and taken
// away again where they meet, so a sum can be out of range in between and right in the end.
func (t *Tree) put(id ID, b amount) {
	a := &t.at(id).sum
	over := a.add(b)
	if over == 0 {
		return
	}
	if t.wraps == nil {
		t.wraps = map[ID]*wraps{}
	}
	w := t.wraps[id]
	if w == nil {
		w = &wraps{}
		t.wraps[id] = w
	}
	// Those that did not fit were left as they were.
	for i, v := range []struct {
		bit uint8
		sum *int64
		add int64
	}{{overDisk, &a.disk, b.disk}, {overApparent, &a.apparent, b.apparent}, {overFreed, &a.freed, b.freed}, {overInodes, &a.inodes, b.inodes}} {
		if over&v.bit != 0 {
			*v.sum += v.add
			w[i] += int64(cmp.Compare(v.add, 0))
		}
	}
}

// wrapped says which sums of a finished folder do not fit. Those above it do not then either.
func (t *Tree) wrapped(id ID) {
	w := t.wraps[id]
	if w == nil {
		return
	}
	for i, bit := range []uint8{overDisk, overApparent, overFreed, overInodes} {
		if w[i] != 0 {
			t.at(id).over |= bit
		}
	}
}

// node is one folder, or one file when files are kept. It holds no pointers, so
// the garbage collector never looks through millions of them.
type node struct {
	// sum is what is directly in the folder, with the folder itself. Finish
	// adds everything below.
	sum amount
	// parent is the folder it is in. first and count are its own subfolders,
	// which have consecutive IDs.
	parent, first ID
	count         uint32
	// The name is in block, from at on.
	block    uint32
	at, size uint16
	why      ledger.Reason
	over     uint8
	// own is the part of why that is about the names right in the folder, and not
	// about those further down.
	own uint8
	// ages is the place of the folder's ages, counted from 1, or 0 when nothing
	// in it is newer than Options.Since. undated is the newest period with a
	// file of unknown birth, or 0.
	ages uint32
	// period is the only period with anything new in the folder, whose pair
	// ages is then, or 0 when ages has all periods.
	period  uint8
	undated uint8
	file    bool
	// filled is set once the folder was read, or found to be unreadable.
	filled bool
}

// perPage is how many nodes are allocated at a time, so that growing a large tree
// copies nothing. Only the first page starts small: a command can be given
// thousands of small folders.
const (
	perPage   = 1 << 10
	firstPage = 1 << 3
)

// Tree is the folders of one scan.
type Tree struct {
	// large is set once the tree has several pages: readers then make pages
	// ready before they take the lock.
	large atomic.Bool
	// mu guards everything below until Finish; after it nothing changes.
	mu sync.Mutex
	// spare are the pages of the reader that holds the lock, or nil.
	spare *spare
	done  bool
	pages [][]node
	n     int
	names [][]byte
	// shared are the files with several names.
	shared shared
	// wraps are the folders with a sum that went past the end of a number.
	wraps map[ID]*wraps
	// keepLinked keeps the files with several names after Finish.
	keepLinked bool
	linked     []Linked
	// since are the moments of Options.Since, and ages the counts of the
	// folders that have anything newer.
	since []int64
	ages  ages
	// identity keeps which folder each node is, in ids, in pages as the nodes
	// are.
	identity bool
	ids      [][]Identity
	// owners are the sums of what each owner or group has in the whole tree,
	// when Options.Owners asks for them.
	owners Owners
	owned  map[uint32]owned
	// files keeps meets, for Files: what to add back at each folder where the
	// ways up from the names of a file with several links meet. Few folders
	// are such a place, so a map takes less than a number for each folder.
	files bool
	twice bool
	meets map[ID]*meet
	// lists is the space of each folder itself, its list of names, in blocks of
	// 512 bytes.
	lists [][]uint32
	// holes is each folder's Sizes.Holes, in pages as the nodes, with Options.Holes:
	// what is right in it until Finish, and all that is below it afterwards. A node of
	// its own would take the memory with every tree.
	holes [][]int64
	// holesOn is Options.HolesOn.
	holesOn []uint64
	// top is the space of the top itself, without what is in it, and topAge when it
	// was made and written.
	top    int64
	topAge age
	// newest is when the last of all files and folders was written to, or 0 where the
	// entries have no times.
	newest int64
}

// Owners says whether a tree adds up what each owner has, or each group.
type Owners uint8

const (
	// NoOwners adds up nothing by owner.
	NoOwners Owners = iota
	// ByUser adds up what each user owns.
	ByUser
	// ByGroup adds up what each group owns.
	ByGroup
)

// owned is what one owner has: amount without freed, which does not apply.
type owned struct {
	sum  amount
	over uint8
}

// add adds one owner's part of a folder.
func (o *owned) add(sum amount, over uint8) { o.over |= over | o.sum.add(sum) }

// Identity says which folder a node is, across scans: the folder keeps it when it
// is renamed or moved. Born is 0 where the filesystem does not record it.
type Identity struct {
	Ino  uint64
	Born int64
}

// Options say what a tree keeps.
type Options struct {
	// KeepLinked keeps the files with several names for Linked, so that the
	// files several trees share can be counted once.
	KeepLinked bool
	// Since are moments, oldest first, in nanoseconds since 1970. For each,
	// Grew tells how much of a folder was made or written after it. At most
	// MaxSince.
	Since []int64
	// Identity keeps the Identity of each folder, for comparing scans. Born is
	// only known when the entries have it.
	Identity bool
	// Owners adds up what each owner or group has in the whole tree, for
	// Tree.Owners. Not for each folder: that would take memory for every
	// folder and owner.
	Owners Owners
	// Files keeps what Tree.Files needs to tell the files directly in each
	// folder apart from its subfolders, where files with several links are in
	// more than one of them.
	Files bool
	// Holes adds up, for Sizes.Holes, what of each file's length has no space on the
	// disk. It is counted file by file: a small file that takes more space than its
	// length does not make up for another one that takes none.
	Holes bool
	// HolesOn are the filesystems, by Entry.Dev, whose files Holes counts. None is all.
	HolesOn []uint64
	// Twice says that a folder can be in the tree more than once, as a filesystem
	// is mounted at several places in it. A file's names are told apart then, by
	// their folder and what they are, to know whether the tree has all of them.
	Twice bool
}

// File says which file a name belongs to.
type File struct{ Dev, Ino uint64 }

// Linked is a file with several names. Another tree can hold the same one.
type Linked struct {
	File
	Disk, Length int64
	// Names is how many of its names are in the tree, and Links how many it has anywhere.
	Names, Links uint64
}

// New starts a tree with the folder or file asked about.
func New(top Entry, o Options) *Tree {
	if len(o.Since) > MaxSince || !slices.IsSorted(o.Since) {
		panic("tree: Since is too long or out of order")
	}
	t := &Tree{keepLinked: o.KeepLinked, since: slices.Clone(o.Since), identity: o.Identity, owners: o.Owners, files: o.Files, twice: o.Twice}
	if o.Holes {
		// One page to start with tells grow to keep them.
		t.holes, t.holesOn = [][]int64{}, slices.Clone(o.HolesOn)
	}
	if t.owners != NoOwners {
		t.owned = map[uint32]owned{}
	}
	t.ages.width = 2 * len(t.since)
	// A file that a filter leaves out takes nothing.
	if t.top = max(top.Disk, 0); top.Out {
		t.top = 0
	}
	c := t.Contents()
	c.Add(top, true)
	t.grow(c.children[0], c.names)
	t.topAge, t.newest = c.children[0].ages, c.newest
	t.age(Top, t.topAge)
	t.addOwned(&c)
	// A file given in place of a folder can have other links as well.
	for _, l := range c.links {
		l.node = Top
		t.shared.add(l)
	}
	return t
}

// at returns a node. The caller holds mu or comes after Finish. The pointer is good
// until the tree grows.
func (t *Tree) at(id ID) *node { return &t.pages[id/perPage][id%perPage] }

// grow adds one node, with its name taken from names.
func (t *Tree) grow(c child, names []byte) {
	if t.n%perPage == 0 {
		size := perPage
		if t.n == 0 {
			size = firstPage
		}
		t.pages = append(t.pages, takeNodes(t.spare, size))
		if t.identity {
			t.ids = append(t.ids, takeIDs(t.spare, size))
		}
		// From a few pages on, readers make pages ready ahead of the lock.
		if t.n >= 4*perPage && !t.large.Load() {
			t.large.Store(true)
		}
	}
	if t.identity {
		ids := &t.ids[t.n/perPage]
		*ids = append(*ids, c.id)
	}
	if t.files {
		if t.n%perPage == 0 {
			t.lists = append(t.lists, nil)
		}
		lists := &t.lists[t.n/perPage]
		*lists = append(*lists, uint32(min(c.sum.disk/512, math.MaxUint32)))
	}
	if t.holes != nil {
		if t.n%perPage == 0 {
			t.holes = append(t.holes, make([]int64, 0, perPage))
		}
		page := &t.holes[t.n/perPage]
		*page = append(*page, c.holes)
	}
	n := c.node
	n.block, n.at = t.keep(names[c.at : c.at+int(c.size)])
	// Only the first page is ever full here, and moves to a larger place.
	page := &t.pages[t.n/perPage]
	*page = append(*page, n)
	t.n++
}

// keep stores a name and returns where it is.
func (t *Tree) keep(name []byte) (block uint32, at uint16) {
	last := len(t.names) - 1
	if last < 0 || len(t.names[last])+len(name) > cap(t.names[last]) {
		// The first blocks are small, because many trees are. A block is at most
		// 64 KiB, so a place in it fits in 16 bits.
		room := 1 << min(6+2*len(t.names), 16)
		if b := takeNames(t.spare, max(room, len(name))); b != nil {
			t.names = append(t.names, b)
		} else {
			t.names = append(t.names, make([]byte, 0, max(room, len(name))))
		}
		last++
	}
	b := &t.names[last]
	at = uint16(len(*b))
	*b = append(*b, name...)
	return uint32(last), at
}

// Fill records what is in a folder. It returns the ID of the first child: the
// others follow in the order they were added to c. ok is false when the tree is
// finished, and nothing was recorded.
func (t *Tree) Fill(id ID, c *Contents) (first ID, ok bool) {
	// The memory the folder can need is made and touched before the lock: the
	// kernel gives a page its memory on the first write, and the other readers
	// would wait for that.
	if t.large.Load() {
		c.spare.ready(t)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	// A finished tree is read without the lock, and takes nothing from a reader that came late.
	if t.done {
		return 0, false
	}
	t.spare = &c.spare
	defer func() { t.spare = nil }()
	first = ID(t.n)
	n := t.at(id)
	n.first, n.count, n.filled = first, uint32(len(c.children)), true
	n.why |= c.why
	n.own |= uint8(c.why)
	n.over |= c.over | n.sum.add(c.sum)
	t.addHoles(id, c.holes)
	t.newest = max(t.newest, c.newest)
	t.addAges(id, &c.ages)
	t.addOwned(c)
	for i, child := range c.children {
		child.parent = id
		t.grow(child, c.names)
		t.age(first+ID(i), child.ages)
	}
	for _, l := range c.links {
		// Until here node counted the children of this folder from 1, with 0
		// for the folder itself.
		if l.node == 0 {
			l.node = id
		} else {
			l.node += first - 1
		}
		t.shared.add(l)
	}
	return first, true
}

// Contents is what one folder holds, put together by one reader. Make it with
// Tree.Contents, which tells it the moments of Options.Since.
type Contents struct {
	sum      amount
	why      ledger.Reason
	over     uint8
	children []child
	names    []byte
	links    []link
	// since are the tree's moments, and ages the counts of the files that only
	// add to sum.
	since []int64
	ages  counts
	// newest is when the last of them was written to.
	newest int64
	// owners is the tree's Options.Owners, and owned what each owner has here,
	// files with several names left out. A folder has few owners, so a list is
	// quicker than a map.
	owners Owners
	owned  []ownedBy
	// spare are pages ready for the tree.
	spare spare
	// twice is the tree's Options.Twice, and dir the folder whose contents these are.
	twice bool
	dir   File
	// counting is set for a tree with Options.Holes, and holes is then what the files that
	// only add to sum have of it. holesOn is Options.HolesOn.
	counting bool
	holes    int64
	holesOn  []uint64
}

// ownedBy is what one owner has in a folder.
type ownedBy struct {
	id uint32
	owned
}

// Contents makes the Contents for this tree. Contents with no tree count no ages.
func (t *Tree) Contents() Contents {
	return Contents{since: t.since, owners: t.owners, twice: t.twice, counting: t.holes != nil, holesOn: t.holesOn}
}

// addHoles adds to what of a folder's length has no space on the disk, with Options.Holes.
func (t *Tree) addHoles(id ID, n int64) {
	if t.holes != nil {
		t.holes[id/perPage][id%perPage] += n
	}
}

// hole is what of a file's length has no space on the disk. A space that is not known has
// none.
func hole(disk, length int64) int64 {
	if disk < 0 {
		return 0
	}
	return max(length-disk, 0)
}

// holed reports whether the holes of an entry are counted: a file, with Options.Holes, on a
// filesystem of HolesOn, and with a space on the disk that is known.
func (c *Contents) holed(e Entry, over uint8) bool {
	return c.counting && !e.Folder && over&oddDisk == 0 && (len(c.holesOn) == 0 || slices.Contains(c.holesOn, e.Dev))
}

// In says which folder the contents are of. Only a tree with Options.Twice asks.
func (c *Contents) In(dir File) { c.dir = dir }

// addOwned adds what each owner has in a folder to the tree's sums. The caller
// holds mu or is New.
func (t *Tree) addOwned(c *Contents) {
	for _, o := range c.owned {
		sum := t.owned[o.id]
		sum.add(o.sum, o.over)
		t.owned[o.id] = sum
	}
}

// owner is the user or group of an entry that a tree adds up.
func (c *Contents) owner(e Entry) uint32 {
	if c.owners == ByGroup {
		return e.GID
	}
	return e.UID
}

// own adds a name to what its owner has in the folder.
func (c *Contents) own(id uint32, size amount, over uint8) {
	size.freed = 0
	for i := range c.owned {
		if c.owned[i].id == id {
			c.owned[i].add(size, over)
			return
		}
	}
	c.owned = append(c.owned, ownedBy{id, owned{size, over}})
}

// child is a node that is not in the tree yet. Its name is in Contents.names.
type child struct {
	node
	at   int
	ages age
	id   Identity
	// holes is what of its length has no space on the disk, with Options.Holes.
	holes int64
}

// Reset empties c for the next folder and keeps its memory.
func (c *Contents) Reset() {
	c.ages.reset()
	*c = Contents{children: c.children[:0], names: c.names[:0], links: c.links[:0], since: c.since, ages: c.ages, owners: c.owners, owned: c.owned[:0], spare: c.spare, twice: c.twice, counting: c.counting, holesOn: c.holesOn}
}

// Len is the number of children so far.
func (c *Contents) Len() int { return len(c.children) }

// Miss records that part of the folder is not in c.
func (c *Contents) Miss(why ledger.Reason) { c.why |= why }

// Add counts one entry. A folder becomes a child, and so does a file when keep
// is set; other files only add to the sums.
func (c *Contents) Add(e Entry, keep bool) {
	// A folder's own length depends on the filesystem and is left out, as GNU
	// du does since 9.2.
	size := amount{disk: e.Disk, freed: e.Disk, inodes: 1}
	if !e.Folder {
		size.apparent = e.Length
	}
	// One left out is there only to have a place: of no size, at no time, with one name.
	if e.Out {
		e.Disk, e.Length, e.Born, e.Written, e.Links = 0, 0, 0, 0, 1
		size = amount{}
	}
	// What cannot be is left out, and the sums say so.
	var over uint8
	if size.disk < 0 {
		size.disk, size.freed, over = 0, 0, over|oddDisk
	}
	if size.apparent < 0 {
		size.apparent, over = 0, over|oddApparent
	}
	a := c.age(e, size.disk)
	c.newest = max(c.newest, e.Written)
	// A folder's link count is about its subfolders.
	linked := !e.Folder && e.Links > 1
	if linked {
		// Counted by share, once all of its names are known.
		size = amount{}
	} else if c.owners != NoOwners && !e.Out {
		c.own(c.owner(e), size, over)
	}
	where := ID(0)
	switch {
	case e.Folder || keep:
		c.children = append(c.children, child{
			node: node{sum: size, over: over, size: uint16(len(e.Name)), file: !e.Folder},
			at:   len(c.names),
			id:   Identity{e.Ino, e.Born},
		})
		if !linked {
			c.children[len(c.children)-1].ages = a
			if c.holed(e, over) {
				c.children[len(c.children)-1].holes = hole(size.disk, size.apparent)
			}
		}
		c.names = append(c.names, e.Name...)
		where = ID(len(c.children))
	default:
		c.over |= over | c.sum.add(size)
		if !linked {
			c.ages.add(a, len(c.since))
			if c.holed(e, over) {
				c.holes += hole(size.disk, size.apparent)
			}
		}
	}
	if linked {
		key := uint64(0)
		if c.twice {
			key = nameKey(c.dir, e.Name)
		}
		c.links = append(c.links, link{File{e.Dev, e.Ino}, max(e.Disk, 0), max(e.Length, 0), e.Links, where, a, c.owner(e), key, c.holed(e, over)})
	}
}

// Finish ends the filling and adds every folder to the ones above it. It returns
// how many folders were never filled: their sizes, and those of the folders
// above, are at least what is known, for the reason given. A reader that is
// still busy can call Fill afterwards without changing anything.
func (t *Tree) Finish(unread ledger.Reason) (left int) {
	t.mu.Lock()
	t.done = true
	t.mu.Unlock()
	t.share()
	// A folder comes after the one it is in, so going backwards finishes every
	// folder before it is added to its parent.
	for id := ID(t.n - 1); ; id-- {
		n := t.at(id)
		if !n.filled && !n.file {
			n.why |= unread
			n.own |= uint8(unread)
			left++
		}
		if t.wraps != nil {
			t.wrapped(id)
		}
		if id == Top {
			return left
		}
		p := t.at(n.parent)
		t.put(n.parent, n.sum)
		if t.holes != nil {
			t.addHoles(n.parent, t.holes[id/perPage][id%perPage])
		}
		p.over |= n.over
		p.why |= n.why
		t.addUp(n, p)
	}
}

// Sizes is what a folder measures.
type Sizes struct {
	// Disk is the space on the disk, with a file that has several links in the
	// folder counted once.
	Disk ledger.Bytes
	// Apparent is the length of the files and symbolic links.
	Apparent ledger.Bytes
	// Freed is the space that removing the folder frees.
	Freed ledger.Bytes
	// Inodes is the number of files and folders, the folder itself included.
	Inodes ledger.Bytes
	// Holes is what of the length has no space on the disk, added up file by file, with
	// Options.Holes. It is at least what is known where Apparent is.
	Holes ledger.Bytes
}

// Sizes returns what a folder measures. Call it after Finish.
func (t *Tree) Sizes(id ID) Sizes {
	n := t.at(id)
	return Sizes{
		Disk:     ranged(n.sum.disk, n.over, overDisk, oddDisk, n.why),
		Apparent: ranged(n.sum.apparent, n.over, overApparent, oddApparent, n.why),
		Freed:    ranged(n.sum.freed, n.over, overFreed, oddDisk, n.why),
		Inodes:   ranged(n.sum.inodes, n.over, overInodes, 0, n.why),
		Holes:    t.holesOf(id, n),
	}
}

// CountsHoles reports whether the tree counts Sizes.Holes, with Options.Holes.
func (t *Tree) CountsHoles() bool { return t.holes != nil }

// holesOf is Sizes.Holes: a part of the length, so a range wherever the length is one.
func (t *Tree) holesOf(id ID, n *node) ledger.Bytes {
	if t.holes == nil {
		return ledger.Bytes{}
	}
	// A file whose space is not known has holes that are not known either.
	return ranged(t.holes[id/perPage][id%perPage], n.over, overApparent, oddApparent|oddDisk, n.why)
}

// Disk is the least space a folder takes on disk, as Sizes tells it, for
// ordering many folders: Sizes makes four ranges each time.
func (t *Tree) Disk(id ID) int64 {
	n := t.at(id)
	if n.over&overDisk != 0 {
		return ledger.Limit
	}
	return n.sum.disk
}

// Files is what the files right in a folder measure, its subfolders left out.
// The folder's own blocks are in Disk, as in its sum, and it is not one of
// the Inodes. A file with several links counts here when one of its names is
// here, and in Freed when all of them are. Call it after Finish, on a tree made
// with Options.Files.
//
// A sum less a part is exact for the part only when nothing overflowed. Where
// something in the folder could not be read, the files are at least what was.
func (t *Tree) Files(id ID) Sizes {
	n := t.at(id)
	// What was not read further down takes nothing from what is right here.
	why := ledger.Reason(n.own)
	// The folder's sum less each subfolder's, and less the folder itself, whose
	// list of names stays when the files go. Where the folder's sum fits, so does this: it is right
	// in the end, whatever went past the end of a number on the way.
	own, over := n.sum, n.over
	// The holes are counted as the length is, where they are counted at all.
	var holes int64
	if t.holes != nil {
		holes = t.holes[id/perPage][id%perPage]
	}
	own.inodes--
	own.freed -= int64(t.lists[id/perPage][id%perPage]) * 512
	for c := range ID(n.count) {
		kid := t.at(n.first + c)
		own.disk -= kid.sum.disk
		own.freed -= kid.sum.freed
		own.apparent -= kid.sum.apparent
		own.inodes -= kid.sum.inodes
		if t.holes != nil {
			holes -= t.holes[(n.first+c)/perPage][(n.first+c)%perPage]
		}
	}
	// Add back the files with several links that the subfolders took twice.
	if m := t.meets[id]; m != nil {
		own.disk += m.sum.disk
		own.freed += m.sum.freed
		own.apparent += m.sum.apparent
		own.inodes += m.sum.inodes
		holes += m.holes
	}
	size := func(v int64, bit, odd uint8) ledger.Bytes {
		// Nothing is known of a difference of sums that did not fit.
		if over&bit != 0 {
			return ledger.AtLeast(0, why|ledger.TooLarge)
		}
		if why != 0 {
			v = max(v, 0)
		}
		return ranged(v, over, 0, odd, why)
	}
	return Sizes{
		Disk:     size(own.disk, overDisk, oddDisk),
		Apparent: size(own.apparent, overApparent, oddApparent),
		Freed:    size(own.freed, overFreed, oddDisk),
		Inodes:   size(own.inodes, overInodes, 0),
		Holes:    t.filesHoles(holes, over, why),
	}
}

// filesHoles is Sizes.Holes of the files right in a folder, as Files is: a part of their length.
func (t *Tree) filesHoles(holes int64, over uint8, why ledger.Reason) ledger.Bytes {
	if t.holes == nil {
		return ledger.Bytes{}
	}
	if over&overApparent != 0 {
		return ledger.AtLeast(0, why|ledger.TooLarge)
	}
	if why != 0 {
		holes = max(holes, 0)
	}
	return ranged(holes, over, 0, oddApparent|oddDisk, why)
}

// Newest is when anything in the tree was last written to, in nanoseconds since 1970, or 0
// when the entries had no times. A folder is written to when a name in it comes or goes.
func (t *Tree) Newest() int64 { return t.newest }

// Own is the space of the top itself, without what is in it.
func (t *Tree) Own() ledger.Bytes { return ledger.Exactly(t.top) }

// OwnGrew is Grew for Own.
func (t *Tree) OwnGrew(i int) Growth {
	g := Growth{New: ledger.Exactly(0), Written: ledger.Exactly(0)}
	switch {
	case int(t.topAge.born) > i:
		g.New = ledger.Exactly(t.topAge.disk)
	case int(t.topAge.touched) > i:
		g.Written = ledger.Exactly(t.topAge.disk)
	}
	return g
}

// Why lists what keeps a folder's sizes from being exact.
func (t *Tree) Why(id ID) ledger.Reason { return t.at(id).why }

// Missing lists what kept the names right in a folder from being read and measured, all
// of them. 0 says that a name it does not have was not there.
func (t *Tree) Missing(id ID) ledger.Reason { return ledger.Reason(t.at(id).own) }

// Deepest follows a folder down while one thing in it has nearly all of what it grew, and
// returns the way: the folder itself first, and last the place that grew. grew is the
// space of what was made in a folder, and of the older files written to. Call it after
// Finish.
//
// The two are looked at apart. What was made is known to take space, and what was written
// to is mostly much more and may have grown by nothing: added up, the second would lead
// away from the first. Nearly all is nine tenths of what the first folder has, as against
// the folder right above a tenth could be lost at every step.
func (t *Tree) Deepest(id ID, grew func(ID) (made, written int64)) []ID {
	way := []ID{id}
	made, written := grew(id)
	// What may be left beside the way. A little of the one is nothing beside a lot
	// of the other.
	all := made + written
	lessMade, lessWritten := max(made/10, all/100), max(written/10, all/10)
	for all > 0 {
		next, most := id, int64(0)
		for i := range ID(t.at(id).count) {
			kid := t.at(id).first + i
			if m, w := grew(kid); m+w > most && m >= made-lessMade && w >= written-lessWritten {
				next, most = kid, m+w
			}
		}
		if most == 0 {
			break
		}
		id = next
		way = append(way, id)
	}
	return way
}

// Len is the number of folders, and of files that were kept.
func (t *Tree) Len() int { return t.n }

// Parent is the folder that one is in, and the top for the top itself.
func (t *Tree) Parent(id ID) ID { return t.at(id).parent }

// Children are the IDs of what was found in a folder: count of them, from first.
func (t *Tree) Children(id ID) (first ID, count int) {
	n := t.at(id)
	return n.first, int(n.count)
}

// Name is the name of a folder in the one above it. Top has the name it was
// given to New.
func (t *Tree) Name(id ID) []byte {
	n := t.at(id)
	return t.names[n.block][n.at:][:n.size]
}

// Linked are the files with several names, each once. It is empty unless New was
// told to keep them.
func (t *Tree) Linked() []Linked { return t.linked }

// Identity says which folder id is. It is zero unless New was told to keep it.
func (t *Tree) Identity(id ID) Identity {
	if !t.identity {
		return Identity{}
	}
	return t.ids[id/perPage][id%perPage]
}

// IsFile reports whether id is a file.
func (t *Tree) IsFile(id ID) bool { return t.at(id).file }

// Owned is what one owner or group has in a tree.
type Owned struct {
	ID                     uint32
	Disk, Apparent, Inodes ledger.Bytes
}

// Owners returns what each owner or group has, the most space on disk first. Call
// it after Finish. Where part of the tree was not read, each has at least what
// was found.
func (t *Tree) Owners() []Owned {
	why := t.at(Top).why
	list := make([]Owned, 0, len(t.owned))
	for id, o := range t.owned {
		list = append(list, Owned{id,
			ranged(o.sum.disk, o.over, overDisk, oddDisk, why),
			ranged(o.sum.apparent, o.over, overApparent, oddApparent, why),
			ranged(o.sum.inodes, o.over, overInodes, 0, why),
		})
	}
	slices.SortFunc(list, func(a, b Owned) int {
		da, _ := a.Disk.Min()
		db, _ := b.Disk.Min()
		return cmp.Or(cmp.Compare(db, da), cmp.Compare(a.ID, b.ID))
	})
	return list
}
