// Package snap saves the folders of a scan to a file, and compares two scans
// folder by folder.
//
// A file is "duxtsnap" and a version byte, then a deflate stream: a header, the
// folders sorted by path, each path written as the part it does not share with
// the one before, an end mark, and a CRC-32 of everything before it in the
// stream. A file that fails the check is refused.
package snap

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
)

// magic starts every file, and a version the form of what follows. A reader refuses a version it
// does not know. Version 2 has Options.As as well, and is only written where there is one, so
// that older programs read all other files.
const (
	magic     = "duxtsnap"
	version   = 1
	versionAs = 2
)

// Head is how many bytes Is needs.
const Head = len(magic) + 1

// Is reports whether a file begins as a saved scan does, of any version.
func Is(head []byte) bool { return bytes.HasPrefix(head, []byte(magic)) }

// Record marks in the stream.
const (
	endMark    = 0
	folderMark = 1
)

// Header is what a file says about the scan.
type Header struct {
	// Top is the folder scanned, as an absolute path.
	Top string
	// At is when the scan started.
	At time.Time
	// Complete is set when every folder was read.
	Complete bool
	// Options are those that change what is counted. Two scans with different
	// ones can differ for that reason alone.
	Options Options
}

// Options are the scan's options that change what is counted.
type Options struct {
	OneFilesystem bool
	// Follow is set when a link given as the top was followed, which version
	// 0.1 did only with -D. Nothing follows from it for a folder.
	Follow  bool
	Exclude []string
	// As is the path of the top that the patterns were compared with: the one that was given,
	// such as ".". It only matters for a pattern with a slash, and is empty without one. It is
	// empty as well for a scan that a program before 0.3.1 saved, which did not say it.
	As string
}

// Equal reports whether two scans counted the same things.
func (o Options) Equal(p Options) bool {
	return o.OneFilesystem == p.OneFilesystem && slices.Equal(o.Exclude, p.Exclude) && (o.As == p.As || o.As == "" || p.As == "")
}

// paths reports whether any of the patterns is about more than a name.
func (o Options) paths() bool {
	return slices.ContainsFunc(o.Exclude, func(p string) bool { return strings.Contains(p, "/") })
}

// With is these options for patterns that were compared with a path of the top.
func (o Options) With(as string) Options {
	if o.As = ""; o.paths() {
		o.As = as
	}
	return o
}

// Folder is one folder of a scan.
type Folder struct {
	// Path is from the top, with "/" between names, and empty for the top.
	Path []byte
	tree.Sizes
	// ID says which folder it is across scans. Born is 0 where the filesystem
	// does not record it.
	ID tree.Identity
	// Unread is set when not all names in the folder were read: one that the scan
	// does not have may have been there.
	Unread bool
}

// Two bits beside the reasons of a folder's space in the file. namesTold says that the
// other one was looked at, and namesMissing that not all names in the folder were read.
// A file of version 0.1.0 has neither, and none of its folders with an open size is
// taken for one that was read.
const (
	namesTold    = 1 << 14
	namesMissing = 1 << 15
)

// Source gives the folders of a scan in the order of Compare.
type Source interface {
	// Next returns the next folder, or false at the end. The path is good until
	// the next call.
	Next() (Folder, bool)
	// Err is what ended it early, or a file that failed its check.
	Err() error
}

// Compare orders paths name by name, so that a folder comes right before what
// is in it: "a", "a/b", "a-b". Plain byte order would put "a-b" before "a/b".
func Compare(a, b []byte) int {
	for {
		ha, ra, moreA := bytes.Cut(a, []byte("/"))
		hb, rb, moreB := bytes.Cut(b, []byte("/"))
		if c := bytes.Compare(ha, hb); c != 0 {
			return c
		}
		switch {
		case !moreA && !moreB:
			return 0
		case !moreA:
			return -1
		case !moreB:
			return 1
		}
		a, b = ra, rb
	}
}

// Walk gives the folders of a finished tree, sorted as Compare sorts them. Files
// kept in the tree are left out, unless the top is one.
func Walk(t *tree.Tree) Source {
	w := &walk{t: t}
	w.stack = []frame{{ids: []tree.ID{tree.Top}}}
	return w
}

