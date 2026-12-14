// Package visible makes file names safe to show. A name can hold anything but a
// slash and a zero byte, and a terminal acts on some of it: an escape sequence
// can write the clipboard, retitle the window or move the cursor, and a
// direction override shows a name backwards. Each such character is written out
// instead, as \x1b or \u202e.
package visible

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Text returns s with every control character written out: the C0 controls (line
// breaks and tabs too), DEL, the C1 controls, the direction overrides and
// isolates, and bytes that are not UTF-8. A name with none comes back as it is.
func Text(s string) string {
	// Most names have nothing to write out, so they are not copied.
	i := firstUnsafe(s)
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
		case unsafeRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// firstUnsafe is the index of the first byte Text has to write out, or -1.
func firstUnsafe(s string) int {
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
		if (r == utf8.RuneError && size == 1) || unsafeRune(r) {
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
