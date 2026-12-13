package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestExitCodes(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		code int
		// out and errOut are text the two streams have to contain. An empty
		// one has to stay empty.
		out, errOut string
	}{
		{"version", []string{"version"}, exitDone, "duxt ", ""},
		{"version as an option", []string{"--version"}, exitDone, "duxt ", ""},
		{"help", []string{"--help"}, exitDone, "duxt [folder ...]", ""},
		{"an option that does not exist", []string{"--no-such-option"}, exitUsage, "", "--no-such-option"},
		{"a word too many", []string{"version", "now"}, exitUsage, "", "now"},
		// There is no scan yet, so a folder is an error.
		{"a folder", []string{"."}, exitIncomplete, "", errNotYet.Error()},
		{"a folder named like no command", []string{"vresion"}, exitIncomplete, "", errNotYet.Error()},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(c.args, &out, &errOut); code != c.code {
				t.Errorf("exit code %d, want %d", code, c.code)
			}
			for _, s := range []struct{ stream, got, want string }{{"stdout", out.String(), c.out}, {"stderr", errOut.String(), c.errOut}} {
				if !strings.Contains(s.got, s.want) || (s.want == "" && s.got != "") {
					t.Errorf("%s is %q, want %q in it", s.stream, s.got, s.want)
				}
			}
		})
	}
}
