package pax

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Files lists the leaf paths in the staging directory, relative to it.
//
// Files, symlinks, and empty directories are returned. Intermediate
// directories are omitted.
func (p *Package) Files() ([]string, error) {
	root := p.stagingDir
	if root == "" {
		return nil, nil
	}

	var result []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		if !entry.IsDir() {
			result = append(result, rel)
			return nil
		}

		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			result = append(result, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(result)
	return result, nil
}

// Exclude removes staged paths matching the exclude patterns.
func (p *Package) Exclude() error {
	patterns := p.Attrs.Strings("excludes")
	if len(patterns) == 0 {
		return nil
	}

	root := p.stagingDir
	if root == "" {
		return nil
	}

	installDir := root
	if prefix := p.Attrs.String("prefix"); prefix != "" {
		installDir = filepath.Join(root, prefix)
	}
	if _, err := os.Stat(installDir); err != nil {
		return nil
	}

	return filepath.WalkDir(installDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == installDir {
			return nil
		}

		rel, err := filepath.Rel(installDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		for _, pattern := range patterns {
			matched, err := matchGlob(pattern, rel)
			if err != nil {
				return err
			}
			if !matched {
				continue
			}
			if err := os.RemoveAll(path); err != nil {
				return err
			}
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		return nil
	})
}

// matchGlob matches Ruby-style File.fnmatch patterns. Unlike path.Match, "*"
// matches path separators, matching File.fnmatch's default behavior.
func matchGlob(pattern, name string) (bool, error) {
	var b strings.Builder
	b.WriteString("^")

	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '\\':
			if i+1 < len(pattern) {
				i++
				b.WriteString(regexp.QuoteMeta(string(pattern[i])))
			} else {
				b.WriteString(`\\`)
			}
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			start := i + 1
			negated := start < len(pattern) && (pattern[start] == '!' || pattern[start] == '^')
			if negated {
				start++
			}
			end := start
			for end < len(pattern) && pattern[end] != ']' {
				end++
			}
			if end >= len(pattern) || end == start {
				// Unterminated or empty class; treat '[' literally.
				b.WriteString(`\[`)
				continue
			}
			b.WriteString("[")
			if negated {
				b.WriteString("^")
			}
			for k := start; k < end; k++ {
				ch := pattern[k]
				if ch == '\\' || ch == ']' || ch == '[' {
					b.WriteByte('\\')
				}
				b.WriteByte(ch)
			}
			b.WriteString("]")
			i = end
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")

	return regexp.MatchString(b.String(), name)
}