// walk is Walk's Source.
type walk struct {
	t     *tree.Tree
	stack []frame
	path  []byte
}

// frame is one folder being walked: its subfolders in order, and the length of
// the path before them.
type frame struct {
	ids    []tree.ID
	at     int
	before int
}

func (w *walk) Next() (Folder, bool) {
	for len(w.stack) > 0 {
		f := &w.stack[len(w.stack)-1]
		if f.at == len(f.ids) {
			w.stack = w.stack[:len(w.stack)-1]
			continue
		}
		id := f.ids[f.at]
		f.at++
		if w.t.IsFile(id) && id != tree.Top {
			continue
		}
		// The path is the folder's, from the top.
		w.path = w.path[:f.before]
		if id != tree.Top {
			if len(w.path) > 0 {
				w.path = append(w.path, '/')
			}
			w.path = append(w.path, w.t.Name(id)...)
		}
		first, n := w.t.Children(id)
		kids := make([]tree.ID, n)
		for i := range kids {
			kids[i] = first + tree.ID(i)
		}
		slices.SortFunc(kids, func(a, b tree.ID) int { return bytes.Compare(w.t.Name(a), w.t.Name(b)) })
		w.stack = append(w.stack, frame{ids: kids, before: len(w.path)})
		return Folder{Path: w.path, Sizes: w.t.Sizes(id), ID: w.t.Identity(id), Unread: w.t.Missing(id) != 0}, true
	}
	return Folder{}, false
}

func (w *walk) Err() error { return nil }

// level is how hard the stream is compressed. For a disk of 829,000 folders
// whose scan took 1.7 s, saving took 2.3 s at level 3 for 14.9 MB, 2.9 s at the
// default level for 14.2 MB, and 2.2 s at level 1 for 15.7 MB.
const level = 3

// Write saves the folders of a source, and returns how many there were.
func Write(out io.Writer, h Header, folders Source) (n int, err error) {
	if _, err := io.WriteString(out, magic); err != nil {
		return 0, err
	}
	form := byte(version)
	if h.Options.As != "" {
		form = versionAs
	}
	if _, err := out.Write([]byte{form}); err != nil {
		return 0, err
	}
	z, err := flate.NewWriter(out, level)
	if err != nil {
		return 0, err
	}
	// Half of the work is the compression, which another CPU can do meanwhile.
	b := newBeside(z)
	defer b.end()
	e := &encoder{w: bufio.NewWriterSize(b, 64<<10), sum: crc32.NewIEEE()}
	e.text([]byte(h.Top))
	e.varint(h.At.UnixNano())
	e.flag(h.Complete)
	e.flag(h.Options.OneFilesystem)
	e.flag(h.Options.Follow)
	e.uvarint(uint64(len(h.Options.Exclude)))
	for _, p := range h.Options.Exclude {
		e.text([]byte(p))
	}
	if form == versionAs {
		e.text([]byte(h.Options.As))
	}
	var last []byte
	for f, ok := folders.Next(); ok; f, ok = folders.Next() {
		n++
		e.byte(folderMark)
		// Sorted paths share most of their start with the one before.
		shared := 0
		for shared < len(last) && shared < len(f.Path) && last[shared] == f.Path[shared] {
			shared++
		}
		e.uvarint(uint64(shared))
		e.text(f.Path[shared:])
		last = append(last[:0], f.Path...)
		marks := uint64(0)
		if f.Disk.Why() != 0 {
			if marks = namesTold; f.Unread {
				marks |= namesMissing
			}
		}
		e.size(f.Disk, marks)
		for _, b := range []ledger.Bytes{f.Apparent, f.Freed, f.Inodes} {
			e.size(b, 0)
		}
		e.uvarint(f.ID.Ino)
		e.varint(f.ID.Born)
	}
	if err := folders.Err(); err != nil {
		return 0, err
	}
	e.byte(endMark)
	// The check covers everything before it, and is not part of itself.
	check := e.sum.Sum32()
	e.sum = nil
	e.write(binary.BigEndian.AppendUint32(nil, check))
	if e.err != nil {
		return 0, e.err
	}
	if err := e.w.Flush(); err != nil {
		return 0, err
	}
	if err := b.end(); err != nil {
		return 0, err
	}
	return n, z.Close()
}

