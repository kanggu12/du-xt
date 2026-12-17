package report

import (
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/remove"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// sample is a folder with two folders, one of them not readable, and a file. The
// names are the arguments, in the order big, closed, file.
func sample(path, big, closed, file string) *scan.Result {
	t := tree.New(tree.Entry{Name: []byte(path), Folder: true, Disk: 4096}, tree.Options{})
	var c tree.Contents
	c.Add(tree.Entry{Name: []byte(closed), Folder: true, Disk: 4096}, true)
	c.Add(tree.Entry{Name: []byte(big), Folder: true, Disk: 4096}, true)
	c.Add(tree.Entry{Name: []byte(file), Links: 1, Disk: 8192, Length: 5000}, true)
	first, _ := t.Fill(tree.Top, &c)
	c.Reset()
	c.Miss(ledger.Unreadable)
	t.Fill(first, &c)
	c.Reset()
	c.Add(tree.Entry{Name: []byte("inside"), Links: 1, Disk: 3 << 30, Length: 3 << 30}, false)
	// A second name of this one is somewhere else.
	c.Add(tree.Entry{Name: []byte("linked"), Ino: 9, Links: 2, Disk: 1 << 30, Length: 1 << 30}, false)
	t.Fill(first+1, &c)
	t.Finish(ledger.Interrupted)
	return &scan.Result{Path: path, Tree: t}
}

func TestJSON(t *testing.T) {
	var b strings.Builder
	JSON(&b, sample("/data", "big", "a\xff\n\"", "file"), Choice{Depth: NoLimit}, nil)
	JSONError(&b, "gone\xfe", errors.New("no such file"))
	dec := json.NewDecoder(strings.NewReader(b.String()))
	var r struct {
		Schema   int
		Top      string
		Complete bool
		Folders  []struct {
			Path   string
			Base64 string `json:"path_base64"`
			File   bool
			Disk   struct {
				Min, Max *int64
				Why      []string
			}
		}
	}
	if err := dec.Decode(&r); err != nil {
		t.Fatalf("%v in %s", err, b.String())
	}
	if r.Schema != 1 || r.Top != "/data" || r.Complete || len(r.Folders) != 4 {
		t.Errorf("got %+v", r)
	}
	// By name: the top, then "a...", "big" and "file".
	closed, big := r.Folders[1], r.Folders[2]
	if raw, _ := base64.StdEncoding.DecodeString(closed.Base64); string(raw) != "a\xff\n\"" || closed.Path != "a�\n\"" {
		t.Errorf("the name that is not UTF-8 came out as %q and %q", closed.Path, raw)
	}
	if closed.Disk.Max != nil || !slices.Equal(closed.Disk.Why, []string{"unreadable"}) {
		t.Errorf("the closed folder is %+v", closed.Disk)
	}
	if big.Base64 != "" || *big.Disk.Min != 4<<30+4096 || *big.Disk.Max != *big.Disk.Min || big.Disk.Why != nil {
		t.Errorf("big is %+v", big)
	}
	if !r.Folders[3].File || big.File {
		t.Error("only the file is a file")
	}

	// Every folder asked about has an object, also one that is not there.
	var e struct {
		Top    string
		Base64 string `json:"top_base64"`
		Error  string
	}
	if err := dec.Decode(&e); err != nil || e.Top != "gone�" || e.Base64 == "" || e.Error != "no such file" {
		t.Errorf("the error is %+v (%v)", e, err)
	}
	if dec.More() || strings.Count(b.String(), "\n") != 2 {
		t.Error("not one line for each folder")
	}
}

func TestCSV(t *testing.T) {
	var b strings.Builder
	w := NewCSV(&b, false)
	w.Add(sample("x/", "big", "comma, quote\"\n", "\xff"), Choice{Depth: NoLimit})
	rows, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"path", "path_base64", "disk", "apparent", "freed", "inodes", "at_least_because"},
		{"x/", "", "4294987776", "4294972296", "3221245952", "6", "unreadable"},
		{"x/big", "", "4294971392", "4294967296", "3221229568", "3", ""},
		{"x/comma, quote\"\n", "", "4096", "0", "4096", "1", "unreadable"},
		{"x/�", base64.StdEncoding.EncodeToString([]byte("x/\xff")), "8192", "5000", "8192", "1", ""},
	}
	if !slices.EqualFunc(rows, want, slices.Equal) {
		t.Errorf("got %q, want %q", rows, want)
	}
}

