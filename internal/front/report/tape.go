package report

import (
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/machine/hsm"
)

// Taped is what `duxt tape` found of a folder: the space of what is in it, and where a sample
// of the files of each is, on the disk or on tape.
type Taped struct {
	Result *scan.Result
	// Rows are the entries right in the folder, the largest first, with the folder itself first
	// of all.
	Rows []TapedRow
	// Sample is how many files of each entry were asked about at most. 0 is none: there is no
	// mmlsattr.
	Sample int
	// Mmlsattr is set when mmlsattr is there, which Sample 0 does not tell: --sample 0 asks
	// nothing of it either.
	Mmlsattr bool
	// Archive is set when the folder is on GPFS, or one is mounted in it.
	Archive bool
	// Complaint is the first thing mmlsattr said of a file it could not read.
	Complaint string
	// Tasks are those of Storage Archive, when they were asked for. TasksErr is why they are
	// not known.
	Tasks    *hsm.Tasks
	TasksErr error
}

// TapedRow is one entry, with how many of its sampled files are in each state.
type TapedRow struct {
	ID     tree.ID
	States [4]int
}

// row is the name and sizes of a row.
func (t *Taped) row(i int) (name string, s tree.Sizes) {
	tr := t.Result.Tree
	id := t.Rows[i].ID
	if i == 0 {
		return t.Result.Path, tr.Sizes(id)
	}
	name = string(tr.Name(id))
	if !tr.IsFile(id) {
		name += "/"
	}
	return name, tr.Sizes(id)
}

// shownStates are the states in the order of the columns M, P and R.
var shownStates = []hsm.State{hsm.Migrated, hsm.Premigrated, hsm.Resident}

// TapedTable writes it for people.
type TapedTable struct {
	W     io.Writer
	Width int
}

// Add writes one folder.
func (t TapedTable) Add(f *Taped) {
	// What is on tape stays in a narrow terminal; the space goes after the length.
	head := []string{i18n.T("col.disk"), i18n.T("col.apparent"), i18n.T("col.tape")}
	columns := []column{{true, 2}, {true, 1}, {true, 0}}
	if f.Sample > 0 {
		head = append(head, "M", "P", "R")
		columns = append(columns, column{true, 3}, column{true, 3}, column{true, 3})
	}
	lines := []line{{head, i18n.T("col.name"), ""}}
	for i, r := range f.Rows {
		name, s := f.row(i)
		cells := []string{Size(s.Disk), Size(s.Apparent), Size(Tape(s))}
		if f.Sample > 0 {
			// A row that mmlsattr told nothing of has no counts, which 0 would seem to be.
			known := r.States[hsm.Migrated]+r.States[hsm.Premigrated]+r.States[hsm.Resident] > 0
			for _, state := range shownStates {
				cells = append(cells, Count(int64(r.States[state])))
				if !known {
					cells[len(cells)-1] = "-"
				}
			}
		}
		lines = append(lines, line{cells, visible.Text(name), ""})
	}
	shown := layShown(t.W, t.Width, columns, lines)
	_, top := f.row(0)
	if length := least(top.Apparent); length > 0 {
		if f.Archive {
			fmt.Fprintln(t.W, i18n.T("table.tape", Size(Tape(top)), Percent(least(Tape(top)), length)))
		} else {
			// Off GPFS nothing is on tape: what has no space on the disk is in holes.
			fmt.Fprintln(t.W, i18n.T("table.holes", Size(Tape(top)), Percent(least(Tape(top)), length)))
		}
	}
	switch {
	// The columns that it is about can have left a narrow terminal.
	case f.Sample > 0 && shown[len(shown)-1]:
		fmt.Fprintln(t.W, i18n.T("tape.legend", Count(int64(f.Sample))))
	case !f.Mmlsattr && f.Archive:
		fmt.Fprintln(t.W, i18n.T("tape.no-mmlsattr"))
	}
	// Of all the rows, as the folder has them, also those that --resident leaves out.
	switch unknown := f.Rows[0].States[hsm.Unknown]; {
	case unknown > 0 && f.Complaint != "":
		fmt.Fprintln(t.W, i18n.T("tape.unknown-why", Count(int64(unknown)), visible.Text(f.Complaint)))
	case unknown > 0:
		fmt.Fprintln(t.W, i18n.T("tape.unknown", Count(int64(unknown))))
	}
	switch {
	case f.TasksErr != nil:
		fmt.Fprintln(t.W, i18n.T("tape.tasks-error", visible.Text(f.TasksErr.Error())))
	case f.Tasks != nil && f.Tasks.Running == 0:
		fmt.Fprintln(t.W, i18n.T("tape.tasks-none"))
	case f.Tasks != nil:
		fmt.Fprintln(t.W, i18n.TN("tape.tasks", f.Tasks.Running, Count(int64(f.Tasks.Running)), visible.Text(strings.Join(f.Tasks.IDs, ", "))))
	}
	leastNotes(t.W, f.Result)
}

