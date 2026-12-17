package report

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/machine/files"
)

// Stays is why one that was asked for cannot be deleted, for people.
func Stays(it *remove.Item) string {
	if errors.Is(it.Err, remove.ErrInUse) {
		return i18n.T("delete.in-use", visible.Text(it.Where), Opened(it.Programs))
	}
	return Reason(it.Err, it.Where)
}

// Reason is why something cannot be deleted, for people. where is the place that is the
// reason, when it is not the thing itself.
func Reason(err error, where string) string {
	var at *fs.PathError
	var seen *remove.SeenError
	switch {
	// Mounted by the time it was to be deleted.
	case errors.As(err, &seen):
		return Stays(&remove.Item{Err: seen.Err, Where: seen.Where, Programs: seen.Programs})
	case errors.Is(err, remove.ErrSystem):
		return i18n.T("delete.system")
	case errors.Is(err, remove.ErrHome):
		return i18n.T("delete.home")
	case errors.Is(err, remove.ErrShown):
		return i18n.T("delete.shown", visible.Text(where))
	case errors.Is(err, remove.ErrUnlisted):
		return i18n.T("delete.unlisted")
	case errors.Is(err, files.ErrMounted) && where != "":
		return i18n.T("delete.mounted-in", visible.Text(where))
	case errors.Is(err, files.ErrMounted):
		return i18n.T("delete.mounted")
	case errors.Is(err, files.ErrNoName):
		return i18n.T("delete.no-name")
	case errors.Is(err, files.ErrAnother):
		return i18n.T("delete.another")
	case errors.Is(err, files.ErrFilling):
		return i18n.T("delete.filling")
	case errors.Is(err, files.ErrMoved):
		return i18n.T("delete.moved")
	case errors.Is(err, files.ErrHidden):
		return i18n.T("delete.hidden")
	// The folder that has it is, and the path says which.
	case errors.As(err, &at) && errors.Is(at.Err, files.ErrFixed):
		return i18n.T("delete.fixed-in", visible.Text(at.Path))
	case errors.Is(err, files.ErrFixed):
		return i18n.T("delete.fixed")
	// Who may delete a name is up to the folder that has it.
	case errors.As(err, &at) && at.Op == "write":
		return i18n.T("problem.write", visible.Text(at.Path), at.Err)
	case errors.As(err, &at):
		return at.Err.Error()
	}
	return err.Error()
}

// When says how long ago something was written to, and nothing where that is not known.
func When(written, now time.Time) string {
	if written.IsZero() {
		return "?"
	}
	// A clock that was set back makes files of tomorrow.
	if age := now.Sub(written); age >= time.Second {
		return i18n.T("delete.ago", Ago(age))
	}
	return i18n.T("delete.just-now")
}

// Opened names the programs that have files open: the first one, and how many more.
func Opened(by []remove.Program) string {
	if len(by) == 0 {
		return ""
	}
	s := cmp.Or(visible.Text(by[0].Name), "?")
	// A disk whose content is a file is no program.
	if by[0].PID > 0 {
		s += " " + strconv.Itoa(by[0].PID)
	}
	if len(by) > 1 {
		s += " +" + strconv.Itoa(len(by)-1)
	}
	return s
}

// ItemName is the path of one that is to be deleted. The end says what it is.
func ItemName(it *remove.Item) string {
	name := visible.Exact(it.Path)
	switch it.Kind {
	case remove.Folder:
		if it.Err == nil {
			name += "/"
		}
	case remove.Link:
		name += " " + i18n.T("delete.link")
	}
	return name
}

// Fixed says how much in one that goes cannot be deleted, and where.
func Fixed(it *remove.Item) string {
	return i18n.TN("delete.stay-in", it.Fixed, Count(int64(it.Fixed)), visible.Text(it.FixedAt))
}

// Freed is what comes back when one is deleted alone. Where something in it stays, it is less
// than what was measured.
func Freed(it *remove.Item) string {
	if it.Part() {
		return "≤" + units.Show(leastOf(it.Sizes.Freed.Min()))
	}
	return Size(it.Sizes.Freed)
}