func TestPrometheus(t *testing.T) {
	var b strings.Builder
	r := sample("/data", "big", "closed", "file")
	// The folder is given twice, and another one is not there.
	Prometheus(&b, []*scan.Result{r, r}, []string{"/gone", "/gone"}, Choice{})
	for _, want := range []string{
		"# TYPE duxt_disk_bytes gauge\nduxt_disk_bytes{path=\"/data\"} 4294987776\n#",
		"# TYPE duxt_freed_bytes gauge\nduxt_freed_bytes{path=\"/data\"} 3221245952\n#",
		"# TYPE duxt_complete gauge\nduxt_complete{path=\"/data\"} 0\nduxt_complete{path=\"/gone\"} 0\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in\n%s", want, b.String())
		}
	}
}

func TestLabelsStayApart(t *testing.T) {
	seen := map[string]string{}
	for _, p := range []string{"a\xff", `a\xff`, `a\\xff`, "a\n", `a\n`, `a"`, `a\"`, "한글", "�", "\xef\xbf"} {
		l := label(p)
		if other, ok := seen[l]; ok {
			t.Errorf("%q and %q are both %s", p, other, l)
		}
		seen[l] = p
		// Read back as the format defines it, the value is UTF-8 on one line.
		if strings.ContainsAny(l, "\n") || !valid(l) {
			t.Errorf("%q came out as %q", p, l)
		}
	}
	if got := label("a\"b\n\xffc\\"); got != `a\"b\n\\xffc\\\\` {
		t.Errorf("got %s", got)
	}
}

func TestTable(t *testing.T) {
	defer i18n.Set(i18n.English)
	for _, c := range []struct {
		lang        i18n.Lang
		width, rows int
		want        string
	}{
		{i18n.English, 100, 0, `
 DISK  LENGTH  FREED  ITEMS                          NAME
≥4.0G   ≥4.0G  ≥3.0G     ≥6                          /data
 4.0G    4.0G   3.0G      3  ████████████████  100%  big/
 8.0K    4.9K   8.0K      1  ░░░░░░░░░░░░░░░░    0%  file
≥4.0K      ≥0  ≥4.0K     ≥1  ░░░░░░░░░░░░░░░░    0%  \x1b[31mred/
≥ means at least: part of it was not read.
`},
		{i18n.Korean, 100, 1, `
디스크   길이  지우면  항목                          이름
 ≥4.0G  ≥4.0G   ≥3.0G    ≥6                          /data
  4.0G   4.0G    3.0G     3  ████████████████  100%  big/
... 외 2개, ≥12.0K
≥는 최소값입니다. 읽지 못한 부분이 있습니다.
`},
		// Two entries, where leaving one out takes a line as well.
		// The names come before the bar, and before the numbers but the first.
		{i18n.English, 59, 2, `
 DISK  LENGTH  FREED  ITEMS        NAME
≥4.0G   ≥4.0G  ≥3.0G     ≥6        /data
 4.0G    4.0G   3.0G      3  100%  big/
 8.0K    4.9K   8.0K      1    0%  file
≥4.0K      ≥0  ≥4.0K     ≥1    0%  \x1b[31mred/
≥ means at least: part of it was not read.
`},
		{i18n.English, 30, 2, `
 DISK        NAME
≥4.0G        /data
 4.0G  100%  big/
 8.0K    0%  file
≥4.0K    0%  \x1b[31mred/
≥ means at least: part of it was not read.
`},
	} {
		i18n.Set(c.lang)
		var b strings.Builder
		Table{W: &b, Width: c.width, Rows: c.rows}.Add(sample("/data", "big", "\x1b[31mred", "file"))
		if got := "\n" + b.String(); got != c.want {
			t.Errorf("%s, %d wide, %d rows:%s\nwant:%s", c.lang, c.width, c.rows, got, c.want)
		}
		for line := range strings.Lines(b.String()) {
			// A sentence under the table goes on in the next line of the terminal.
			if w := ansi.StringWidth(strings.TrimSuffix(line, "\n")); w > c.width && !strings.HasPrefix(line, "≥ means") {
				t.Errorf("%d columns in %q", w, line)
			}
		}
	}
}

func TestCount(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := Count(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

// TestADiskInAFileHasNoNumber names those who use a file: programs by their number, and a disk
// whose content is the file by its name alone.
func TestADiskInAFileHasNoNumber(t *testing.T) {
	loop, java := remove.Program{Name: "loop3", Files: 1}, remove.Program{PID: 2481, Name: "java", Files: 1}
	for want, by := range map[string][]remove.Program{"loop3": {loop}, "java 2481": {java}, "java 2481 +1": {java, loop}, "? 7": {{PID: 7}}} {
		if got := Opened(by); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
