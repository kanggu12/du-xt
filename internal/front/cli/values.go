package cli

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/du-xt/internal/core/units"
	"github.com/kanggu12/du-xt/internal/core/visible"
	"github.com/kanggu12/du-xt/internal/engine/snap"
	"github.com/kanggu12/du-xt/internal/front/i18n"
)

// lengthValue is an option that takes a length of time, like 30s, 5m or 1h30m.
type lengthValue time.Duration

func (v *lengthValue) Set(s string) error {
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return errors.New(i18n.T("usage.length"))
	}
	*v = lengthValue(d)
	return nil
}

// String is empty: the help texts say what the default is.
func (v *lengthValue) String() string { return "" }
func (v *lengthValue) Type() string   { return "time" }

// jobsValue is the value of -j.
type jobsValue int

func (v *jobsValue) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return errors.New(i18n.T("usage.jobs"))
	}
	*v = jobsValue(n)
	return nil
}

func (v *jobsValue) String() string { return "" }
func (v *jobsValue) Type() string   { return "n" }

// sampleValue is a number of files, 0 or more.
type sampleValue int

func (v *sampleValue) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return errors.New(i18n.T("usage.sample"))
	}
	*v = sampleValue(n)
	return nil
}

func (v *sampleValue) String() string { return "" }
func (v *sampleValue) Type() string   { return "n" }

// sizeValue is an option that takes a size. text is how it was written.
type sizeValue struct {
	n    int64
	text string
	set  bool
}

func (v *sizeValue) Set(s string) (err error) {
	if v.n, err = units.Parse(s); err != nil {
		return wrongSize(err)
	}
	v.text, v.set = s, true
	return nil
}

func (v *sizeValue) String() string { return "" }
func (v *sizeValue) Type() string   { return "size" }

// wrongSize says what is wrong with a size in the language in use.
func wrongSize(err error) error {
	if errors.Is(err, units.ErrLarge) {
		return errors.New(i18n.T("usage.size-large"))
	}
	return errors.New(i18n.T("usage.size"))
}

// unusable says why a file cannot be used as a saved scan.
func unusable(name string, err error) error {
	name = visible.Text(name)
	var version snap.VersionError
	switch {
	case errors.As(err, &version):
		return i18n.E("error.version", name, int(version))
	case errors.Is(err, snap.ErrDamaged):
		return i18n.E("error.damaged", name)
	}
	return err
}

// quoted is a path as it can be typed in a shell again.
func quoted(path string) string {
	plain := func(r rune) bool {
		return r > 0x7f || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || strings.ContainsRune("/._-+,:@%=", r)
	}
	if strings.TrimFunc(path, plain) == "" && !strings.ContainsFunc(path, func(r rune) bool { return !plain(r) }) {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
