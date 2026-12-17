package report

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// schema is the version of the JSON format. It goes up when a field is removed or
// changes its meaning.
const schema = 1

// Limit is what `duxt check` adds to the JSON.
type Limit struct {
	// Max is the limit of --max, -1 without one.
	Max int64
	// Over is nil when the part that was not read decides.
	Over *bool
	// MinTape is the share of --min-tape in percent, -1 without one. Below is whether
	// less of the length is on tape only, nil when the part that was not read decides.
	MinTape float64
	Below   *bool
}

// JSON writes one folder as one object on one line. A disk can have millions of
// folders, so they are written one by one and not collected first.
func JSON(w io.Writer, r *scan.Result, c Choice, limit *Limit) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "top", r.Path)
	fmt.Fprintf(w, `,"complete":%v`, Complete(r))
	if limit != nil && limit.Max >= 0 {
		fmt.Fprintf(w, `,"limit":%d,"over":%s`, limit.Max, value(limit.Over))
	}
	if limit != nil && limit.MinTape >= 0 {
		fmt.Fprintf(w, `,"min_tape":%s,"below":%s`, strconv.FormatFloat(limit.MinTape, 'f', -1, 64), value(limit.Below))
	}
	io.WriteString(w, `,"folders":[`)
	var line []byte
	comma := ""
	c.each(r.Tree, false, func(f row) {
		io.WriteString(w, comma)
		comma = ","
		path := f.path
		if path == "" {
			path = "."
		}
		io.WriteString(w, "{")
		named(w, "path", path)
		if f.file {
			io.WriteString(w, `,"file":true`)
		}
		line = line[:0]
		line = appendRange(append(line, `,"disk":`...), f.sizes.Disk)
		line = appendRange(append(line, `,"apparent":`...), f.sizes.Apparent)
		line = appendRange(append(line, `,"freed":`...), f.sizes.Freed)
		line = appendRange(append(line, `,"inodes":`...), f.sizes.Inodes)
		if r.Tape {
			line = appendRange(append(line, `,"tape":`...), Tape(f.sizes))
		}
		w.Write(append(line, '}'))
	})
	io.WriteString(w, "]}\n")
}

// JSONError writes the object for a folder that could not be measured at all, so
// that every folder asked about has one. path is "" for a folder that was not given
// and could not be found out: it is null then.
func JSONError(w io.Writer, path string, err error) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	if path == "" {
		io.WriteString(w, `"top":null`)
	} else {
		named(w, "top", path)
	}
	fmt.Fprintf(w, `,"complete":false,"error":%s,"folders":[]}`+"\n", value(text(i18n.Plain(err))))
}

// named writes a path as a field, and its bytes as a second one when they are not
// UTF-8.
func named(w io.Writer, field, path string) {
	fmt.Fprintf(w, "%q:%s", field, value(text(path)))
	if !valid(path) {
		fmt.Fprintf(w, `,"%s_base64":"%s"`, field, base64.StdEncoding.EncodeToString([]byte(path)))
	}
}

