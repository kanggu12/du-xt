package i18n

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every text the program asks for has to be in the catalog, and the other way
// round.
func TestEveryKeyIsUsed(t *testing.T) {
	call := regexp.MustCompile(`i18n\.(?:TN?|E)\(\s*"([^"]+)"`)
	used := map[string]bool{}
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
			if _, ok := en[m[1]]; !ok {
				t.Errorf("%s asks for %q, which is in no catalog", p, m[1])
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range slices.Sorted(maps.Keys(en)) {
		if !used[strings.TrimSuffix(k, ".one")] {
			t.Errorf("nothing asks for %q", k)
		}
	}
}
