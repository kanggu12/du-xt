//go:build linux

package fstree

import (
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
)

// names are the file names in the random trees. Most of them go wrong in a tool
// that passes paths through a shell, a line of text or a JSON string.
var names = []string{
	"a", "b", "c", "data", "log.1",
	"two words", " lead", "trail ",
	"-rf", "--help",
	"new\nline", "tab\there", "bell\a", "\x1b[31mred",
	`quote"d`, `it's`, `back\slash`, "*", "?", "[x]",
	"$(touch PWNED)", "`touch PWNED`", "a;b", "a&b", "#c",
	"한글", "é", "é",
	// Not UTF-8: allowed in a file name, not in JSON.
	"\xff\xfe", "latin1-\xe9",
}

// Random does steps random operations on the tree. The same seed gives the same
// tree.
func (tr *Tree) Random(seed uint64, steps int) {
	tr.t.Helper()
	r := rand.New(rand.NewPCG(seed, 1))
	// What is there now. Folders start with the tree itself.
	dirs, files := []string{"."}, []string{}
	// free picks a path nothing has yet, in a random folder.
	free := func() string {
		for {
			p := filepath.Join(dirs[r.IntN(len(dirs))], names[r.IntN(len(names))])
			if !slices.Contains(dirs, p) && !slices.Contains(files, p) {
				return p
			}
			// Every name in the folder may be taken: go one deeper.
			if r.IntN(4) == 0 {
				d := filepath.Join(p, names[r.IntN(len(names))])
				if slices.Contains(dirs, p) && !slices.Contains(dirs, d) && !slices.Contains(files, d) {
					return d
				}
			}
		}
	}
	// size is mostly small, as files are, and sometimes many blocks.
	size := func() int64 {
		if r.IntN(5) == 0 {
			return r.Int64N(600_000)
		}
		return r.Int64N(9_000)
	}
	for range steps {
		// Operations on a file wait until there is one.
		op := r.IntN(12)
		if len(files) == 0 && op > 4 {
			op = 0
		}
		switch op {
		case 0, 1, 2:
			p := free()
			tr.File(p, size())
			files = append(files, p)
		case 3, 4:
			p := free()
			tr.Dir(p)
			dirs = append(dirs, p)
		case 5, 6:
			p := files[r.IntN(len(files))]
			tr.Append(p, size())
		case 7:
			tr.Resize(files[r.IntN(len(files))], size())
		case 8:
			tr.Punch(files[r.IntN(len(files))], 4096*r.Int64N(20), 4096*(1+r.Int64N(20)))
		case 9, 10:
			p := free()
			tr.Link(files[r.IntN(len(files))], p)
			files = append(files, p)
		case 11:
			switch {
			// Now and then a whole folder moves, with all that is in it.
			case r.IntN(3) == 0 && len(dirs) > 1:
				from := dirs[1+r.IntN(len(dirs)-1)]
				to := free()
				// Not into itself.
				if to == from || strings.HasPrefix(to, from+"/") {
					continue
				}
				tr.must(tr.root.Rename(from, to))
				move(dirs, from, to)
				move(files, from, to)
			default:
				i := r.IntN(len(files))
				tr.must(tr.root.Remove(files[i]))
				files = slices.Delete(files, i, i+1)
			}
		}
	}
	tr.Settle()
}

// move renames from to to in a list of paths, with everything below it.
func move(paths []string, from, to string) {
	for i, p := range paths {
		if p == from {
			paths[i] = to
		} else if rest, ok := strings.CutPrefix(p, from+"/"); ok {
			paths[i] = to + "/" + rest
		}
	}
}
