package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kanggu12/du-xt/internal/core/ledger"
	"github.com/kanggu12/du-xt/internal/core/tree"
	"github.com/kanggu12/du-xt/internal/engine/scan"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// owned is /srv with four owners, of which 1003 has no name, and a folder
// that could not be read.
func owned() *Owned {
	t := tree.New(tree.Entry{Name: []byte("/srv"), Folder: true, Disk: 4096, UID: 0}, tree.Options{Owners: tree.ByUser})
	c := t.Contents()
	c.Add(tree.Entry{Name: []byte("closed"), Folder: true, Disk: 4096, UID: 0}, false)
	c.Add(tree.Entry{Name: []byte("db"), Links: 1, Disk: 3 << 30, Length: 3 << 30, UID: 1001}, false)
	c.Add(tree.Entry{Name: []byte("log"), Links: 1, Disk: 1 << 30, Length: 1 << 30, UID: 1002}, false)
	c.Add(tree.Entry{Name: []byte("img"), Links: 1, Disk: 2 << 30, Length: 2 << 30, UID: 1003}, false)
	t.Fill(tree.Top, &c)
	t.Finish(ledger.Unreadable)
	r := &scan.Result{Path: "/srv", Tree: t}
	return &Owned{Result: r, List: t.Owners(), Names: map[uint32]string{0: "root", 1001: "postgres", 1002: "app\x1b[31m"}}
}

func TestOwnedTable(t *testing.T) {
	var b strings.Builder
	OwnedTable{W: &b, Width: 80, Rows: 2}.Add(owned())
	got := b.String()
	for _, want := range []string{
		"≥6.0G",
		"OWNER\n",
		"≥3.0G   ≥3.0G     ≥1  ████████░░░░░░░░  50%  postgres\n",
		"≥2.0G   ≥2.0G     ≥1  █████░░░░░░░░░░░  33%  1003\n",
		"... and 2 more, ≥1.0G",
		"≥ means at least",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	// A name cannot drive the terminal.
	b.Reset()
	OwnedTable{W: &b}.Add(owned())
	if got := b.String(); strings.Contains(got, "\x1b") || !strings.Contains(got, "app\\x1b[31m") {
		t.Errorf("%q", got)
	}
}

func TestOwnedTableInKorean(t *testing.T) {
	defer i18n.Set(i18n.English)
	i18n.Set(i18n.Korean)
	o := owned()
	o.Group = true
	var b strings.Builder
	OwnedTable{W: &b}.Add(o)
	if got := b.String(); !strings.Contains(got, "그룹\n") || !strings.Contains(got, "≥는 최소값") {
		t.Errorf("%s", got)
	}
}

func TestOwnedJSONAndCSV(t *testing.T) {
	var b strings.Builder
	OwnedJSON(&b, owned())
	var got struct {
		Complete bool
		By       string
		Owners   []struct {
			ID   uint32
			Name *string
			Disk struct {
				Min int64
				Max *int64
				Why []string
			}
		}
	}
	if err := json.Unmarshal([]byte(b.String()), &got); err != nil {
		t.Fatalf("%v: %s", err, b.String())
	}
	o := got.Owners
	if got.Complete || got.By != "owner" || len(o) != 4 || o[0].ID != 1001 || *o[0].Name != "postgres" || o[1].Name != nil ||
		o[0].Disk.Min != 3<<30 || o[0].Disk.Max != nil || o[0].Disk.Why[0] != "unreadable" {
		t.Errorf("%s", b.String())
	}
	b.Reset()
	NewOwnedCSV(&b).Add(owned())
	if want := "/srv,,1003,,2147483648,2147483648,1,unreadable\n"; !strings.Contains(b.String(), want) {
		t.Errorf("no %q in\n%s", want, b.String())
	}
}
