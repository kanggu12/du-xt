package report

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// Compared is two scans of a folder and what changed between them, for `duxt
// diff`.
type Compared struct {
	// Path is the folder as it was given.
	Path string
	// Before and After say what the two scans were. AfterNow is set when the
	// later one was made by the command, at Now.
	Before, After snap.Header
	AfterNow      bool
	Now           time.Time
	// Passed is when a newer saved scan was made that was passed over because
	// it was stopped before its end, or the zero time. PassedDamaged is set when
	// it could not be read instead.
	Passed        time.Time
	PassedDamaged bool
	// Changes are the folders that differ, sorted as snap.Compare sorts them.
	Changes []snap.Change
}

// DiffComplete reports whether both scans read everything.
func DiffComplete(c *Compared) bool { return c.Before.Complete && c.After.Complete }

// DiffTable writes what changed for people: the folder, then the folders in it
// that changed, the most first.
type DiffTable struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many folders to show. 0
	// is no limit.
	Width, Rows int
}

// Add writes one comparison.
func (t DiffTable) Add(c *Compared) {
	at := c.Before.At.Local()
	if c.AfterNow {
		fmt.Fprintln(t.W, i18n.T("diff.since", at.Format("2006-01-02 15:04"), Ago(c.Now.Sub(at))))
	} else {
		fmt.Fprintln(t.W, i18n.T("diff.between", at.Format("2006-01-02 15:04"), c.After.At.Local().Format("2006-01-02 15:04")))
	}
	if len(c.Changes) == 0 {
		if DiffComplete(c) {
			fmt.Fprintln(t.W, i18n.T("diff.nothing", visible.Text(c.Path)))
		} else {
			fmt.Fprintln(t.W, i18n.T("diff.nothing-read", visible.Text(c.Path)))
		}
		t.notes(c)
		return
	}
	k := index(c.Changes)
	// The later scan is the folder now, or another saved one.
	later := i18n.T("col.after")
	if c.AfterNow {
		later = i18n.T("col.now")
	}
	lines := []line{{[]string{i18n.T("col.before"), later, i18n.T("col.change")}, i18n.T("col.name"), ""}}
	if top, ok := k.at(""); ok {
		lines = append(lines, line{[]string{sizeIf(top.Before.Disk, top.Was), sizeIf(top.After.Disk, top.Is), changed(top)}, visible.Text(c.Path), ""})
	}
	rows := k.rows()
	shown := rows
	if t.Rows > 0 && len(rows) > t.Rows+1 {
		shown = rows[:t.Rows]
	}
	for _, i := range shown {
		end, name := k.deepest(i)
		ch := c.Changes[end]
		lines = append(lines, line{[]string{sizeIf(ch.Before.Disk, ch.Was), sizeIf(ch.After.Disk, ch.Is), changed(ch)}, name, state(ch)})
	}
	lay(t.W, t.Width, []column{{true, 1}, {true, 2}, {true, 0}}, lines)
	if rest := rows[len(shown):]; len(rest) > 0 {
		// The two sizes of all of them, as one folder. A folder that moved into another
		// row is in that row's sizes already.
		var sum snap.Change
		moved := 0
		for _, i := range rest {
			if k.within(i) {
				moved++
				continue
			}
			sum.Before.Disk = sum.Before.Disk.Plus(c.Changes[i].Before.Disk)
			sum.After.Disk = sum.After.Disk.Plus(c.Changes[i].After.Disk)
		}
		// When they all are, they are told as moved: no size of 0 next to them.
		if moved == len(rest) {
			fmt.Fprintln(t.W, i18n.T("table.more-moved", Count(int64(len(rest)))))
		} else {
			fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest))), changed(sum)))
		}
	}
	t.notes(c)
}

// notes explain the table above them.
func (t DiffTable) notes(c *Compared) {
	// A folder that was mounted elsewhere, or another one by mistake.
	if c.Before.Top != c.After.Top {
		fmt.Fprintln(t.W, i18n.T("diff.tops", visible.Text(c.Before.Top), visible.Text(c.After.Top)))
	}
	switch at := c.Passed.Local().Format("2006-01-02 15:04"); {
	case c.Passed.IsZero():
	case c.PassedDamaged:
		fmt.Fprintln(t.W, i18n.T("diff.passed-damaged", at))
	default:
		fmt.Fprintln(t.W, i18n.T("diff.passed", at))
	}
	if !c.Before.Options.Equal(c.After.Options) {
		fmt.Fprintln(t.W, i18n.T("diff.options", options(c.Before.Options, c.After.Options), options(c.After.Options, c.Before.Options)))
	}
	switch {
	// There is no number that a mark could be on.
	case len(c.Changes) == 0:
	// Only the later scan missed a part: every mark in the table is ≥.
	case c.Before.Complete && !c.After.Complete:
		fmt.Fprintln(t.W, i18n.T("table.at-least"))
	case !DiffComplete(c):
		fmt.Fprintln(t.W, i18n.T("diff.open"))
	}
}

