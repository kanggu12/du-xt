// Package i18n holds the words duxt shows people, in English and Korean. English
// is the default; Korean is used when the locale says so (LC_ALL, LC_MESSAGES or
// LANG starting with "ko"), or when DUXT_LANG is "ko".
//
// What other programs read is the same in every language: the JSON, CSV and
// Prometheus output and the lines in du's format.
package i18n

import (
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
func T(key string, args ...any) string {
	s, ok := catalogs[current][key]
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

// catalogs has the texts of each language by key.
var catalogs = map[Lang]map[string]string{English: en, Korean: ko}
