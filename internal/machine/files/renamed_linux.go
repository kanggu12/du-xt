package files

import (
	"encoding/binary"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/du-xt/internal/core/tree"
)

// worth is the space from which a file in a large folder is remembered. The numbers of all the
// files there can be would take more memory than the rest of a scan.
const worth = 1 << 20

// slack is how far the times of a filesystem can be behind the clock: the kernel gives them in
// steps of a few milliseconds.
const slack = 20 * time.Millisecond

// listing is what is remembered of a folder while its names are read, so that what gets another
// name in the meantime is counted, and counted once. The names of one buffer are all of the same
// moment. Between two buffers, and before a name is measured, anything can be renamed.
//
// Things are told apart by their numbers, which the list of names has as well. Where what is
// measured has another one, something else got the name in the meantime, and what had it can be
// missing. There are filesystems, though, where the list has other numbers: FAT makes one up for
// what it was not asked about yet, and has the one of the file itself in the list from then on, and
// an overlay of two filesystems has those of the lower one. So that only says something where the
// names changed, and where others are right.
type listing struct {
	// began is when the first names were read, and parts how many buffers there were.
	began time.Time
	parts int
	// changed is set once a name was given or taken after that.
	changed bool
	// passed are the numbers of what was measured: of everything in the first buffer, and of
	// what is worth it in the others. set is the same for looking up, once that is needed.
	passed []uint64
	set    map[uint64]struct{}
	// lost are the numbers whose name was not there any more. A folder is true.
	lost map[uint64]bool
	// others are the numbers whose name something else had, and same is set once one was right.
	others []other
	same   bool
}

// other is a number in the list of names that is not the one of what was measured.
type other struct {
	number uint64
	folder bool
}

const (
	// unknown is the number that FUSE has in the list for everything, where its program gives none.
	unknown = 1<<32 - 1
	// elsewhere keeps the numbers that the list has for what is on other filesystems apart from
	// those of this one.
	elsewhere = 1 << 63
)

// next is called for each buffer of names.
func (l *listing) next(r *Reader, fd int) {
	if l.parts++; l.parts > 1 {
		l.changes(r, fd)
	}
}

// changes reports whether a name was given or taken since the first names were read.
func (l *listing) changes(r *Reader, fd int) bool {
	l.changed = l.changed || r.recent(fd, l.began)
	return l.changed
}

// recent reports whether the names in an open folder changed after a moment, or can have.
func (r *Reader) recent(fd int, from time.Time) bool {
	at := r.changed(fd)
	return time.Unix(at.Unix()).After(from.Add(-slack))
}

// has reports whether what has a number was measured.
func (l *listing) has(number uint64) bool {
	if l.set == nil {
		l.set = make(map[uint64]struct{}, len(l.passed))
		for _, n := range l.passed {
			l.set[n] = struct{}{}
		}
	}
	_, ok := l.set[number]
	return ok
}

// keeps reports whether something is remembered when it was measured.
func (l *listing) keeps(e *tree.Entry) bool { return l.parts == 1 || e.Folder || e.Disk >= worth }

// lose remembers that a name was not there any more.
func (l *listing) lose(number uint64, folder bool) {
	if l.lost == nil {
		l.lost = map[uint64]bool{}
	}
	l.lost[number] = folder
}

// twice remembers something that was measured, and reports whether it was before, under a name
// that it had then. A file with several names has its other ones rightly. It had number in the
// list, as a folder or not.
func (r *Reader) twice(here *Folder, number uint64, folder bool, e *tree.Entry) bool {
	l := &r.listing
	own := e.Ino
	switch {
	case e.Dev != here.file.Dev || own == 0:
		// The top of another filesystem has a number of that one, which means nothing here.
		if number == unknown {
			return false
		}
		delete(l.lost, number)
		own = number ^ elsewhere
	case number == own:
		l.same = true
		delete(l.lost, own)
	case number != unknown:
		l.others = append(l.others, other{number, folder})
		delete(l.lost, own)
	}
	if !l.keeps(e) {
		return false
	}
	// The names of one buffer are each of something else, for as long as they are right. This is
	// asked first, as looking up takes a while in a large folder.
	can := l.changed || len(l.others) > 0 || len(l.lost) > 0
	if can && (e.Folder || e.Links == 1) && l.has(own) && l.changes(r, here.fd) {
		return true
	}
	l.pass(own)
	return false
}

