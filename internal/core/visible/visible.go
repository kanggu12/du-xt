// Package visible makes file names safe to show. A name can hold anything but a
// slash and a zero byte, and a terminal acts on some of it: an escape sequence
// can write the clipboard, retitle the window or move the cursor, and a
// direction override shows a name backwards. Others cannot be seen at all, and two
// names that differ in one look the same. Each such character is written out
// instead, as \x1b or \u202e.
package visible

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text returns s with every control character written out: the C0 controls (line
// breaks and tabs too), DEL, the C1 controls, the direction overrides and
// isolates, the characters that are not seen, and bytes that are not UTF-8. A name
// with none comes back as it is.
func Text(s string) string { return write(s, func(r rune) bool { return unsafeRune(r) || unseen(r) }) }

// Exact returns s as Text does, for a name that has to be told from all others: what looks
// like a space and is another character is written out, and so are what only changes how the
// one before it looks and spaces at the end. A backslash is two, so that a name that has the
// four characters of \x20 in it is told from one with a space.
func Exact(s string) string {
	end := len(strings.TrimRight(s, " "))
	return write(strings.ReplaceAll(s[:end], `\`, `\\`), func(r rune) bool { return unsafeRune(r) || unseen(r) || alike(r) }) + strings.Repeat(`\x20`, len(s)-end)
}

// write returns s with the control characters, the bytes that are not UTF-8 and the runes of
// odd written out.
func write(s string, odd func(r rune) bool) string {
	// Most names have nothing to write out, so they are not copied.
	i := firstOdd(s, odd)
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	b.WriteString(s[:i])
	for i < len(s) {
		c := s[i]
		// The C0 controls, ESC among them, and DEL.
		if c < 0x20 || c == 0x7f {
			fmt.Fprintf(&b, `\x%02x`, c)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		// A byte that is not UTF-8: some terminals take 0x9b for the start of
		// an escape sequence.
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, c)
		case odd(r) && r > 0xffff:
			fmt.Fprintf(&b, `\U%08x`, r)
		case odd(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// firstOdd is the index of the first byte that write has to write out, or -1.
func firstOdd(s string, odd func(r rune) bool) int {
	for i := 0; i < len(s); {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return i
		}
		if c < 0x80 {
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || odd(r) {
			return i
		}
		i += size
	}
	return -1
}

// unsafeRune reports the characters above ASCII that act rather than show: the
// C1 controls (U+0080 to U+009F), the bidirectional embeddings, overrides and
// isolates, which reorder what follows them on a line, and the direction marks,
// which move what stands next to them.
func unsafeRune(r rune) bool {
	return (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) ||
		r == 0x200e || r == 0x200f || r == 0x061c
}

// unseen reports the characters that take no room on a screen, or look like a space, and
// that no name needs: the soft hyphen, the fillers of Hangul, the spaces of no width, and
// the line and paragraph separators. The two joiners stay, as emojis and some scripts are
// written with them.
func unseen(r rune) bool {
	switch r {
	case 0x00ad, 0x115f, 0x1160, 0x180e, 0x200b, 0x2028, 0x2029, 0x2060, 0x3164, 0xfeff, 0xffa0:
		return true
	}
	return false
}

// alike reports the characters that a name can be meant to have, and that nobody sees: the
// other spaces and the empty pattern of Braille, those that only say how others are written, as
// the two joiners do, and what picks another form of the character before it.
func alike(r rune) bool {
	return r > 0x7f && unicode.Is(unicode.Zs, r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Variation_Selector, r) ||
		r == 0x034f || r == 0x17b4 || r == 0x17b5 || r == 0x2800
}
