package macro

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed lib/*.rb
var builtinLibs embed.FS

// sourceFS exposes the embedded compatibility shims and files under root (the
// main script's directory or cwd for stdin). Absolute paths and paths that
// escape root are rejected.
type sourceFS struct {
	root     string
	realRoot string
}

func newSourceFS(root string) *sourceFS {
	abs, err := filepath.Abs(root)
	if err == nil {
		root = abs
	}
	root = filepath.Clean(root)
	realRoot := root
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		realRoot = resolved
	}
	return &sourceFS{root: root, realRoot: realRoot}
}

func (s *sourceFS) ReadFile(name string) ([]byte, error) {
	n := filepath.ToSlash(name)
	if data, ok := builtinSource(n); ok {
		return data, nil
	}
	p, err := s.resolve(n)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (s *sourceFS) Stat(name string) (fs.FileInfo, error) {
	n := filepath.ToSlash(name)
	if _, ok := builtinSource(n); ok {
		return builtinFileInfo{name: path.Base(n), size: int64(len(mustBuiltin(n)))}, nil
	}
	p, err := s.resolve(n)
	if err != nil {
		return nil, err
	}
	return os.Stat(p)
}

func builtinSource(name string) ([]byte, bool) {
	switch name {
	case "json.rb", "yaml.rb", "csv.rb":
		data, err := builtinLibs.ReadFile("lib/" + name)
		if err != nil {
			return nil, false
		}
		return data, true
	default:
		return nil, false
	}
}

func mustBuiltin(name string) []byte {
	data, _ := builtinSource(name)
	return data
}

func (s *sourceFS) resolve(name string) (string, error) {
	name = filepath.FromSlash(name)
	var p string
	if filepath.IsAbs(name) {
		p = filepath.Clean(name)
	} else {
		p = filepath.Join(s.root, name)
	}
	rel, err := filepath.Rel(s.root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", os.ErrNotExist
	}
	// Resolve symlinks after the lexical check so a symlink inside the script
	// directory cannot pull in files outside the permitted root.
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	realRel, err := filepath.Rel(s.realRoot, real)
	if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) || filepath.IsAbs(realRel) {
		return "", os.ErrNotExist
	}
	return real, nil
}

type builtinFileInfo struct {
	name string
	size int64
}

func (f builtinFileInfo) Name() string       { return f.name }
func (f builtinFileInfo) Size() int64        { return f.size }
func (f builtinFileInfo) Mode() fs.FileMode  { return 0o444 }
func (f builtinFileInfo) ModTime() time.Time { return time.Unix(0, 0) }
func (f builtinFileInfo) IsDir() bool        { return false }
func (f builtinFileInfo) Sys() any           { return nil }