// RemoveTable writes for people what is to be deleted, and then what was.
type RemoveTable struct {
	W io.Writer
	// Width is the width of the terminal, or 0.
	Width int
	// Few is how many of those that stay are listed one by one, or 0 for all.
	Few int
	// Screen is set where there is no option to list them all.
	Screen bool
}

// Plan writes what will be deleted and what cannot be.
func (t RemoveTable) Plan(p *remove.Plan) {
	going := p.Going()
	if len(going) > 0 {
		lines := []line{{[]string{i18n.T("col.disk"), i18n.T("col.freed"), i18n.T("col.inodes"), i18n.T("col.last")}, i18n.T("col.name"), ""}}
		least := false
		for _, it := range going {
			s := it.Sizes
			items := Count(leastOf(s.Inodes.Min()))
			if !isExact(s.Inodes) {
				items = "≥" + items
			}
			note := ""
			if by := Opened(it.Programs); by != "" {
				note = " " + i18n.T("delete.open", by)
			}
			least = least || !isExact(s.Disk) || !isExact(s.Inodes)
			lines = append(lines, line{[]string{Size(s.Disk), Freed(it), items, When(it.Written, p.At)}, ItemName(it), note})
		}
		layWhole(t.W, t.Width, []column{{true, 0}, {true, 1}, {true, 3}, {false, 2}}, lines)
		if least {
			fmt.Fprintln(t.W, i18n.T("table.at-least"))
		}
	}
	unread, alone := 0, ledger.Bytes{}
	for _, it := range p.Items {
		unread += it.Unread
		if it.Goes() {
			alone = alone.Plus(it.Sizes.Freed)
		}
		switch it.In {
		case "":
		case it.Path:
			fmt.Fprintln(t.W, i18n.T("delete.twice", visible.Exact(it.Path)))
		default:
			fmt.Fprintln(t.W, i18n.T("delete.with", visible.Exact(it.Path), visible.Exact(it.In)))
		}
	}
	// The column does not add up to the sum below then.
	if alone != p.Freed() {
		fmt.Fprintln(t.W, i18n.T("delete.together"))
	}
	if unread > 0 {
		fmt.Fprintln(t.W, i18n.TN("delete.unread", unread, Count(int64(unread))))
	}
	for _, it := range going {
		if it.Fixed > 0 {
			fmt.Fprintln(t.W, Fixed(it))
		}
	}
	if p.Unseen > 0 && len(going) > 0 {
		fmt.Fprintln(t.W, i18n.TN("now.refused", p.Unseen, Count(int64(p.Unseen))))
	}
	t.staying(p, len(going) > 0)
	if len(going) == 0 {
		return
	}
	fmt.Fprintln(t.W)
	for _, d := range p.Disks {
		if back, most := d.Back(); back.Why() != 0 || leastOf(back.Min()) > 0 || len(p.Disks) == 1 {
			at, free, size := visible.Text(cmp.Or(d.Mount, d.Path)), units.Show(d.Before.Free), units.Show(d.Before.Size)
			line := i18n.T("delete.disk", at, free, size, Size(back))
			if most {
				line = i18n.T("delete.disk-most", at, free, size, Size(back))
			}
			fmt.Fprintln(t.W, line)
		}
	}
}

// staying lists what cannot be deleted.
func (t RemoveTable) staying(p *remove.Plan, apart bool) {
	list := p.Staying()
	if len(list) == 0 {
		return
	}
	if apart {
		fmt.Fprintln(t.W)
	}
	fmt.Fprintln(t.W, i18n.T("delete.refused"))
	for _, it := range list {
		path := it.Path
		// An empty one was asked for, as by a variable that is not set.
		if path == "" {
			path = "''"
		}
		fmt.Fprintf(t.W, "  %s: %s\n", visible.Exact(path), Stays(it))
	}
}

