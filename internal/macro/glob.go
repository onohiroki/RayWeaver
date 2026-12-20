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
	pattern = normalizeGlobPattern(filepath.ToSlash(pattern))
	if pattern == "" {
		return []string{}
	}
	if !strings.Contains(pattern, "**") {
		matches, _ := filepath.Glob(filepath.FromSlash(pattern))
		out := make([]string, 0, len(matches))
		for _, m := range matches {
			slash := filepath.ToSlash(m)
			if matchParts(splitGlobPath(pattern), splitGlobPath(slash)) {
				out = append(out, filepath.ToSlash(filepath.Clean(m)))
			}
		}
		sort.Strings(out)
		return out
	}
	base := globWalkBase(pattern)
	var out []string
	root := filepath.FromSlash(base)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		slash := filepath.ToSlash(path)
		if base == "." && slash == "." {
			return nil
		}
		if matchParts(splitGlobPath(pattern), splitGlobPath(slash)) {
			out = append(out, slash)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func normalizeGlobPattern(pattern string) string {
	for strings.HasPrefix(pattern, "./") {
		pattern = pattern[2:]
	}
	if pattern == "" {
		return "."
	}
	return pattern
}

func splitGlobPath(path string) []string {
	if path == "/" {
		return []string{""}
	}
	return strings.Split(path, "/")
}

func globWalkBase(pattern string) string {
	parts := splitGlobPath(pattern)
	absolute := strings.HasPrefix(pattern, "/")
	var literal []string
	start := 0
	if absolute {
		start = 1
	}
	for i := start; i < len(parts); i++ {
		if segmentHasGlobMeta(parts[i]) {
			break
		}
		literal = append(literal, parts[i])
	}
	if absolute {
		if len(literal) == 0 {
			return "/"
		}
		return "/" + strings.Join(literal, "/")
	}
	if len(literal) == 0 {
		return "."
	}
	return strings.Join(literal, "/")
}

func segmentHasGlobMeta(segment string) bool {
	return strings.ContainsAny(segment, "*?[")
}

func matchParts(p, n []string) bool {
	if len(p) == 0 {
		return len(n) == 0
	}
	if p[0] == "**" {
		if matchParts(p[1:], n) {
			return true
		}
		if len(n) > 0 && !isHiddenSegment(n[0]) {
			return matchParts(p, n[1:])
		}
		return false
	}
	if len(n) == 0 {
		return false
	}
	if isHiddenSegment(n[0]) && !strings.HasPrefix(p[0], ".") {
		return false
	}
	ok, _ := filepath.Match(p[0], n[0])
	if !ok {
		return false
	}
	return matchParts(p[1:], n[1:])
}

func isHiddenSegment(segment string) bool {
	return strings.HasPrefix(segment, ".") && segment != "." && segment != ".."
}

// matchDoubleStar is kept for except matching (no filesystem walk).
func matchDoubleStar(pattern, name string) bool {
	return matchParts(splitGlobPath(normalizeGlobPattern(pattern)), splitGlobPath(filepath.ToSlash(name)))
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
	slashPath := filepath.ToSlash(path)
	for _, pat := range patterns {
		cleanPat := filepath.Clean(filepath.FromSlash(pat))
		if cleanPat == path {
			return true
		}
		if matchDoubleStar(pat, slashPath) {
			return true
		}
	}
	return false
}