// replaced takes those for lost whose name something else has by now, and that were not measured
// under another one.
func (l *listing) replaced() {
	for _, o := range l.others {
		if !l.has(o.number) {
			l.lose(o.number, o.folder)
		}
	}
	l.others = l.others[:0]
}

// pass remembers a number: of what was measured, and of what need not be.
func (l *listing) pass(number uint64) {
	if l.passed = append(l.passed, number); l.set != nil {
		l.set[number] = struct{}{}
	}
}

// rounds is how often the names are read again at most, as a folder can change all the time. After
// brief only what is known to be missing is worth it. One that is in the list and gone again when
// it is asked about is looked for until enough: it was renamed once more, or it is another one that
// is made and deleted all the time and has the number of the one before.
const (
	rounds = 4
	brief  = 10 * time.Millisecond
	enough = 5 * brief
)

// rest reads the names of a folder once more, when some of them were not there any more or it is
// a large one that changed, and passes on what was not measured: under the name that it has now.
// Nothing that was deleted is in the list again.
func (r *Reader) rest(here *Folder, skip Skip, each Each) error {
	l := &r.listing
	if len(l.others) > 0 && l.changes(r, here.fd) {
		l.replaced()
	}
	// A folder that came to a place in the list that was read before was not seen at all.
	unseen := l.parts > 1 && l.changes(r, here.fd)
	// When something was made is needed only here.
	r.births = true
	defer func() { r.births = false }()
	start := time.Now()
	for round := 1; len(l.lost) > 0 || unseen; round++ {
		began := time.Now()
		last := round >= rounds && time.Since(start) > enough
		missed, more, err := r.reread(here, unseen, last, skip, each)
		if err != nil || !more || last {
			return err
		}
		// What was renamed while the names were read can have been missed once more.
		changed, quick := r.recent(here.fd, began), time.Since(began) < brief && round < rounds
		switch {
		case !l.same:
			// No number was right, also not those that were looked for. They say nothing here.
			for _, o := range l.others {
				delete(l.lost, o.number)
			}
		case changed:
			l.replaced()
		}
		unseen = unseen && changed && quick
		// A folder can have much in it, so it is looked for again however long that takes. A file
		// that is missing was most likely deleted.
		for _, folder := range l.lost {
			quick = quick || folder && round < rounds
		}
		if !missed && !unseen && !(changed && quick) {
			return nil
		}
	}
	return nil
}

// reread goes through the names once. With unseen it takes folders that nobody missed as well,
// and last is set when no other time comes. missed is set when one was renamed again before it
// was measured, and more is false when each does not want any.
func (r *Reader) reread(here *Folder, unseen, last bool, skip Skip, each Each) (missed, more bool, err error) {
	if _, err := unix.Seek(here.fd, 0, unix.SEEK_SET); err != nil {
		return false, false, err
	}
	for {
		n, err := retry(func() (int, error) { return unix.Getdents(here.fd, r.buf[:]) })
		if gone(err) || n == 0 && err == nil {
			return missed, true, nil
		}
		if err == nil && r.top.stopped.Load() {
			err = ErrStopped
		}
		if err != nil {
			return false, false, err
		}
		for b := r.buf[:n]; len(b) > 0; {
			d := b[:binary.NativeEndian.Uint16(b[direntSize:])]
			b = b[len(d):]
			number, name, folder := binary.NativeEndian.Uint64(d), nameOf(d), d[direntType] == unix.DT_DIR
			_, lost := r.listing.lost[number]
			if !lost && !(unseen && folder) || r.listing.has(number) || r.listing.has(number^elsewhere) {
				continue
			}
			if string(name) == "." || string(name) == ".." || skip != nil && skip(name) {
				continue
			}
			var e tree.Entry
			switch err := r.measure(here.fd, name); {
			case gone(err) && !(lost && last):
				r.listing.lose(number, folder)
				missed = true
				continue
			case gone(err):
				// Renamed again, and again.
				more = each(tree.Entry{Name: name, Folder: folder}, ErrMoved)
			case err != nil:
				more = r.pass(here, d, e, err, each)
			case r.bornAfter(r.listing.began):
				// It was not there when the names were read first. What had its number is gone.
				delete(r.listing.lost, number)
				r.listing.pass(number)
				continue
			default:
				e = r.entry()
				// Of a small file in a large folder nobody knows whether it was counted, nor of
				// one whose number says nothing.
				if !r.listing.keeps(&e) || !lost && number != e.Ino {
					continue
				}
				more = r.pass(here, d, e, nil, each)
			}
			if !more {
				return false, false, nil
			}
		}
	}
}
