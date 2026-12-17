package report

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/doctor"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// Doctor writes what duxt can see of a folder, one part on each line after a
// line on its filesystem. Now is the time the saved scans are counted back
// from.
func Doctor(w io.Writer, r *doctor.Report, now time.Time) {
	if r.DiskErr != nil {
		fmt.Fprintln(w, i18n.T("doctor.no-disk", visible.Text(r.Path), visible.Text(r.DiskErr.Error())))
	} else {
		// A name can hold anything, a control character too, and the
		// terminal is not to read it as one.
		fmt.Fprintln(w, i18n.T("doctor.on", visible.Text(r.Path), visible.Text(r.Disk.Source), visible.Text(r.Disk.Type), visible.Text(r.Disk.Mount)))
	}
	fmt.Fprintln(w)
	parts := [][2]string{
		{i18n.T("doctor.space"), space(r)},
		{"duxt grew", dated(r)},
		{"duxt now", watchable(r)},
		{i18n.T("doctor.saved"), saved(r, now)},
		{i18n.T("doctor.answers"), answers(r)},
	}
	if r.Archive {
		parts = append(parts, [2]string{"duxt tape", taping(r)})
	}
	// The labels make one column, as wide as the widest in the language.
	width := 0
	for _, p := range parts {
		width = max(width, ansi.StringWidth(p[0]))
	}
	for _, p := range parts {
		lines := strings.Split(p[1], "\n")
		fmt.Fprintf(w, "  %s%s  %s\n", p[0], strings.Repeat(" ", width-ansi.StringWidth(p[0])), lines[0])
		for _, l := range lines[1:] {
			fmt.Fprintf(w, "  %s  %s\n", strings.Repeat(" ", width), l)
		}
	}
}

// taping says what `duxt tape` can find out on a filesystem that keeps files on tape as well.
func taping(r *doctor.Report) string {
	lines := []string{i18n.T("doctor.archive")}
	if r.Mmlsattr != "" {
		lines = append(lines, i18n.T("doctor.mmlsattr", visible.Text(r.Mmlsattr)))
	} else {
		lines = append(lines, i18n.T("doctor.no-mmlsattr"))
	}
	if r.Eeadm != "" {
		lines = append(lines, i18n.T("doctor.eeadm", visible.Text(r.Eeadm)))
	} else {
		lines = append(lines, i18n.T("doctor.no-eeadm"))
	}
	return strings.Join(lines, "\n")
}

// unknown is a part that could not be found out.
func unknown(err error) string {
	// The path is in the first line, and the name of a system call helps nobody.
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		err = e.Err
	}
	return i18n.T("doctor.unknown", visible.Text(err.Error()))
}

// space is how full the filesystem is.
func space(r *doctor.Report) string {
	if r.UsageErr != nil {
		return unknown(r.UsageErr)
	}
	return i18n.T("doctor.space-is", units.Show(r.Usage.Size), units.Show(r.Usage.Free))
}

// dated is whether `duxt grew` can tell new files from older ones.
func dated(r *doctor.Report) string {
	switch {
	case r.DatedErr != nil:
		return unknown(r.DatedErr)
	case r.Dated:
		return i18n.T("doctor.dated")
	}
	return i18n.T("doctor.undated")
}

// watchable is what `duxt now` can see.
func watchable(r *doctor.Report) string {
	var lines []string
	if r.Events != nil {
		lines = append(lines, i18n.T("doctor.no-events", visible.Text(r.Events.Error())))
	} else {
		lines = append(lines, i18n.T("doctor.events"))
	}
	switch {
	case r.ProcsErr != nil:
		lines = append(lines, unknown(r.ProcsErr))
	case r.Refused > 0:
		lines = append(lines, i18n.TN("doctor.refused", r.Refused, Count(int64(r.Refused))))
	default:
		lines = append(lines, i18n.T("doctor.all-programs"))
	}
	return strings.Join(lines, "\n")
}

// saved is the scans saved of the folder.
func saved(r *doctor.Report, now time.Time) string {
	switch {
	case r.StoreErr != nil:
		return unknown(r.StoreErr)
	case len(r.Saved) == 0:
		return i18n.T("doctor.none-saved", visible.Text(r.Store))
	}
	last := r.Saved[len(r.Saved)-1]
	return i18n.TN("doctor.saved-are", len(r.Saved), Count(int64(len(r.Saved))), Ago(now.Sub(last)), visible.Text(r.Store))
}

