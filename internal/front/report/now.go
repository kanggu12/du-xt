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

	"github.com/charmbracelet/x/ansi"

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
}

// nowRow is one line of the table of files.
type nowRow struct {
	grew ledger.Bytes
	disk int64
	by   []now.Proc
	// name is the path, with what is special about it.
	name string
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

	rows := nowRows(r.Files)
	if len(rows) > 0 {
		shown := rows
		if t.Rows > 0 && len(rows) > t.Rows+1 {
			shown = rows[:t.Rows]
		}
		cells := [][]string{{i18n.T("col.grew"), i18n.T("col.disk"), i18n.T("col.by"), i18n.T("col.name")}}
		for _, w := range shown {
			cells = append(cells, []string{change(w.grew), units.Show(w.disk), programs(w.by), w.name})
		}
		fmt.Fprintln(t.W)
		t.table(cells, 2)
		if rest := rows[len(shown):]; len(rest) > 0 {
			var sum ledger.Bytes
			for _, w := range rest {
				sum = sum.Plus(w.grew)
			}
			fmt.Fprintln(t.W, i18n.T("table.more", Count(int64(len(rest))), change(sum)))
		}
	}
	t.notes(r, a)

	if len(r.Held) > 0 {
		var sum int64
		cells := [][]string{}
		for _, f := range r.Held {
			sum += f.Disk
			cells = append(cells, []string{units.Show(f.Disk), programs(f.By), fileName(f)})
		}
		if t.Rows > 0 && len(cells) > t.Rows+1 {
			cells = cells[:t.Rows]
		}
		fmt.Fprintln(t.W)
		fmt.Fprintln(t.W, i18n.T("now.held", units.Show(sum)))
		t.table(cells, 1)
	}
}

// notes explain the table above them.
func (t NowTable) notes(r *now.Result, a ledger.Account) {
	var lines []string
	found, _ := a.Total().Min()
	most, _ := a.Total().Max()
	switch {
	case a.Reported <= 0:
	case found >= a.Reported:
		lines = append(lines, i18n.T("now.found-all"))
	case most >= a.Reported:
		// The files that are a range can hold the rest.
		lines = append(lines, i18n.T("now.found-some", units.Show(max(found, 0)), units.Show(a.Reported)))
	default:
		lines = append(lines, i18n.T("now.found", units.Show(max(found, 0)), units.Show(a.Reported)))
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

// table writes rows whose last cell is a path, and whose first numbers cells are
// sizes. A path too long for the terminal loses its middle: its end names the
// file.
func (t NowTable) table(cells [][]string, numbers int) {
	if t.Width > 0 {
		lead := make([][]string, len(cells))
		for i, row := range cells {
			lead[i] = row[:len(row)-1]
		}
		room := t.Width - width(lead)
		for _, row := range cells {
			row[len(row)-1] = middle(row[len(row)-1], room)
		}
	}
	columns(t.W, 0, cells, func(i int) bool { return i < numbers })
}

// middle cuts the middle out of a text to fit width, and keeps more of its end.
func middle(s string, width int) string {
	w := ansi.StringWidth(s)
	if w <= width {
		return s
	}
	if width < 8 {
		return ansi.Truncate(s, max(width, 1), "…")
	}
	head := width / 3
	return ansi.Truncate(s, head, "") + "…" + ansi.TruncateLeft(s, w-(width-head-1), "")
}

// nowRows turns the files into lines. The small files of a folder where many grew
// are one line: a program that writes thousands of small files fills a disk as
// surely as one that writes a large one.
func nowRows(files []now.File) []nowRow {
	byFolder := map[string][]now.File{}
	for _, f := range files {
		folder := path.Dir(f.Path)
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
				rows = append(rows, nowRow{grew: f.Grew, disk: f.Disk, by: f.By, name: fileName(f) + mark(f)})
			} else {
				rest = append(rest, f)
			}
		}
		if len(rest) == 0 {
			continue
		}
		if len(rest) == 1 {
			f := rest[0]
			rows = append(rows, nowRow{grew: f.Grew, disk: f.Disk, by: f.By, name: fileName(f) + mark(f)})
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
		folder := now.File{Path: strings.TrimSuffix(path.Dir(list[0].Path), "/") + "/", Contained: list[0].Contained}
		w.name = fileName(folder) + " " + i18n.T("now.files", Count(int64(len(list))), Count(int64(made)))
		rows = append(rows, w)
	}
	slices.SortFunc(rows, func(a, b nowRow) int {
		return cmp.Or(cmp.Compare(least(b.grew), least(a.grew)), cmp.Compare(a.name, b.name))
	})
	return rows
}

// few is how many files of one folder have a line each.
const few = 3

// fileName is a file's path for people.
func fileName(f now.File) string {
	if f.Contained {
		return visible.Text(f.Path) + " " + i18n.T("now.contained")
	}
	return visible.Text(f.Path)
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
