package macro

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// globPaths implements shell-style *, ?, [] and recursive ** matching with
// dotfiles matched only by an explicitly dotted pattern segment. Directory
// symlinks are not followed while walking.
func globPaths(pattern string) []string {
	pattern = filepath.ToSlash(pattern)
	if !strings.Contains(pattern, "**") {
		matches, _ := filepath.Glob(filepath.FromSlash(pattern))
		out := make([]string, 0, len(matches))
		for _, m := range matches {
			if dotRulesOK(pattern, filepath.ToSlash(m)) {
				out = append(out, filepath.ToSlash(filepath.Clean(m)))
			}
		}
		sort.Strings(out)
		return out
	}
	parts := strings.Split(pattern, "/")
	baseParts := []string{}
	for _, p := range parts {
		if p == "**" {
			break
		}
		baseParts = append(baseParts, p)
	}
	base := "."
	if len(baseParts) > 0 {
		b := strings.Join(baseParts, "/")
		if b != "" {
			base = b
		}
	} else if strings.HasPrefix(pattern, "/") {
		base = "/"
	}
	var out []string
	_ = filepath.WalkDir(filepath.FromSlash(base), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		slash := filepath.ToSlash(path)
		if path != filepath.FromSlash(base) {
			rel, rerr := filepath.Rel(filepath.FromSlash(base), path)
			if rerr == nil {
				slash = filepath.ToSlash(rel)
				if strings.HasPrefix(pattern, "/") {
					slash = "/" + slash
				}
			}
		} else if strings.HasPrefix(pattern, "/") {
			slash = "/"
		}
		if matchDoubleStar(pattern, slash) && dotRulesOK(pattern, slash) {
			out = append(out, slash)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func matchDoubleStar(pattern, name string) bool {
	p := strings.Split(filepath.ToSlash(pattern), "/")
	n := strings.Split(filepath.ToSlash(name), "/")
	return matchParts(p, n)
}

func matchParts(p, n []string) bool {
	if len(p) == 0 {
		return len(n) == 0
	}
	if p[0] == "**" {
		if matchParts(p[1:], n) {
			return true
		}
		if len(n) > 0 {
			return matchParts(p, n[1:])
		}
		return false
	}
	if len(n) == 0 {
		return false
	}
	ok, _ := filepath.Match(p[0], n[0])
	if !ok {
		return false
	}
	return matchParts(p[1:], n[1:])
}

func dotRulesOK(pattern, name string) bool {
	p := strings.Split(filepath.ToSlash(pattern), "/")
	n := strings.Split(filepath.ToSlash(name), "/")
	if len(p) != len(n) {
		return true
	}
	for i := range p {
		if strings.HasPrefix(n[i], ".") && n[i] != "." && n[i] != ".." && !strings.HasPrefix(p[i], ".") && p[i] != "**" {
			return false
		}
	}
	return true
}

func cleanFiles(pathsArg, globsArg, exceptArg string) (int, error) {
	var paths, globs, except []string
	if pathsArg != "" {
		_ = json.Unmarshal([]byte(pathsArg), &paths)
	}
	if globsArg != "" {
		_ = json.Unmarshal([]byte(globsArg), &globs)
	}
	if exceptArg != "" {
		_ = json.Unmarshal([]byte(exceptArg), &except)
	}
	all := append([]string{}, paths...)
	for _, g := range globs {
		all = append(all, globPaths(g)...)
	}
	count := 0
	seen := map[string]bool{}
	for _, p := range all {
		clean := filepath.Clean(filepath.FromSlash(p))
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if exceptMatch(except, clean) {
			continue
		}
		info, err := os.Lstat(clean)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, err
		}
		if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		if err := os.Remove(clean); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return count, err
		}
		count++
	}
	return count, nil
}

func exceptMatch(patterns []string, path string) bool {
	for _, pat := range patterns {
		if filepath.Clean(filepath.FromSlash(pat)) == path {
			return true
		}
		if matchDoubleStar(pat, filepath.ToSlash(path)) {
			return true
		}
	}
	return false
}