// answers is how fast the filesystem answered.
func answers(r *doctor.Report) string {
	if r.ProbeErr != nil {
		return unknown(r.ProbeErr)
	}
	if len(r.Probe.Asks) == 0 {
		return i18n.T("doctor.empty", brief(r.Probe.List))
	}
	middle, p99, slowest := r.Spread()
	n := Count(int64(len(r.Probe.Asks)))
	// Under a hundred, the one slower than 99 in 100 is the slowest, and one
	// is all three.
	var line string
	switch {
	case len(r.Probe.Asks) == 1:
		line = i18n.T("doctor.asked-one", brief(slowest))
	case len(r.Probe.Asks) < 100:
		line = i18n.T("doctor.asked-few", n, brief(middle), brief(slowest))
	default:
		line = i18n.T("doctor.asked", n, brief(middle), brief(p99), brief(slowest))
	}
	if r.Probe.Refused > 0 {
		line += "\n" + i18n.TN("doctor.asked-refused", r.Probe.Refused, Count(int64(r.Probe.Refused)))
	}
	// At the most names asked, the folder can have more, unread.
	if all := len(r.Probe.Asks) + r.Probe.Refused; all >= doctor.Asks {
		return line + "\n" + i18n.T("doctor.listed-first", Count(int64(all)), brief(r.Probe.List))
	}
	return line + "\n" + i18n.T("doctor.listed", brief(r.Probe.List))
}

// brief is a short time, in the unit that keeps it a few digits.
func brief(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

// DoctorJSON writes what was found as one object on one line. A part that
// could not be found out is null, with its error beside it.
func DoctorJSON(w io.Writer, r *doctor.Report) {
	fmt.Fprintf(w, `{"schema":%d,`, schema)
	named(w, "path", r.Path)
	io.WriteString(w, `,"filesystem":`)
	if r.DiskErr != nil {
		fmt.Fprintf(w, `null,"filesystem_error":%s`, value(r.DiskErr.Error()))
	} else {
		io.WriteString(w, "{")
		named(w, "mount", r.Disk.Mount)
		fmt.Fprintf(w, `,"type":%s,"source":%s}`, value(text(r.Disk.Type)), value(text(r.Disk.Source)))
	}
	if r.UsageErr != nil {
		fmt.Fprintf(w, `,"space":null,"space_error":%s`, value(r.UsageErr.Error()))
	} else {
		fmt.Fprintf(w, `,"space":{"size":%d,"used":%d,"free":%d}`, r.Usage.Size, r.Usage.Used, r.Usage.Free)
	}
	if r.DatedErr != nil {
		fmt.Fprintf(w, `,"dated":null,"dated_error":%s`, value(r.DatedErr.Error()))
	} else {
		fmt.Fprintf(w, `,"dated":%v`, r.Dated)
	}
	fmt.Fprintf(w, `,"events":%v`, r.Events == nil)
	if r.Events != nil {
		fmt.Fprintf(w, `,"events_error":%s`, value(r.Events.Error()))
	}
	if r.ProcsErr != nil {
		fmt.Fprintf(w, `,"refused":null,"refused_error":%s`, value(r.ProcsErr.Error()))
	} else {
		fmt.Fprintf(w, `,"refused":%d`, r.Refused)
	}
	io.WriteString(w, `,"saved":`)
	if r.StoreErr != nil {
		fmt.Fprintf(w, `null,"saved_error":%s`, value(r.StoreErr.Error()))
	} else {
		io.WriteString(w, "{")
		named(w, "dir", r.Store)
		io.WriteString(w, `,"at":[`)
		for i, at := range r.Saved {
			if i > 0 {
				io.WriteString(w, ",")
			}
			w.Write(value(at.UTC().Format(time.RFC3339Nano)))
		}
		io.WriteString(w, "]}")
	}
	if r.ProbeErr != nil {
		fmt.Fprintf(w, `,"answers":null,"answers_error":%s`, value(r.ProbeErr.Error()))
	} else {
		middle, p99, slowest := r.Spread()
		fmt.Fprintf(w, `,"answers":{"names":%d,"refused":%d,"list_ns":%d,"middle_ns":%d,"p99_ns":%d,"slowest_ns":%d}`,
			len(r.Probe.Asks), r.Probe.Refused, r.Probe.List.Nanoseconds(), middle.Nanoseconds(), p99.Nanoseconds(), slowest.Nanoseconds())
	}
	fmt.Fprintf(w, `,"archive":%v`, r.Archive)
	if r.Archive {
		fmt.Fprintf(w, `,"mmlsattr":%s,"eeadm":%s`, program(r.Mmlsattr), program(r.Eeadm))
	}
	io.WriteString(w, "}\n")
}

// program is the path of a program as JSON, null where there is none.
func program(path string) []byte {
	if path == "" {
		return []byte("null")
	}
	return value(text(path))
}
