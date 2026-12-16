package visible

import "testing"

func TestControlsAreWrittenOut(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// Nothing to write out: the same text.
		{"notes", "notes"},
		{"한글 이름 · déjà", "한글 이름 · déjà"},
		// OSC 52 writes the clipboard.
		{"x\x1b]52;c;aGk=\x07y", `x\x1b]52;c;aGk=\x07y`},
		{"new\nline\ttab\r", `new\x0aline\x09tab\x0d`},
		{"\x7f", `\x7f`},
		// The C1 form of an escape, as a character and as a byte that is not
		// UTF-8.
		{"a\u009b31mb", `a\u009b31mb`},
		{"a\x9bb", `a\x9bb`},
		// A direction override shows what follows backwards.
		{"evil\u202egnp.exe", `evil\u202egnp.exe`},
		{"a\u200fb\u061cc", `a\u200fb\u061cc`},
		// Two names that look the same.
		{"log\u200bs", `log\u200bs`},
		{"\u3164", `\u3164`},
		{"a\u00adb\ufeff\u2028", `a\u00adb\ufeff\u2028`},
		// One emoji of several, which is seen.
		{"👨\u200d👩\u200d👧", "👨\u200d👩\u200d👧"},
	} {
		if got := Text(c.in); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func FuzzTextLeavesNoControl(f *testing.F) {
	for _, s := range []string{"notes", "x\x1b]52;c;aGk=\x07y", "a\x9bb", "e\u202ef"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Text(s)
		if i := firstUnsafe(out); i >= 0 {
			t.Fatalf("%q came out as %q, with a control at %d", s, out, i)
		}
	})
}