// besideWriter is a writer that hands what it is given to another one in a goroutine of its own.
type besideWriter struct {
	// full are the parts to write, and free those that can be filled again.
	full, free chan []byte
	done       chan struct{}
	// err is the first error, to be read after done or from failed.
	err    error
	failed atomic.Bool
	closed bool
}

// newBeside starts writing to out. end has to be called.
func newBeside(out io.Writer) *besideWriter {
	const parts = 4
	b := &besideWriter{full: make(chan []byte, parts), free: make(chan []byte, parts), done: make(chan struct{})}
	for range parts {
		b.free <- nil
	}
	go func() {
		defer close(b.done)
		for part := range b.full {
			// After an error the rest is only taken, so that nobody waits.
			if b.err == nil {
				if _, b.err = out.Write(part); b.err != nil {
					b.failed.Store(true)
				}
			}
			b.free <- part
		}
	}()
	return b
}

// Write hands a copy on. An error is one of an earlier part.
func (b *besideWriter) Write(p []byte) (int, error) {
	if b.failed.Load() {
		return 0, b.end()
	}
	b.full <- append((<-b.free)[:0], p...)
	return len(p), nil
}

// end waits until everything is written, and returns the first error.
func (b *besideWriter) end() error {
	if !b.closed {
		b.closed = true
		close(b.full)
	}
	<-b.done
	return b.err
}

// encoder writes the parts of a file and keeps its check.
type encoder struct {
	w   *bufio.Writer
	sum hash.Hash32
	err error
	buf [binary.MaxVarintLen64]byte
}

func (e *encoder) write(b []byte) {
	if e.err != nil {
		return
	}
	if e.sum != nil {
		e.sum.Write(b)
	}
	_, e.err = e.w.Write(b)
}

func (e *encoder) byte(b byte)      { e.write([]byte{b}) }
func (e *encoder) uvarint(n uint64) { e.write(binary.AppendUvarint(e.buf[:0], n)) }
func (e *encoder) varint(n int64)   { e.write(binary.AppendVarint(e.buf[:0], n)) }
func (e *encoder) text(b []byte)    { e.uvarint(uint64(len(b))); e.write(b) }
func (e *encoder) flag(b bool) {
	if b {
		e.byte(1)
	} else {
		e.byte(0)
	}
}
func (e *encoder) size(b ledger.Bytes, marks uint64) {
	// A range is its reason and both ends, an exact size only its value.
	e.uvarint(uint64(b.Why()) | marks)
	low, _ := b.Min()
	e.varint(low)
	if b.Why() != 0 {
		high, _ := b.Max()
		e.varint(high)
	}
}

// VersionError is a file of a version that this program does not know.
type VersionError int

func (v VersionError) Error() string { return fmt.Sprintf("a saved scan of version %d", int(v)) }

// ErrDamaged is a file that is not a saved scan, or no longer the one written.
var ErrDamaged = errors.New("not a saved scan, or a damaged one")

// Reader reads a saved scan.
type Reader struct {
	h   Header
	r   *bufio.Reader
	sum hash.Hash32
	// used are the bytes read since they were last added to sum: adding
	// them one by one would take longer than reading them.
	used []byte
	err  error
	// path is the last folder's, which the next one shares its start with.
	path []byte
	done bool
}

// Open reads the start of a saved scan.
func Open(in io.Reader) (*Reader, error) {
	head := make([]byte, len(magic)+1)
	if _, err := io.ReadFull(in, head); err != nil || string(head[:len(magic)]) != magic {
		return nil, ErrDamaged
	}
	form := head[len(magic)]
	if form != version && form != versionAs {
		return nil, VersionError(form)
	}
	r := &Reader{r: bufio.NewReaderSize(flate.NewReader(in), 64<<10), sum: crc32.NewIEEE()}
	r.h.Top = string(r.text())
	r.h.At = time.Unix(0, r.varint())
	r.h.Complete = r.flag()
	r.h.Options.OneFilesystem = r.flag()
	r.h.Options.Follow = r.flag()
	for range r.count() {
		r.h.Options.Exclude = append(r.h.Options.Exclude, string(r.text()))
	}
	if form == versionAs {
		r.h.Options.As = string(r.text())
	}
	r.check()
	if r.err != nil {
		return nil, r.err
	}
	return r, nil
}

