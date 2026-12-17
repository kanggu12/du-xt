package report

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/du-xt/internal/engine/doctor"
	"github.com/kanggu12/du-xt/internal/front/i18n"
	"github.com/kanggu12/du-xt/internal/machine/files"
	"github.com/kanggu12/du-xt/internal/machine/mounts"
)

// examined is a made-up report: a network filesystem, without root.
func examined() *doctor.Report {
	r := &doctor.Report{
		Path:    "/srv/data",
		Disk:    mounts.Disk{Path: "/srv/data", Mount: "/srv", Type: "nfs4", Source: "nas:/export"},
		Usage:   mounts.Usage{Used: 900 << 30, Free: 100 << 30, Size: 1050 << 30},
		Events:  errors.New("operation not permitted"),
		Refused: 3,
		Store:   "/home/someone/.local/state/duxt/saved",
		Saved:   []time.Time{time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)},
		Probe:   files.Probe{List: 2500 * time.Microsecond},
	}
	for i := 1; i <= 150; i++ {
		r.Probe.Asks = append(r.Probe.Asks, time.Duration(i)*10*time.Microsecond)
	}
	return r
}

// TestDoctor writes a report and reads it back line by line.
func TestDoctor(t *testing.T) {
	var b strings.Builder
	Doctor(&b, examined(), time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	want := `/srv/data is on nas:/export, nfs4, mounted at /srv.

  space      1.0T, 100G of it free
  duxt grew  The filesystem does not record when files are made, so new files count as written to.
  duxt now   fanotify cannot watch (operation not permitted): a file written and closed between two looks is missed.
             The open files of 3 programs of other users cannot be read.
  saved      2 scans of this folder, the latest 2 days ago, in /home/someone/.local/state/duxt/saved.
  answers    150 names asked one at a time: half answered within 750µs, 99 in 100 within 1.5ms, the slowest in 1.5ms.
             Listing the folder took 2.5ms.
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// TestDoctorSaysWhatIsNotKnown writes a report whose parts could not be found
// out, and one of a filesystem that has everything.
func TestDoctorSaysWhatIsNotKnown(t *testing.T) {
	failed := errors.New("permission denied")
	r := &doctor.Report{Path: "/x", DiskErr: failed, UsageErr: failed, DatedErr: failed, Events: failed, ProcsErr: failed, StoreErr: failed, ProbeErr: failed}
	var b strings.Builder
	Doctor(&b, r, time.Now())
	if n := strings.Count(b.String(), "not known: permission denied"); n != 5 {
		t.Errorf("%d parts not known:\n%s", n, b.String())
	}
	good := &doctor.Report{Path: "/x", Dated: true, Probe: files.Probe{Asks: []time.Duration{time.Microsecond, 3 * time.Microsecond}}}
	b.Reset()
	Doctor(&b, good, time.Now())
	for _, s := range []string{"new files are told from older ones", "sees each file", "every program", "None of this folder", "2 names asked one at a time: half answered within 1µs, the slowest in 3µs."} {
		if !strings.Contains(b.String(), s) {
			t.Errorf("no %q in\n%s", s, b.String())
		}
	}
}

// TestDoctorSaysWhatItRead writes the report of a folder with more names
// than were asked about, and of a path with a control character in it.
func TestDoctorSaysWhatItRead(t *testing.T) {
	r := &doctor.Report{Path: "/srv/esc\x1b[7m", Disk: mounts.Disk{Mount: "/srv", Type: "ext4", Source: "/dev/sda2"}}
	for range doctor.Asks {
		r.Probe.Asks = append(r.Probe.Asks, time.Millisecond)
	}
	var b strings.Builder
	Doctor(&b, r, time.Now())
	if !strings.Contains(b.String(), "Listing its first 200 names took") {
		t.Errorf("no first names in\n%s", b.String())
	}
	if strings.Contains(b.String(), "\x1b") {
		t.Errorf("a raw escape in %q", b.String())
	}
}

// TestDoctorCountsTheNamesThatWereRefused writes the times of the others, and says how
// many were refused.
func TestDoctorCountsTheNamesThatWereRefused(t *testing.T) {
	r := examined()
	r.Probe.Refused = 50
	var b strings.Builder
	Doctor(&b, r, time.Now())
	for _, s := range []string{"150 names asked one at a time", "50 more names were refused.", "Listing its first 200 names"} {
		if !strings.Contains(b.String(), s) {
			t.Errorf("no %q in\n%s", s, b.String())
		}
	}
	r.ProbeErr = &fs.PathError{Op: "readdirent", Path: "/srv/data", Err: errors.New("not a directory")}
	b.Reset()
	Doctor(&b, r, time.Now())
	if !strings.Contains(b.String(), "not known: not a directory") || strings.Contains(b.String(), "readdirent") {
		t.Errorf("%s", b.String())
	}
}

// TestDoctorInKorean lines up the labels of the Korean words, which are two
// cells wide each.
func TestDoctorInKorean(t *testing.T) {
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	var b strings.Builder
	Doctor(&b, examined(), time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	// The labels are as wide as the widest, duxt grew: 공간 and 응답 are four
	// cells, 저장본 six.
	for _, s := range []string{"공간       1.0T 중 100G 남음", "저장본     이 폴더의 저장본 2개", "응답       하나씩 물은 이름 150개"} {
		if !strings.Contains(b.String(), s) {
			t.Errorf("no %q in\n%s", s, b.String())
		}
	}
}

// TestDoctorJSON reads the JSON back.
func TestDoctorJSON(t *testing.T) {
	var b strings.Builder
	DoctorJSON(&b, examined())
	var got struct {
		Path       string
		Filesystem struct{ Mount, Type, Source string }
		Space      struct{ Size, Used, Free int64 }
		Dated      *bool
		Events     bool
		EventsErr  string `json:"events_error"`
		Refused    int
		Saved      struct {
			Dir string
			At  []time.Time
		}
		Answers struct {
			Names     int
			ListNS    int64 `json:"list_ns"`
			MiddleNS  int64 `json:"middle_ns"`
			P99NS     int64 `json:"p99_ns"`
			SlowestNS int64 `json:"slowest_ns"`
		}
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	if got.Path != "/srv/data" || got.Filesystem.Type != "nfs4" || got.Space.Free != 100<<30 || got.Space.Size != 1050<<30 || got.Dated == nil || *got.Dated ||
		got.Events || got.EventsErr != "operation not permitted" || got.Refused != 3 || len(got.Saved.At) != 2 ||
		got.Answers.Names != 150 || got.Answers.ListNS != 2500000 || got.Answers.MiddleNS != 750000 || got.Answers.P99NS != 1490000 || got.Answers.SlowestNS != 1500000 {
		t.Errorf("%+v from %s", got, b.String())
	}
	var missing map[string]any
	b.Reset()
	DoctorJSON(&b, &doctor.Report{Path: "/x", DiskErr: errors.New("gone"), UsageErr: errors.New("gone"), DatedErr: errors.New("gone"), StoreErr: errors.New("gone"), ProbeErr: errors.New("gone")})
	if err := json.Unmarshal([]byte(b.String()), &missing); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	for _, part := range []string{"filesystem", "space", "dated", "saved", "answers"} {
		if missing[part] != nil || missing[part+"_error"] != "gone" {
			t.Errorf("%s: %v, %v", part, missing[part], missing[part+"_error"])
		}
	}
}

// TestDoctorOnGPFS has the part about duxt tape, with and without the programs.
func TestDoctorOnGPFS(t *testing.T) {
	r := examined()
	r.Archive, r.Mmlsattr = true, "/usr/lpp/mmfs/bin/mmlsattr"
	var b strings.Builder
	Doctor(&b, r, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
	want := `  duxt tape  IBM Storage Scale: the table shows what is on tape only, and a scan runs at the lowest priority with fewer readers (--gentle).
             mmlsattr at /usr/lpp/mmfs/bin/mmlsattr tells which files are on the disk, on tape, or on both.
             No eeadm here: --tasks-cmd can ask a node of Storage Archive.
`
	if !strings.HasSuffix(b.String(), want) {
		t.Errorf("got\n%s", b.String())
	}
	b.Reset()
	DoctorJSON(&b, r)
	if !strings.HasSuffix(b.String(), `,"archive":true,"mmlsattr":"/usr/lpp/mmfs/bin/mmlsattr","eeadm":null}`+"\n") {
		t.Errorf("%s", b.String())
	}
	// Elsewhere it is not there.
	b.Reset()
	Doctor(&b, examined(), time.Now())
	if strings.Contains(b.String(), "duxt tape") {
		t.Errorf("%s", b.String())
	}
	b.Reset()
	DoctorJSON(&b, examined())
	if !strings.HasSuffix(b.String(), `,"archive":false}`+"\n") {
		t.Errorf("%s", b.String())
	}
}