// Result writes what was deleted, and what is left.
func (t RemoveTable) Result(p *remove.Plan, r *remove.Result) {
	fmt.Fprintln(t.W, i18n.TN("delete.deleted", int(r.Items), Count(r.Items), units.Show(r.Disk), brief(r.Took)))
	if r.Stopped {
		fmt.Fprintln(t.W, i18n.T("delete.stopped"))
	}
	for _, d := range p.Disks {
		// On a large disk both can read the same.
		at, before, now := visible.Text(cmp.Or(d.Mount, d.Path)), units.Show(d.Before.Free), units.Show(d.After.Free)
		if before == now {
			fmt.Fprintln(t.W, i18n.T("delete.free-now", at, now))
		} else {
			fmt.Fprintln(t.W, i18n.T("delete.now-free", at, before, now))
		}
	}
	if !t.Screen {
		t.held(r)
		// Last, as that is next to the prompt.
		t.left(r)
		return
	}
	// A screen starts at the first line, so what there is to know comes before the names of what
	// is gone. A command has those in the list above it still.
	t.left(r)
	t.held(r)
	if len(r.Gone) == 0 {
		return
	}
	fmt.Fprintln(t.W)
	fmt.Fprintln(t.W, i18n.T("delete.gone"))
	for i, it := range r.Gone {
		if t.Few > 0 && i == t.Few && len(r.Gone) > t.Few+1 {
			fmt.Fprintln(t.W, "  "+i18n.T("problem.lost", Count(int64(len(r.Gone)-i))))
			break
		}
		fmt.Fprintln(t.W, "  "+ItemName(it))
	}
}

// held lists the deleted files that programs hold open, whose space comes back later.
func (t RemoveTable) held(r *remove.Result) {
	if len(r.Held) == 0 {
		return
	}
	var sum, rest int64
	var lines []line
	for i, h := range r.Held {
		sum += h.Disk
		if t.Few > 0 && i >= t.Few && len(r.Held) > t.Few+1 {
			rest += h.Disk
			continue
		}
		lines = append(lines, line{[]string{units.Show(h.Disk), Opened(h.By)}, visible.Text(h.Path), ""})
	}
	fmt.Fprintln(t.W)
	fmt.Fprintln(t.W, i18n.T("now.held", units.Show(sum)))
	layWhole(t.W, t.Width, []column{{true, 0}, {false, 1}}, lines)
	if n := len(r.Held) - len(lines); n > 0 {
		fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(n)), units.Show(rest)))
	}
}

// left lists what could not be deleted.
func (t RemoveTable) left(r *remove.Result) {
	if len(r.Left) == 0 {
		return
	}
	list := r.Left
	if t.Few > 0 && len(list) > t.Few+1 {
		list = list[:t.Few]
	}
	fmt.Fprintln(t.W)
	fmt.Fprintln(t.W, i18n.T("delete.left"))
	for _, l := range list {
		fmt.Fprintf(t.W, "  %s: %s\n", visible.Exact(l.Path), Reason(l.Err, ""))
	}
	// No word of --errors: nobody should delete once more for a list.
	if rest := int64(len(r.Left) - len(list) + r.More); rest > 0 {
		fmt.Fprintln(t.W, i18n.T("problem.lost", Count(rest)))
	}
}

// leastOf is an end of a size, and 0 for one that is open.
func leastOf(n int64, ok bool) int64 {
	if !ok {
		return 0
	}
	return n
}

// kinds are the words of the JSON for what an item is.
var kinds = map[remove.Kind]string{remove.Folder: "folder", remove.File: "file", remove.Link: "link"}