// TapedJSON writes it as one object on one line.
func TapedJSON(w io.Writer, f *Taped) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", f.Result.Path)
	fmt.Fprintf(w, `,"complete":%v,"mmlsattr":%v,"sample":%d`, Complete(f.Result), f.Mmlsattr, f.Sample)
	switch {
	case f.TasksErr != nil:
		fmt.Fprintf(w, `,"tasks_error":%s`, value(text(i18n.Plain(f.TasksErr))))
	case f.Tasks != nil:
		fmt.Fprintf(w, `,"tasks":{"running":%d,"ids":%s}`, f.Tasks.Running, value(append([]string{}, f.Tasks.IDs...)))
	}
	io.WriteString(w, `,"folders":[`)
	var b []byte
	for i, r := range f.Rows {
		if i > 0 {
			io.WriteString(w, ",")
		}
		name, s := f.row(i)
		path := strings.TrimSuffix(name, "/")
		if i == 0 {
			path = "."
		}
		io.WriteString(w, "{")
		named(w, "path", path)
		if f.Result.Tree.IsFile(r.ID) && i > 0 {
			io.WriteString(w, `,"file":true`)
		}
		b = appendRange(append(b[:0], `,"disk":`...), s.Disk)
		b = appendRange(append(b, `,"apparent":`...), s.Apparent)
		b = appendRange(append(b, `,"tape":`...), Tape(s))
		if f.Sample > 0 {
			b = fmt.Appendf(b, `,"migrated":%d,"premigrated":%d,"resident":%d,"unknown":%d`,
				r.States[hsm.Migrated], r.States[hsm.Premigrated], r.States[hsm.Resident], r.States[hsm.Unknown])
		}
		w.Write(append(b, '}'))
	}
	io.WriteString(w, "]}\n")
}

// TapedCSV writes it as rows, with a header first.
func TapedCSV(w io.Writer, f *Taped) {
	c := csv.NewWriter(w)
	c.Write([]string{"path", "path_base64", "disk", "apparent", "tape", "migrated", "premigrated", "resident", "unknown"})
	for i, r := range f.Rows {
		name, s := f.row(i)
		path := f.Result.Path
		if i > 0 {
			path = scan.Join(path, strings.TrimSuffix(name, "/"))
		}
		raw := ""
		if !valid(path) {
			raw = base64.StdEncoding.EncodeToString([]byte(path))
		}
		num := func(n int64) string { return strconv.FormatInt(n, 10) }
		row := []string{text(path), raw, num(least(s.Disk)), num(least(s.Apparent)), num(least(Tape(s)))}
		for _, state := range append(shownStates, hsm.Unknown) {
			if f.Sample == 0 {
				row = append(row, "")
				continue
			}
			row = append(row, num(int64(r.States[state])))
		}
		c.Write(row)
	}
	c.Flush()
}
