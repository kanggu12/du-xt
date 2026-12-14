package pattern

import (
	"path"
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, path string
		want          bool
	}{
		// A plain name, at any depth but never as a part of a name.
		{"cache", "cache", true},
		{"cache", "a/cache", true},
		{"cache", "a/cache2", false},
		// A pattern with a slash matches the end of the path.
		{"a/b", "a/b", true},
		{"a/b", "top/a/b", true},
		{"a/b", "a/b/c", false},
		{"a/b", "ba/b", false},
		{"/b", "a/b", false},
		{"/b", "/b", true},
		{"a/", "a", false},
		{"*.log", "x/a.log", true},
		{"*.log", "a.log.1", false},
		{"cache?", "cache1", true},
		{"cache?", "cache", false},
		// A star also stands for slashes.
		{"a*b", "a/x/b", true},
		{"?b", "a/b", false},
		{"a?b", "a/b", true},
		{"*a*b*c*", "xxaxxbxxcxx", true},
		{"*a*b*c*", "xxaxxcxxbxx", false},
		{"*", "", true},
		// The folder one is in has no name that a pattern could match.
		{".*", "./a", false},
		{".?*", "./a", false},
		{".*", "../a/b", false},
		{"??a", "./a", false},
		{".*", "./.a", true},
		{".*", "x/./a", false},
		{"./*", "./a", true},
		{"*/a", "./a", true},
		// Sets.
		{"[abc]", "b", true},
		{"[!abc]", "b", false},
		{"[^abc]", "d", true},
		{"[a-c]x", "bx", true},
		{"[a-c]x", "dx", false},
		{"[]]", "]", true},
		{"[!]]", "]", false},
		{"[a-]", "-", true},
		{"[[:digit:]]", "7", true},
		{"[[:digit:]]", "x", false},
		{"[![:digit:]]", "x", true},
		{`[\]]`, "]", true},
		// A set that is never closed is an ordinary bracket.
		{"[x", "[x", true},
		{"[x", "x", false},
		// A backslash takes the meaning of the next sign away.
		{`\*`, "*", true},
		{`\*`, "a", false},
		{`a\`, `a\`, false},
		// One character is one character, however many bytes it has.
		{"?", "한", true},
		{"??", "한", false},
		{"[가-힣]", "한", true},
		{"?", "\xff", true},
		{"*\xff", "a\xff", true},
		{"\xed", "한", false},
	} {
		dir, name := path.Split(c.path)
		if got := New([]string{c.pattern}).Match(dir, []byte(name)); got != c.want {
			t.Errorf("%q on %q: %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestAnyPatternOfTheSetMatches(t *testing.T) {
	s := New([]string{"plain", "*.o", "x/y"})
	for p, want := range map[string]bool{"plain": true, "a.o": true, "x/y": true, "y": false} {
		dir, name := path.Split(p)
		if got := s.Match(dir, []byte(name)); got != want {
			t.Errorf("%q: %v, want %v", p, got, want)
		}
	}
	if !New(nil).Empty() || s.Empty() {
		t.Error("Empty is wrong")
	}
}

func TestManyStarsTakeLittleTime(t *testing.T) {
	// Trying every way to share the text out between the stars would not end.
	start := time.Now()
	if matches(strings.Repeat("a*", 30)+"b", strings.Repeat("a", 4000)) {
		t.Error("a text without b matched")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
}

func FuzzMatch(f *testing.F) {
	for _, s := range [][2]string{{"*.log", "a/b.log"}, {"[a-", "a"}, {`[\`, "x"}, {"[[:alpha:]", "a"}, {"[[:x:]]", ":]"}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, p, s string) {
		set := New([]string{p})
		// Any input has an answer, and adding a star in front of a pattern
		// that matches keeps it matching.
		if set.Match("", []byte(s)) && !New([]string{"*" + p}).Match("", []byte(s)) {
			t.Errorf("%q matches %q and %q does not", p, s, "*"+p)
		}
	})
}