// value is v as JSON. Only strings and booleans come here, which cannot fail.
func value(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// appendRange adds a size as an object, with null for an end that is open.
func appendRange(to []byte, b ledger.Bytes) []byte {
	end := func(name string, n int64, ok bool) {
		to = append(to, name...)
		if ok {
			to = strconv.AppendInt(to, n, 10)
		} else {
			to = append(to, "null"...)
		}
	}
	low, ok := b.Min()
	end(`{"min":`, low, ok)
	high, ok := b.Max()
	end(`,"max":`, high, ok)
	if why := b.Why().Names(); len(why) > 0 {
		// The names are plain words.
		to = append(to, `,"why":["`...)
		to = append(to, strings.Join(why, `","`)...)
		to = append(to, `"]`...)
	}
	return append(to, '}')
}

// CSV writes the folders as rows. The header comes first, once for all folders
// given.
type CSV struct {
	w *csv.Writer
	// tape adds a column at the end for what is on tape only.
	tape bool
}

// NewCSV writes the header. tape is set when any of the folders is on a filesystem that
// keeps files on tape as well. The others leave that column empty.
func NewCSV(w io.Writer, tape bool) CSV {
	c := CSV{csv.NewWriter(w), tape}
	head := []string{"path", "path_base64", "disk", "apparent", "freed", "inodes", "at_least_because"}
	if tape {
		head = append(head, "tape")
	}
	c.w.Write(head)
	c.w.Flush()
	return c
}

// Add writes one folder given and what is in it.
func (c CSV) Add(r *scan.Result, choice Choice) {
	choice.each(r.Tree, false, func(f row) {
		path, raw := scan.Join(r.Path, f.path), ""
		if !valid(path) {
			raw = base64.StdEncoding.EncodeToString([]byte(path))
		}
		num := func(b ledger.Bytes) string { return strconv.FormatInt(least(b), 10) }
		why := f.sizes.Disk.Why() | f.sizes.Apparent.Why() | f.sizes.Freed.Why() | f.sizes.Inodes.Why()
		row := []string{text(path), raw, num(f.sizes.Disk), num(f.sizes.Apparent), num(f.sizes.Freed), num(f.sizes.Inodes), strings.Join(why.Names(), " ")}
		switch {
		case c.tape && r.Tape:
			row = append(row, num(Tape(f.sizes)))
		case c.tape:
			row = append(row, "")
		}
		c.w.Write(row)
	})
	c.w.Flush()
}

// metrics are the Prometheus metrics.
var metrics = []struct {
	name, help string
	value      func(*scan.Result, row) (n int64, ok bool)
}{
	{"duxt_disk_bytes", "Space the folder takes on disk.", func(_ *scan.Result, f row) (int64, bool) { return least(f.sizes.Disk), true }},
	{"duxt_apparent_bytes", "Length of the files in the folder.", func(_ *scan.Result, f row) (int64, bool) { return least(f.sizes.Apparent), true }},
	{"duxt_freed_bytes", "Space that removing the folder frees.", func(_ *scan.Result, f row) (int64, bool) { return least(f.sizes.Freed), true }},
	{"duxt_inodes", "Files and folders in the folder, itself included.", func(_ *scan.Result, f row) (int64, bool) { return least(f.sizes.Inodes), true }},
	// Only for a folder on a filesystem that keeps files on tape as well.
	{"duxt_tape_bytes", "Length of the files in the folder that has no space on the disk: what is on tape only.", func(r *scan.Result, f row) (int64, bool) {
		return least(Tape(f.sizes)), r.Tape
	}},
	{"duxt_complete", "1, or 0 when part of the folder was not measured and the other values are the least they can be.", func(r *scan.Result, f row) (int64, bool) {
		// For the folders given only: they cover those below.
		if f.path != "" {
			return 0, false
		}
		if Complete(r) {
			return 1, true
		}
		return 0, true
	}},
}

// Prometheus writes the folders in the text format that node_exporter's textfile
// collector reads. All values of one metric have to be together, so it takes every
// folder given at once. failed are the ones that could not be measured at all.
func Prometheus(w io.Writer, results []*scan.Result, failed []string, c Choice) {
	tape := slices.ContainsFunc(results, func(r *scan.Result) bool { return r.Tape })
	for i, m := range metrics {
		// A metric with no values says nothing.
		if m.name == "duxt_tape_bytes" && !tape {
			continue
		}
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", m.name, m.help, m.name)
		// The same folder can be given twice, and a file with the same value
		// twice is refused as a whole.
		written := map[string]bool{}
		for _, r := range results {
			c.each(r.Tree, false, func(f row) {
				path := scan.Join(r.Path, f.path)
				n, ok := m.value(r, f)
				if !ok || written[path] {
					return
				}
				written[path] = true
				fmt.Fprintf(w, "%s{path=\"%s\"} %d\n", m.name, label(path), n)
			})
		}
		// The last metric is the one that says so.
		if i == len(metrics)-1 {
			for _, path := range failed {
				if !written[path] {
					written[path] = true
					fmt.Fprintf(w, "%s{path=\"%s\"} 0\n", m.name, label(path))
				}
			}
		}
	}
}

// label is a path as a label value, which has to be UTF-8. Other bytes are written
// as \xff and a backslash as two, so two paths never get the same label.
func label(path string) string {
	var b strings.Builder
	for len(path) > 0 {
		r, size := utf8.DecodeRuneInString(path)
		// In the format a backslash inside a value is written as two.
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\\x%02x`, path[0])
		case r == '\\':
			b.WriteString(`\\\\`)
		case r == '"':
			b.WriteString(`\"`)
		case r == '\n':
			b.WriteString(`\n`)
		default:
			b.WriteString(path[:size])
		}
		path = path[size:]
	}
	return b.String()
}
