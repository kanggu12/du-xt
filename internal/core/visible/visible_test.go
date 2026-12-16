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

// TestAnExactNameIsTheOnlyOne has names that Text shows alike, and some that nothing is to be
// done about.
func TestAnExactNameIsTheOnlyOne(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"notes", "notes"},
		{"한글 이름 · déjà", "한글 이름 · déjà"},
		{"app ", `app\x20`},
		{" a  b  ", ` a  b\x20\x20`},
		{`app\x20`, `app\\x20`},
		{"\\\x1b", `\\\x1b`},
		{"a\u00a0b\u3000c\u2003", `a\u00a0b\u3000c\u2003`},
		{"👨\u200d👩", `👨\u200d👩`},
		{"a\ufe0f\u034f\u2064", `a\ufe0f\u034f\u2064`},
		{"a\U000e0020\U000e0100", `a\U000e0020\U000e0100`},
		{"a\u2800\u17b4\u206a\ufff9", `a\u2800\u17b4\u206a\ufff9`},
		{"evil\u202egnp.exe\x9b", `evil\u202egnp.exe\x9b`},
	} {
		if got := Exact(c.in); got != c.want {
			t.Errorf("Exact(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func FuzzExactTellsNamesApart(f *testing.F) {
	for _, s := range [][2]string{{"app ", `app\x20`}, {"\\\x1b", `\x1b`}, {"a\u00a0", "a "}, {"\x9b", "\u009b"}, {"a\ufe0f", "a"}, {"\U000e0020", "\ue0020"}} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if a != b && Exact(a) == Exact(b) {
			t.Fatalf("%q and %q are both %q", a, b, Exact(a))
		}
	})
}

func FuzzTextLeavesNoControl(f *testing.F) {
	for _, s := range []string{"notes", "x\x1b]52;c;aGk=\x07y", "a\x9bb", "e\u202ef"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Text(s)
		if i := firstOdd(out, unsafeRune); i >= 0 {
			t.Fatalf("%q came out as %q, with a control at %d", s, out, i)
		}
	})
}
