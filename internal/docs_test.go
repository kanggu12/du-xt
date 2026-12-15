package internal

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// guides are the pages that people read. The licenses of others are left as they are.
func guides(t *testing.T) map[string]string {
	t.Helper()
	pages := map[string]string{}
	for _, pattern := range []string{"../*.md", "../docs/*.md", "../.github/*.md"} {
		names, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if filepath.Base(name) == "THIRD_PARTY_NOTICES.md" {
				continue
			}
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			pages[name] = string(b)
		}
	}
	if len(pages) < 8 {
		t.Fatalf("only %d pages were found", len(pages))
	}
	return pages
}

var (
	fenced   = regexp.MustCompile("(?ms)^```.*?^```$")
	heading  = regexp.MustCompile(`(?m)^#{1,6} (.+)$`)
	markdown = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	tagged   = regexp.MustCompile(`(?:href|src|srcset)="([^"]+)"`)
	picture  = regexp.MustCompile(`(?s)<picture>.*?</picture>`)
	named    = regexp.MustCompile(`alt="([^"]*)"`)
	linked   = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

// anchors are the names that GitHub gives to the headings of a page: small letters, a hyphen
// for each space, and nothing of what is neither a letter nor a digit.
func anchors(page string) map[string]bool {
	found := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(fenced.ReplaceAllString(page, ""), -1) {
		var b strings.Builder
		for _, c := range strings.ToLower(linked.ReplaceAllString(m[1], "$1")) {
			switch {
			case unicode.IsLetter(c), unicode.IsDigit(c), c == '-', c == '_':
				b.WriteRune(c)
			case c == ' ':
				b.WriteByte('-')
			}
		}
		found[b.String()] = true
	}
	return found
}

// TestEveryLinkOfTheDocsLeadsSomewhere follows the links between the pages, to their headings,
// and to the pictures.
func TestEveryLinkOfTheDocsLeadsSomewhere(t *testing.T) {
	pages := guides(t)
	links := 0
	for name, page := range pages {
		text := fenced.ReplaceAllString(page, "")
		for _, m := range append(markdown.FindAllStringSubmatch(text, -1), tagged.FindAllStringSubmatch(text, -1)...) {
			to := m[1]
			if strings.Contains(to, "://") {
				continue
			}
			links++
			file, anchor, _ := strings.Cut(to, "#")
			path := name
			if file != "" {
				path = filepath.Join(filepath.Dir(name), file)
			}
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s: %s leads nowhere", name, to)
				continue
			}
			if anchor != "" && !anchors(pages[path])[anchor] {
				t.Errorf("%s: %s has no such heading", name, to)
			}
		}
	}
	if links < 50 {
		t.Errorf("only %d links were found", links)
	}
}

// TestEveryPictureIsThereForBothThemes looks at the pictures of the docs: each has a version
// for dark pages and one for light ones, and says in words what it shows.
func TestEveryPictureIsThereForBothThemes(t *testing.T) {
	used := map[string]bool{}
	for name, page := range guides(t) {
		for _, p := range picture.FindAllString(page, -1) {
			for _, m := range tagged.FindAllStringSubmatch(p, -1) {
				used[filepath.Base(m[1])] = true
			}
			dark, light := strings.Count(p, "-dark."), strings.Count(p, "-light.")
			if dark != 1 || light != 1 {
				t.Errorf("%s: a picture with %d dark and %d light versions: %.120s", name, dark, light, p)
			}
			if m := named.FindStringSubmatch(p); m == nil || len(m[1]) < 5 {
				t.Errorf("%s: a picture without words: %.120s", name, p)
			}
		}
	}
	// What no page shows is left over.
	files, err := filepath.Glob("../docs/assets/*-*.*")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if base := filepath.Base(f); !used[base] && !strings.HasSuffix(base, ".txt") {
			t.Errorf("no page shows %s", f)
		}
	}
}
