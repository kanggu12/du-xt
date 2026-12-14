// Package pattern matches paths against shell patterns the way du --exclude
// does.
//
// A pattern is compared with the whole path and with every part of it that
// starts after a slash. "*" and "?" also stand for a slash: "a*b" matches the
// path a/x/b.
//
// One thing is not as in du. The "." or ".." in a path such as ./src is not a
// name, so a pattern without a slash is not compared with what starts there:
// ".*" leaves out hidden files, and with du everything below ".".
package pattern

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Set is the patterns of one run. The zero value matches nothing.
type Set struct {
	// names are the patterns with no special character and no slash. They can
	// only match a name.
	names map[string]bool
	// rest are all others.
	rest []glob
}

// glob is one pattern with special characters or a slash.
type glob struct {
	text string
	// slash is true if there is one in the text, as in "./build".
	slash bool
	// tail is the plain end of the pattern, like ".log". A path has to end
	// with it, which rules out most paths without trying the pattern.
	tail string
}

// New prepares the patterns.
func New(patterns []string) Set {
	s := Set{names: map[string]bool{}}
	for _, p := range patterns {
		if !strings.ContainsAny(p, `*?[\/`) {
			s.names[p] = true
			continue
		}
		// "]" and a backslash change the meaning of what is around them.
		s.rest = append(s.rest, glob{text: p, slash: strings.Contains(p, "/"), tail: p[strings.LastIndexAny(p, `*?[]\`)+1:]})
	}
	return s
}

// Empty reports whether nothing can match.
func (s Set) Empty() bool { return len(s.names) == 0 && len(s.rest) == 0 }

// Match reports whether a path matches a pattern. name is its last part, and dir
// what stands before that: the folder with a slash at the end, or nothing.
func (s Set) Match(dir string, name []byte) bool {
	// A []byte key in a map lookup does not allocate.
	if len(s.names) > 0 && s.names[string(name)] {
		return true
	}
	if len(s.rest) == 0 {
		return false
	}
	path := dir + string(name)
	for _, g := range s.rest {
		if g.match(path) {
			return true
		}
	}
	return false
}

// match tries the pattern on the path and on every part that follows a slash.
func (g glob) match(path string) bool {
	if !strings.HasSuffix(path, g.tail) {
		return false
	}
	for rest := path; ; {
		if (g.slash || !dots(rest)) && matches(g.text, rest) {
			return true
		}
		slash := strings.IndexByte(rest, '/')
		if slash < 0 {
			return false
		}
		rest = rest[slash+1:]
	}
}

// dots reports whether a path starts with the "." or ".." of a folder.
func dots(path string) bool {
	return strings.HasPrefix(path, "./") || strings.HasPrefix(path, "../")
}

// matches compares one text with one pattern, as fnmatch(3) does without flags.
func matches(p, s string) bool {
	// Where to go on when the text stops matching: after the last star, with
	// one more character given to it. Earlier stars never need another try.
	star, from := -1, 0
	i, j := 0, 0
	for j < len(s) {
		if i < len(p) && p[i] == '*' {
			star, from = i+1, j
			i++
			continue
		}
		if i < len(p) {
			c, size := next(s[j:])
			if n, ok := one(p[i:], c, s[j:j+size]); ok {
				i, j = i+n, j+size
				continue
			}
		}
		if star < 0 {
			return false
		}
		_, size := next(s[from:])
		from += size
		i, j = star, from
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

// next is the first character of s. A byte that is not UTF-8 is a character of
// its own, with a value no real one has.
func next(s string) (r rune, size int) {
	r, size = utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 1 {
		return -rune(s[0]), 1
	}
	return r, size
}

// one compares one character with the start of the pattern, and returns how much
// of the pattern it used. text is the character as it stands in the path.
func one(p string, c rune, text string) (n int, ok bool) {
	switch p[0] {
	case '?':
		return 1, true
	case '[':
		if n, in := set(p, c); n > 0 {
			return n, in
		}
		// Without a closing bracket it is an ordinary character.
	case '\\':
		// A backslash at the end matches nothing.
		if len(p) == 1 {
			return 0, false
		}
		p = p[1:]
		n = 1
	}
	if !strings.HasPrefix(p, text) {
		return 0, false
	}
	return n + len(text), true
}

// set reads a set like [a-z] or [!0-9] at the start of p and reports whether c
// is in it. n is its length, or 0 when the bracket is never closed.
func set(p string, c rune) (n int, in bool) {
	i := 1
	not := i < len(p) && (p[i] == '!' || p[i] == '^')
	if not {
		i++
	}
	for first := true; ; first = false {
		if i >= len(p) {
			return 0, false
		}
		// A closing bracket right at the start is a member of the set.
		if p[i] == ']' && !first {
			return i + 1, in != not
		}
		if name, ok := class(p[i:]); ok {
			in = in || inClass(name, c)
			i += len("[:") + len(name) + len(":]")
			continue
		}
		low, size := member(p[i:])
		if size == 0 {
			return 0, false
		}
		i += size
		high := low
		// A dash is a range, unless it is the last one in the set.
		if i+1 < len(p) && p[i] == '-' && p[i+1] != ']' {
			high, size = member(p[i+1:])
			if size == 0 {
				return 0, false
			}
			i += 1 + size
		}
		in = in || (low <= c && c <= high)
	}
}

// member reads one character of a set, which a backslash can come before.
func member(p string) (r rune, size int) {
	if p[0] == '\\' {
		if len(p) == 1 {
			return 0, 0
		}
		r, size = next(p[1:])
		return r, size + 1
	}
	return next(p)
}

// classes are the named sets, as in [[:digit:]].
var classes = map[string]func(rune) bool{
	"alpha":  unicode.IsLetter,
	"digit":  func(r rune) bool { return '0' <= r && r <= '9' },
	"alnum":  func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) },
	"upper":  unicode.IsUpper,
	"lower":  unicode.IsLower,
	"space":  unicode.IsSpace,
	"blank":  func(r rune) bool { return r == ' ' || r == '\t' },
	"punct":  func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) },
	"print":  unicode.IsPrint,
	"graph":  func(r rune) bool { return unicode.IsPrint(r) && r != ' ' },
	"cntrl":  unicode.IsControl,
	"xdigit": func(r rune) bool { return unicode.Is(unicode.ASCII_Hex_Digit, r) },
}

// class reads the name of a class at the start of p: "digit" from "[:digit:]".
func class(p string) (name string, ok bool) {
	rest, ok := strings.CutPrefix(p, "[:")
	if !ok {
		return "", false
	}
	name, _, ok = strings.Cut(rest, ":]")
	return name, ok && classes[name] != nil
}

// inClass reports whether c is in a named set. A byte that is not UTF-8 is in
// none.
func inClass(name string, c rune) bool { return c >= 0 && classes[name](c) }
