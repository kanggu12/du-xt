package report

import (
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// Owned is what each owner or group has in a folder, for `duxt by`.
type Owned struct {
	Result *scan.Result
	// Group is set when the list is of groups.
	Group bool
	// List is the scan's tree.Owners, and Names the names of their numbers.
	List  []tree.Owned
	Names map[uint32]string
}

// name is an owner's name, or its number when it has none.
func (o *Owned) name(id uint32) string {
	if n, ok := o.Names[id]; ok {
		return visible.Text(n)
	}
	return strconv.FormatUint(uint64(id), 10)
}

// OwnedTable writes what each owner has for people: the folder, then each owner,
// the most first.
type OwnedTable struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many owners to show. 0 is
	// no limit.
	Width, Rows int
}

// Add writes one folder.
func (t OwnedTable) Add(o *Owned) {
	top := o.Result.Tree.Sizes(tree.Top)
	head := i18n.T("col.owner")
	if o.Group {
		head = i18n.T("col.group")
	}
	lines := []line{
		{[]string{i18n.T("col.disk"), i18n.T("col.apparent"), "", i18n.T("col.inodes"), "", ""}, head, ""},
		entry(top, 0, 0, visible.Text(o.Result.Path)),
	}
	shown := o.List
	// A single owner is not worth a line that says it was left out.
	if t.Rows > 0 && len(shown) > t.Rows+1 {
		shown = shown[:t.Rows]
	}
	whole := least(top.Disk)
	for _, w := range shown {
		s := tree.Sizes{Disk: w.Disk, Apparent: w.Apparent, Inodes: w.Inodes}
		lines = append(lines, entry(s, least(w.Disk), whole, o.name(w.ID)))
	}
	// What an owner's files free when they go is not added up.
	columns := entryColumns()
	lay(t.W, t.Width, without(freedColumn, columns, lines), lines)
	if rest := o.List[len(shown):]; len(rest) > 0 {
		var sum ledger.Bytes
		for _, w := range rest {
			sum = sum.Plus(w.Disk)
		}
		fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest))), Size(sum)))
	}
	leastNotes(t.W, o.Result)
}

// OwnedJSONError writes a folder that could not be measured, in the same form.
func OwnedJSONError(w io.Writer, path string, group bool, err error) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", path)
	by := "owner"
	if group {
		by = "group"
	}
	fmt.Fprintf(w, `,"complete":false,"error":%s,"by":%q,"owners":[]}`+"\n", value(text(i18n.Plain(err))), by)
}

// OwnedJSON writes one folder as one object on one line.
func OwnedJSON(w io.Writer, o *Owned) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", o.Result.Path)
	by := "owner"
	if o.Group {
		by = "group"
	}
	fmt.Fprintf(w, `,"complete":%v,"by":%q,"owners":[`, Complete(o.Result), by)
	for i, own := range o.List {
		if i > 0 {
			io.WriteString(w, ",")
		}
		fmt.Fprintf(w, `{"id":%d,"name":`, own.ID)
		if n, ok := o.Names[own.ID]; ok {
			w.Write(value(text(n)))
		} else {
			io.WriteString(w, "null")
		}
		line := appendRange([]byte(`,"disk":`), own.Disk)
		line = appendRange(append(line, `,"apparent":`...), own.Apparent)
		line = appendRange(append(line, `,"inodes":`...), own.Inodes)
		w.Write(append(line, '}'))
	}
	io.WriteString(w, "]}\n")
}

// OwnedCSV writes the header once, and each owner of the folders given as a row.
type OwnedCSV struct{ w *csv.Writer }

// NewOwnedCSV writes the header.
func NewOwnedCSV(w io.Writer) OwnedCSV {
	c := OwnedCSV{csv.NewWriter(w)}
	c.w.Write([]string{"path", "path_base64", "id", "name", "disk", "apparent", "inodes", "at_least_because"})
	c.w.Flush()
	return c
}

// Add writes the owners of one folder.
func (c OwnedCSV) Add(o *Owned) {
	path, raw := o.Result.Path, ""
	if !valid(path) {
		raw = base64.StdEncoding.EncodeToString([]byte(path))
	}
	for _, own := range o.List {
		num := func(b ledger.Bytes) string { return strconv.FormatInt(least(b), 10) }
		why := own.Disk.Why() | own.Apparent.Why() | own.Inodes.Why()
		c.w.Write([]string{text(path), raw, strconv.FormatUint(uint64(own.ID), 10), text(o.Names[own.ID]), num(own.Disk), num(own.Apparent), num(own.Inodes), strings.Join(why.Names(), " ")})
	}
	c.w.Flush()
}