// check adds what was read to the check.
func (r *Reader) check() {
	r.sum.Write(r.used)
	r.used = r.used[:0]
}

// Header is what the file says about the scan.
func (r *Reader) Header() Header { return r.h }

func (r *Reader) Next() (Folder, bool) {
	if r.done || r.err != nil {
		return Folder{}, false
	}
	switch r.byte() {
	case folderMark:
	case endMark:
		r.end()
		return Folder{}, false
	default:
		r.fail()
		return Folder{}, false
	}
	shared := r.uvarint()
	if shared > uint64(len(r.path)) {
		r.fail()
		return Folder{}, false
	}
	r.path = append(r.path[:shared], r.text()...)
	f, marks := Folder{Path: r.path}, uint64(0)
	f.Disk, marks = r.size()
	for _, s := range []*ledger.Bytes{&f.Apparent, &f.Freed, &f.Inodes} {
		*s, _ = r.size()
	}
	f.Unread = marks&namesMissing != 0 || marks&namesTold == 0 && f.Disk.Why()&ledger.Unread != 0
	f.ID.Ino = r.uvarint()
	f.ID.Born = r.varint()
	r.check()
	return f, r.err == nil
}

// end checks what was read against the check at the end.
func (r *Reader) end() {
	r.check()
	want := r.sum.Sum32()
	var b [4]byte
	r.read(b[:])
	if r.err == nil && binary.BigEndian.Uint32(b[:]) != want {
		r.fail()
	}
	// The stream ends right after: this also reads the last of the compressed
	// stream, which can be cut short after everything in it was read.
	if _, err := r.r.ReadByte(); err != io.EOF {
		r.fail()
	}
	r.done = true
}

func (r *Reader) Err() error { return r.err }

// fail marks the file as damaged, once.
func (r *Reader) fail() {
	if r.err == nil {
		r.err = ErrDamaged
	}
}

func (r *Reader) read(b []byte) {
	if r.err != nil {
		return
	}
	if _, err := io.ReadFull(r.r, b); err != nil {
		r.fail()
		return
	}
	r.used = append(r.used, b...)
}

func (r *Reader) byte() byte {
	if r.err != nil {
		return 0
	}
	b, err := r.r.ReadByte()
	if err != nil {
		r.fail()
		return 0
	}
	r.used = append(r.used, b)
	return b
}

func (r *Reader) flag() bool { return r.byte() == 1 }

// uvarint and varint read a number as binary.AppendUvarint and AppendVarint write
// it.
func (r *Reader) uvarint() uint64 {
	var n uint64
	for shift := 0; shift < 64; shift += 7 {
		b := r.byte()
		if r.err != nil {
			return 0
		}
		n |= uint64(b&0x7f) << shift
		if b < 0x80 {
			return n
		}
	}
	r.fail()
	return 0
}

func (r *Reader) varint() int64 {
	u := r.uvarint()
	return int64(u>>1) ^ -int64(u&1)
}

// count is how many there are of something. A damaged file can have any number there.
func (r *Reader) count() int {
	n := r.uvarint()
	if n > 1<<20 {
		r.fail()
		return 0
	}
	return int(n)
}

// text is a length and as many bytes. A path has no longest length, and a damaged file can have
// any there, so room is made for what comes and not for what is said to come.
func (r *Reader) text() []byte {
	left := r.uvarint()
	b := make([]byte, min(left, 64<<10))
	r.read(b)
	for left -= uint64(len(b)); left > 0 && r.err == nil; {
		part := make([]byte, min(left, 64<<10))
		r.read(part)
		b, left = append(b, part...), left-uint64(len(part))
	}
	return b
}

func (r *Reader) size() (b ledger.Bytes, marks uint64) {
	marks = r.uvarint()
	why := ledger.Reason(marks &^ (namesTold | namesMissing))
	low := r.varint()
	if why == 0 {
		return ledger.Exactly(low), marks
	}
	high := r.varint()
	if low >= high {
		// Between makes an exact size of one value, which would not come back
		// with its reason.
		r.fail()
		return ledger.Bytes{}, marks
	}
	return ledger.Between(low, high, why), marks
}