// options writes the options of a scan that change what it counts, as on the
// command line. Those of another one can be the same words, for another path.
func options(o, other snap.Options) string {
	var words []string
	if o.OneFilesystem {
		words = append(words, "-x")
	}
	for _, p := range o.Exclude {
		words = append(words, "--exclude="+strconv.Quote(p))
	}
	if len(words) == 0 {
		return i18n.T("diff.no-options")
	}
	text := visible.Text(strings.Join(words, " "))
	if other.As = o.As; o.Equal(other) {
		return i18n.T("diff.options-for", text, strconv.Quote(visible.Text(o.As)))
	}
	return text
}

// sizeIf is a folder's size in a scan, or a dash when it was not there.
func sizeIf(b ledger.Bytes, there bool) string {
	if !there {
		return "-"
	}
	return Size(b)
}

// changed writes the change of a folder between what the two scans measured, with
// its sign. A mark says which way the true change can be off: a part that the
// later scan missed can only add to it (≥), one that the earlier scan missed only
// take from it (≤), and with both it can be either (~).
func changed(c snap.Change) string {
	n := c.Measured()
	s := units.Show(max(n, -n))
	switch {
	case n > 0:
		s = "+" + s
	case n < 0:
		s = "-" + s
	}
	switch before, after := isExact(c.Before.Disk), isExact(c.After.Disk); {
	case before && after:
		return s
	case before:
		return "≥" + s
	case after:
		return "≤" + s
	}
	return "~" + s
}

// state says what happened to a folder besides its size.
func state(c snap.Change) string {
	switch {
	case c.From != nil:
		return " " + i18n.T("diff.moved", visible.Text(string(c.From))+"/")
	case !c.Was:
		return " " + i18n.T("diff.new")
	case !c.Is:
		return " " + i18n.T("diff.gone")
	}
	return ""
}

// changeIndex finds the changes by path, and the changes in each folder, the
// largest first.
type changeIndex struct {
	changes []snap.Change
	byPath  map[string]int
	kids    map[string][]int
}

// index builds a changeIndex.
func index(changes []snap.Change) changeIndex {
	k := changeIndex{changes: changes, byPath: map[string]int{}, kids: map[string][]int{}}
	for i, c := range changes {
		path := string(c.Path)
		k.byPath[path] = i
		if path == "" {
			continue
		}
		in := string(parent(c.Path))
		k.kids[in] = append(k.kids[in], i)
	}
	for _, list := range k.kids {
		k.order(list)
	}
	return k
}

// order sorts changes the most first, and then by path.
func (k changeIndex) order(list []int) {
	slices.SortFunc(list, func(a, b int) int {
		ga, gb := brought(k.changes[a]), brought(k.changes[b])
		return cmp.Or(cmp.Compare(max(gb, -gb), max(ga, -ga)), bytes.Compare(k.changes[a].Path, k.changes[b].Path))
	})
}

// within reports whether a change is in a folder below the top that changed as well,
// right above it or further up.
func (k changeIndex) within(i int) bool {
	for in := parent(k.changes[i].Path); len(in) > 0; in = parent(in) {
		if _, ok := k.byPath[string(in)]; ok {
			return true
		}
	}
	return false
}

// rows are the changes that the table has a row for, the most first: those in no folder
// that changed, as a folder whose name changed in one that did not, and a folder that
// moved, wherever it is, unless a row ends at it already.
func (k changeIndex) rows() []int {
	var rows []int
	for i, c := range k.changes {
		if len(c.Path) > 0 && !k.within(i) {
			rows = append(rows, i)
		}
	}
	ends := map[int]bool{}
	for _, i := range rows {
		end, _ := k.deepest(i)
		ends[end] = true
	}
	for i, c := range k.changes {
		if c.From != nil && !ends[i] && k.within(i) {
			rows = append(rows, i)
		}
	}
	k.order(rows)
	return rows
}

// brought is how much a folder changed the one it is in: its own change, and for one
// that moved there from another folder, its whole size. It did not grow by that, and
// the folder it is in did.
func brought(c snap.Change) int64 {
	if c.From != nil && !bytes.Equal(parent(c.From), parent(c.Path)) {
		return least(c.After.Disk)
	}
	return c.Measured()
}

// parent is the path of the folder that a path is in, "" for the top.
func parent(path []byte) []byte { return path[:max(bytes.LastIndexByte(path, '/'), 0)] }