// RemoveJSON writes a plan and how it went as one object on one line. r is nil where nothing
// was deleted.
func RemoveJSON(w io.Writer, p *remove.Plan, dry bool, r *remove.Result) {
	whole := len(p.Staying()) == 0 && !slices.ContainsFunc(p.Items, (*remove.Item).Part) && (dry || r != nil && r.Whole())
	fmt.Fprintf(w, `{"schema":%d,"dry_run":%v,"complete":%v,"items":[`, schema, dry, whole)
	for i, it := range p.Items {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "given", it.Given)
		io.WriteString(w, ",")
		named(w, "path", it.Path)
		switch {
		case it.Err != nil:
			fmt.Fprintf(w, `,"error":%s`, value(text(it.Err.Error())))
			if it.Where != "" {
				io.WriteString(w, ",")
				named(w, "where", it.Where)
			}
			if len(it.Programs) > 0 {
				w.Write(appendPrograms([]byte(`,"programs":`), it.Programs))
			}
		case it.In != "":
			io.WriteString(w, ",")
			named(w, "in", it.In)
		default:
			line := fmt.Appendf(nil, `,"kind":%q,"disk":`, kinds[it.Kind])
			line = appendRange(line, it.Sizes.Disk)
			line = appendRange(append(line, `,"apparent":`...), it.Sizes.Apparent)
			line = appendRange(append(line, `,"freed":`...), it.Sizes.Freed)
			line = appendRange(append(line, `,"inodes":`...), it.Sizes.Inodes)
			if !it.Written.IsZero() {
				line = fmt.Appendf(line, `,"written":%q`, it.Written.Format(time.RFC3339))
			}
			w.Write(fmt.Appendf(line, `,"unread":%d,"fixed":%d,`, it.Unread, it.Fixed))
			if it.Fixed > 0 {
				named(w, "fixed_at", it.FixedAt)
				io.WriteString(w, ",")
			}
			w.Write(appendPrograms([]byte(`"programs":`), it.Programs))
		}
		io.WriteString(w, "}")
	}
	back, most := p.Back()
	w.Write(appendRange([]byte(`],"freed":`), back))
	fmt.Fprintf(w, `,"at_most":%v,"unseen":%d,"disks":[`, most, p.Unseen)
	for i, d := range p.Disks {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "mount", cmp.Or(d.Mount, d.Path))
		back, most := d.Back()
		w.Write(appendRange([]byte(`,"freed":`), back))
		fmt.Fprintf(w, `,"at_most":%v,"free":{"before":%d`, most, d.Before.Free)
		if r != nil {
			fmt.Fprintf(w, `,"after":%d`, d.After.Free)
		}
		io.WriteString(w, "}}")
	}
	io.WriteString(w, `],"deleted":`)
	if r == nil {
		io.WriteString(w, "null}\n")
		return
	}
	fmt.Fprintf(w, `{"inodes":%d,"disk":%d,"seconds":%s,"stopped":%v,"left":[`, r.Items, r.Disk, strconv.FormatFloat(r.Took.Seconds(), 'f', 3, 64), r.Stopped)
	for i, l := range r.Left {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "path", l.Path)
		fmt.Fprintf(w, `,"error":%s}`, value(text(l.Err.Error())))
	}
	fmt.Fprintf(w, `],"left_more":%d,"held":[`, r.More)
	for i, h := range r.Held {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "path", h.Path)
		w.Write(append(appendPrograms(fmt.Appendf(nil, `,"disk":%d,"by":`, h.Disk), h.By), '}'))
	}
	io.WriteString(w, "]}}\n")
}

// RemoveJSONError writes that nothing could be looked at, in the same form.
func RemoveJSONError(w io.Writer, dry bool, err error) {
	fmt.Fprintf(w, `{"schema":%d,"dry_run":%v,"complete":false,"error":%s,"items":[],"deleted":null}`+"\n", schema, dry, value(text(i18n.Plain(err))))
}

// appendPrograms adds programs as a list.
func appendPrograms(to []byte, by []remove.Program) []byte {
	to = append(to, '[')
	for i, p := range by {
		if i > 0 {
			to = append(to, ',')
		}
		to = fmt.Appendf(to, `{"pid":%d,"name":%s,"files":%d}`, p.PID, value(text(p.Name)), p.Files)
	}
	return append(to, ']')
}
