package i18n

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCatalogsMatch(t *testing.T) {
	verb := regexp.MustCompile(`%[a-z]`)
	for k, e := range en {
		// Korean has no plural.
		base, one := strings.CutSuffix(k, ".one")
		other, where := ko[base], "ko"
		if one {
			other, where = en[base], "en"
		}
		if other == "" {
			t.Errorf("%s lacks %s", where, base)
			continue
		}
		// Both take the same arguments in the same order.
		if a, b := verb.FindAllString(e, -1), verb.FindAllString(other, -1); !slices.Equal(a, b) {
			t.Errorf("%s: %q and %q", k, e, other)
		}
	}
	for k := range ko {
		if _, ok := en[k]; !ok {
			t.Errorf("en lacks %s", k)
		}
	}
}

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want Lang
	}{
		{nil, English},
		{map[string]string{"LANG": "ko"}, Korean},
		{map[string]string{"LANG": "ko_KR@euc"}, Korean},
		// Konkani.
		{map[string]string{"LANG": "kok_IN.UTF-8"}, English},
		{map[string]string{"LANG": "ko_KR.UTF-8"}, Korean},
		{map[string]string{"LANG": "ko_KR.UTF-8", "LC_ALL": "C"}, English},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "ko_KR"}, Korean},
		{map[string]string{"LANG": "ko_KR.UTF-8", "LC_ALL": ""}, Korean},
		{map[string]string{"LC_ALL": "ko_KR.UTF-8", "DUXT_LANG": "en"}, English},
	} {
		if got := Detect(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok }); got != c.want {
			t.Errorf("%v: %s, want %s", c.env, got, c.want)
		}
	}
}

func TestTheFormForOne(t *testing.T) {
	defer Set(English)
	if got := TN("problem.names", 1, "1", "a", "x"); got != "cannot measure 1 name in a: x" {
		t.Errorf("English: %q", got)
	}
	Set(Korean)
	if got := TN("problem.names", 1, "1", "a", "x"); got != "크기를 알 수 없는 이름 1개: a: x" {
		t.Errorf("Korean: %q", got)
	}
}

// TestNamesOfValuesLineUp checks the names of the options' values, which the page of help
// lines up by the number of their letters.
func TestNamesOfValuesLineUp(t *testing.T) {
	name := regexp.MustCompile("`([^`]*)`")
	for k := range helpEn {
		e, o := name.FindAllStringSubmatch(helpEn[k], -1), name.FindAllStringSubmatch(helpKo[k], -1)
		if len(e) != len(o) || len(e) > 0 && e[0][1] != o[0][1] {
			t.Errorf("%s: %q and %q", k, e, o)
		}
	}
}
