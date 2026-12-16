// Package i18n holds the words duxt shows people, in English and Korean. English
// is the default; Korean is used when the locale says so (LC_ALL, LC_MESSAGES or
// LANG starting with "ko"), or when DUXT_LANG is "ko".
//
// What other programs read is the same in every language: the JSON, CSV and
// Prometheus output and the lines in du's format.
package i18n

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Lang is a language code: "en" or "ko".
type Lang string

const (
	// English is the default.
	English Lang = "en"
	// Korean is used for a Korean locale.
	Korean Lang = "ko"
)

// current is the language in use. Init sets it at startup.
var current = English

// Detect picks the language from the environment. DUXT_LANG wins, then the POSIX
// order LC_ALL, LC_MESSAGES, LANG.
func Detect(lookup func(string) (string, bool)) Lang {
	for _, k := range []string{"DUXT_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		v, ok := lookup(k)
		if !ok || v == "" {
			continue
		}
		// "ko_KR.UTF-8" is the language, the country and the encoding. Another
		// language can start with the same letters, as Konkani does with "kok".
		if i := strings.IndexAny(v, "_.@-"); i >= 0 {
			v = v[:i]
		}
		if strings.EqualFold(v, "ko") || strings.EqualFold(v, "korean") {
			return Korean
		}
		// The first variable that is set decides, as setlocale(3) does.
		return English
	}
	return English
}

// Init detects the language from the process environment.
func Init() { current = Detect(os.LookupEnv) }

// Set uses a language, for tests.
func Set(l Lang) { current = l }

// T returns the text for key in the current language, formatted with args. A key
// that is in no catalog is shown as it is, which the catalog test finds.
func T(key string, args ...any) string { return in(current, key, args...) }

// in is T in a language.
func in(l Lang, key string, args ...any) string {
	s, ok := catalogs[l][key]
	if !ok {
		s = key
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// TN is T for a count n. English has a form of its own for 1, in the key with
// ".one" at the end.
func TN(key string, n int, args ...any) string {
	if _, ok := catalogs[current][key+".one"]; ok && n == 1 {
		return T(key+".one", args...)
	}
	return T(key, args...)
}

// message is an error whose text is in the catalogs.
type message struct {
	key  string
	args []any
}

// Error is the text in the current language.
func (m *message) Error() string { return T(m.key, m.args...) }

// E is an error with the text for key.
func E(key string, args ...any) error { return &message{key, args} }

// Plain is the text of an error for programs, which is the same in every language.
func Plain(err error) string {
	if m := (*message)(nil); errors.As(err, &m) {
		return in(English, m.key, m.args...)
	}
	return err.Error()
}

// catalogs has the texts of each language by key.
var catalogs = map[Lang]map[string]string{English: en, Korean: ko}