// at is the change of a path.
func (k changeIndex) at(path string) (snap.Change, bool) {
	i, ok := k.byPath[path]
	if !ok {
		return snap.Change{}, false
	}
	return k.changes[i], true
}

// deepest follows a folder down while one folder in it holds nearly all of its
// change, as GrewTable does, and returns that one with the path to it.
func (k changeIndex) deepest(i int) (end int, name string) {
	// The whole path from the top: a row can begin further down.
	name = visible.Text(string(k.changes[i].Path)) + "/"
	// Against where the row began, as tree.Deepest: a tenth lost at each step
	// would add up.
	whole := k.changes[i].Measured()
	tenth := max(whole, -whole) / 10
	// What the other folders passed on the way changed, up or down. Space freed in
	// one and taken in another can add up to little, and the row would hide both.
	var others int64
	for {
		c := k.changes[i]
		// A folder that came or went, or moved, is the news itself.
		if !c.Was || !c.Is || c.From != nil {
			return i, name
		}
		kids := k.kids[string(c.Path)]
		if len(kids) == 0 || whole == 0 {
			return i, name
		}
		most := brought(k.changes[kids[0]])
		for _, j := range kids[1:] {
			g := brought(k.changes[j])
			others += max(g, -g)
		}
		// The one folder has to change it to within a tenth, and the rest
		// together by less than a tenth.
		if d := whole - most; max(d, -d) > tenth || others > tenth {
			return i, name
		}
		i = kids[0]
		kid := string(k.changes[i].Path)
		name += visible.Text(kid[strings.LastIndexByte(kid, '/')+1:]) + "/"
	}
}

// DiffJSON writes a comparison as one object on one line.
func DiffJSON(w io.Writer, c *Compared) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", c.Path)
	fmt.Fprintf(w, `,"complete":%v`, DiffComplete(c))
	for _, side := range []struct {
		name string
		h    snap.Header
	}{{"before", c.Before}, {"after", c.After}} {
		fmt.Fprintf(w, `,%q:{`, side.name)
		// The two can be of different folders.
		named(w, "top", side.h.Top)
		fmt.Fprintf(w, `,"at":%q,"complete":%v}`, side.h.At.Format(time.RFC3339Nano), side.h.Complete)
	}
	io.WriteString(w, `,"folders":[`)
	for i, ch := range c.Changes {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "path", cmp.Or(string(ch.Path), "."))
		if ch.From != nil {
			io.WriteString(w, ",")
			named(w, "from", string(ch.From))
		}
		line := fmt.Appendf(nil, `,"was":%v,"is":%v,"before":`, ch.Was, ch.Is)
		line = appendSizes(line, ch.Before)
		line = appendSizes(append(line, `,"after":`...), ch.After)
		line = appendRange(append(line, `,"grew":`...), ch.Grew())
		w.Write(append(line, '}'))
	}
	io.WriteString(w, "]}\n")
}

// appendSizes adds the four sizes of a folder as an object.
func appendSizes(to []byte, s tree.Sizes) []byte {
	to = appendRange(append(to, `{"disk":`...), s.Disk)
	to = appendRange(append(to, `,"apparent":`...), s.Apparent)
	to = appendRange(append(to, `,"freed":`...), s.Freed)
	to = appendRange(append(to, `,"inodes":`...), s.Inodes)
	return append(to, '}')
}

// DiffCSV writes the folders that changed as rows, with the space on disk. The
// change is the one between the two sizes in the row.
func DiffCSV(w io.Writer, c *Compared) {
	out := csv.NewWriter(w)
	out.Write([]string{"path", "path_base64", "before", "after", "change", "state", "from", "at_least_because", "from_base64"})
	for _, ch := range c.Changes {
		path, raw := scan.Join(c.Path, string(ch.Path)), ""
		if !valid(path) {
			raw = base64.StdEncoding.EncodeToString([]byte(path))
		}
		num := func(b ledger.Bytes, there bool) string {
			if !there {
				return ""
			}
			return strconv.FormatInt(least(b), 10)
		}
		what := "changed"
		switch {
		case ch.From != nil:
			what = "moved"
		case !ch.Was:
			what = "new"
		case !ch.Is:
			what = "gone"
		}
		from, rawFrom := "", ""
		if ch.From != nil {
			old := scan.Join(c.Path, string(ch.From))
			if from = text(old); !valid(old) {
				rawFrom = base64.StdEncoding.EncodeToString([]byte(old))
			}
		}
		why := ch.Before.Disk.Why() | ch.After.Disk.Why()
		out.Write([]string{text(path), raw, num(ch.Before.Disk, ch.Was), num(ch.After.Disk, ch.Is), strconv.FormatInt(ch.Measured(), 10), what, from, strings.Join(why.Names(), " "), rawFrom})
	}
	out.Flush()
}
