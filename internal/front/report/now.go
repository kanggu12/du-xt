package report

import (
	"cmp"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/now"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// year is as far as a time until full is said in days.
const year = 365 * 24 * time.Hour

// NowComplete reports whether a watch looked at every program and missed no
// event.
func NowComplete(r *now.Result) bool { return r.Refused == 0 && !r.Lost }

// NowTable writes a watch for people: how fast the disk fills, the files that
// grew, and the deleted files that programs still hold.
type NowTable struct {
	W io.Writer
	// Width is the width of the terminal, and Rows how many files to show. 0
	// is no limit.
	Width, Rows int
	// Paint colors the table, for the screen.
	Paint Paint
}

// nowRow is one line of the table of files.
type nowRow struct {
	grew ledger.Bytes
	disk int64
	by   []now.Proc
	// name is the path, and note what is special about it.
	name, note string
}

// Add writes one watch.
func (t NowTable) Add(r *now.Result) {
	a := r.Account()
	grew, took := a.Reported, Ago(r.Took.Round(time.Second))
	where := visible.Text(cmp.Or(r.Disk.Mount, r.Disk.Path))
	if r.Disk.Type != "" {
		where += " (" + visible.Text(r.Disk.Type) + ", " + visible.Text(r.Disk.Source) + ")"
	}
	switch {
	case grew > 0 && r.Took > 0:
		rate := float64(grew) / r.Took.Seconds()
		fmt.Fprintln(t.W, i18n.T("now.grew", where, units.Show(grew), took, units.Show(int64(rate))))
		free := r.After.Free
		switch full := float64(free) / rate; {
		case free <= 0:
		case full > year.Seconds():
			fmt.Fprintln(t.W, i18n.T("now.lasts", units.Show(free)))
		default:
			fmt.Fprintln(t.W, i18n.T("now.full", units.Show(free), Ago(time.Duration(full*float64(time.Second)))))
		}
	case grew < 0:
		fmt.Fprintln(t.W, i18n.T("now.shrank", where, units.Show(-grew), took))
	default:
		fmt.Fprintln(t.W, i18n.T("now.same", where, took))
	}

	if r.After.Free <= 0 {
		fmt.Fprintln(t.W, i18n.T("now.is-full"))
	}
	// The deleted files that are still held have the rows that the files leave, and a
	// third of them at least.
	rows := nowRows(r.Files)
	held, files := len(r.Held), t.Rows
	if t.Rows > 0 {
		if most := max(t.Rows/3, t.Rows-len(rows), 2); held > most+1 {
			held = most
		}
		files = max(t.Rows-held, 3)
	}
	if len(rows) > 0 {
		shown := rows
		if files > 0 && len(rows) > files+1 {
			shown = rows[:files]
		}
		lines := []line{{[]string{i18n.T("col.grew"), i18n.T("col.disk"), i18n.T("col.by")}, i18n.T("col.name"), ""}}
		for _, w := range shown {
			lines = append(lines, line{[]string{change(w.grew), units.Show(w.disk), programs(w.by)}, w.name, w.note})
		}
		fmt.Fprintln(t.W)
		layPainted(t.W, t.Width, []column{{true, 0}, {true, 1}, {false, 2}}, lines, t.Paint)
		if rest := rows[len(shown):]; len(rest) > 0 {
			var sum ledger.Bytes
			for _, w := range rest {
				sum = sum.Plus(w.grew)
			}
			fmt.Fprintln(t.W, t.Paint.on(Note, i18n.T("table.more", Count(int64(len(rest))), change(sum))))
		}
	}
	t.notes(r, a)

	if len(r.Held) > 0 {
		var sum, rest int64
		var lines []line
		for i, f := range r.Held {
			sum += f.Disk
			if i >= held {
				rest += f.Disk
				continue
			}
			name, note := fileName(f)
			lines = append(lines, line{[]string{units.Show(f.Disk), programs(f.By)}, name, note})
		}
		fmt.Fprintln(t.W)
		fmt.Fprintln(t.W, i18n.T("now.held", units.Show(sum)))
		// These have no heads, and their sizes are no growth.
		layPainted(t.W, t.Width, []column{{true, 0}, {false, 1}}, lines, func(p Part, text string) string {
			if p != Note {
				p = Plain
			}
			return t.Paint.on(p, text)
		})
		if n := len(r.Held) - held; n > 0 {
			fmt.Fprintln(t.W, t.Paint.on(Note, i18n.T("table.more", Count(int64(n)), units.Show(rest))))
		}
	}
}

// notes explain the table above them.
func (t NowTable) notes(r *now.Result, a ledger.Account) {
	var lines []string
	found, _ := a.Total().Min()
	most, _ := a.Total().Max()
	switch {
	case a.Reported <= 0:
	// There is nothing above to speak of.
	case len(r.Files) == 0:
		lines = append(lines, i18n.T("now.found-none", units.Show(a.Reported)))
	// Two numbers that read the same tell nobody that a block is missing.
	case found >= a.Reported, units.Show(found) == units.Show(a.Reported):
		lines = append(lines, i18n.T("now.found-all"))
	case most >= a.Reported:
		// The files that are a range can hold the rest.
		lines = append(lines, i18n.T("now.found-some", units.Show(max(found, 0)), units.Show(a.Reported)))
	default:
		lines = append(lines, i18n.T("now.found", units.Show(max(found, 0)), units.Show(a.Reported)))
	}
	// It does so when it commits, every 30 seconds unless it is told otherwise.
	if r.Disk.Type == "btrfs" && found > max(a.Reported, 0) {
		lines = append(lines, i18n.T("now.btrfs"))
	}
	if slices.ContainsFunc(r.Files, func(f now.File) bool { return !isExact(f.Grew) }) {
		lines = append(lines, i18n.T("now.at-least"))
	}
	if r.Gone > 0 {
		lines = append(lines, i18n.TN("now.gone", r.Gone, Count(int64(r.Gone))))
	}
	if r.Refused > 0 {
		lines = append(lines, i18n.TN("now.refused", r.Refused, Count(int64(r.Refused))))
	}
	if r.NoEvents != nil {
		lines = append(lines, i18n.T("now.open-only", r.NoEvents))
	}
	if r.Lost {
		lines = append(lines, i18n.T("now.lost"))
	}
	if len(lines) > 0 {
		fmt.Fprintln(t.W)
	}
	for _, l := range lines {
		fmt.Fprintln(t.W, l)
	}
}

// nowRows turns the files into lines. The small files of a folder where many grew
// are one line: a program that writes thousands of small files fills a disk as
// surely as one that writes a large one.
func nowRows(files []now.File) []nowRow {
	byFolder := map[string][]now.File{}
	for _, f := range files {
		folder := path.Dir(f.Path)
		// Nobody knows where those without a path are.
		if f.Path == "" {
			folder = ""
		}
		// A container's folder is not the one of the same name outside.
		if f.Contained {
			folder += "\x00"
		}
		byFolder[folder] = append(byFolder[folder], f)
	}
	var rows []nowRow
	for _, list := range byFolder {
		// The files come the largest growth first.
		var total int64
		for _, f := range list {
			total += max(least(f.Grew), 0)
		}
		var rest []now.File
		for i, f := range list {
			// A file that grew a quarter of the folder's growth, and a deleted
			// one, has a line of its own.
			if len(list) <= few || f.Deleted || (i < few && least(f.Grew) >= total/4) {
				rows = append(rows, rowOf(f))
			} else {
				rest = append(rest, f)
			}
		}
		if len(rest) == 0 {
			continue
		}
		if len(rest) == 1 {
			rows = append(rows, rowOf(rest[0]))
			continue
		}
		list := rest
		w := nowRow{}
		made := 0
		for _, f := range list {
			w.grew = w.grew.Plus(f.Grew)
			w.disk += f.Disk
			for _, p := range f.By {
				if !slices.ContainsFunc(w.by, func(q now.Proc) bool { return q.PID == p.PID }) {
					w.by = append(w.by, p)
				}
			}
			if f.New {
				made++
			}
		}
		folder := now.File{Contained: list[0].Contained}
		if at := list[0].Path; at != "" {
			folder.Path = strings.TrimSuffix(path.Dir(at), "/") + "/"
		}
		w.name, w.note = fileName(folder)
		w.note += " " + i18n.T("now.files", Count(int64(len(list))), Count(int64(made)))
		rows = append(rows, w)
	}
	slices.SortFunc(rows, func(a, b nowRow) int {
		return cmp.Or(cmp.Compare(least(b.grew), least(a.grew)), cmp.Compare(a.name, b.name))
	})
	return rows
}

// rowOf is the line of one file.
func rowOf(f now.File) nowRow {
	name, note := fileName(f)
	return nowRow{grew: f.Grew, disk: f.Disk, by: f.By, name: name, note: note + mark(f)}
}

// few is how many files of one folder have a line each.
const few = 3

// fileName is a file's path for people, and a note when it leads elsewhere here.
func fileName(f now.File) (name, note string) {
	if f.Contained {
		note = " " + i18n.T("now.contained")
	}
	if f.Path == "" {
		return i18n.T("now.long-path"), note
	}
	return visible.Text(f.Path), note
}

// mark says what is special about a file.
func mark(f now.File) string {
	switch {
	case f.Deleted:
		return " " + i18n.T("now.deleted")
	case f.New:
		return " " + i18n.T("now.new")
	}
	return ""
}

// isExact reports whether a size is known exactly.
func isExact(b ledger.Bytes) bool {
	_, ok := b.Exact()
	return ok
}

// change writes how much a size changed: the least it can be, with ≥ when it may
// be more.
func change(b ledger.Bytes) string {
	n := least(b)
	s := units.Show(n)
	if n < 0 {
		s = "-" + units.Show(-n)
	}
	if !isExact(b) {
		return "≥" + s
	}
	return s
}

// programs names the programs of a file: the first one, and how many more.
func programs(by []now.Proc) string {
	if len(by) == 0 {
		return ""
	}
	s := cmp.Or(visible.Text(by[0].Name), "?") + " " + strconv.Itoa(by[0].PID)
	if len(by) > 1 {
		s += " +" + strconv.Itoa(len(by)-1)
	}
	return s
}

// NowJSON writes a watch as one object on one line.
func NowJSON(w io.Writer, r *now.Result) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "path", r.Disk.Path)
	io.WriteString(w, ",")
	named(w, "mount", r.Disk.Mount)
	fmt.Fprintf(w, `,"type":%s,"source":%s,"complete":%v,"seconds":%s,"used":{"before":%d,"after":%d},"free":%d,"grew":%d,"found":`,
		value(text(r.Disk.Type)), value(text(r.Disk.Source)), NowComplete(r), strconv.FormatFloat(r.Took.Seconds(), 'f', 3, 64),
		r.Before.Used, r.After.Used, r.After.Free, r.After.Used-r.Before.Used)
	w.Write(appendRange(nil, r.Account().Total()))
	fmt.Fprintf(w, `,"refused":%d,"events":%v,"lost":%v,"gone":%d,"files":`, r.Refused, r.NoEvents == nil, r.Lost, r.Gone)
	nowFiles(w, r.Files)
	io.WriteString(w, `,"held":`)
	nowFiles(w, r.Held)
	io.WriteString(w, "}\n")
}

// NowJSONError writes a folder that could not be watched, in the same form.
func NowJSONError(w io.Writer, path string, err error) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "path", path)
	fmt.Fprintf(w, `,"complete":false,"error":%s,"files":[],"held":[]}`+"\n", value(text(i18n.Plain(err))))
}

// nowFiles writes files as a list.
func nowFiles(w io.Writer, files []now.File) {
	io.WriteString(w, "[")
	for i, f := range files {
		if i > 0 {
			io.WriteString(w, ",")
		}
		io.WriteString(w, "{")
		named(w, "path", f.Path)
		line := fmt.Appendf(nil, `,"contained":%v,"new":%v,"deleted":%v,"grew":`, f.Contained, f.New, f.Deleted)
		line = appendRange(line, f.Grew)
		line = fmt.Appendf(line, `,"disk":%d,"by":[`, f.Disk)
		for j, p := range f.By {
			if j > 0 {
				line = append(line, ',')
			}
			line = fmt.Appendf(line, `{"pid":%d,"name":%s}`, p.PID, value(text(p.Name)))
		}
		w.Write(append(line, "]}"...))
	}
	io.WriteString(w, "]")
}
