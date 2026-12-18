package macro

import (
	"os"
)

func atomicWriteFile(path string, data []byte) error {
	dir := "."
	if d := dirOf(path); d != "" {
		dir = d
	}
	tmp, err := os.CreateTemp(dir, ".rayweave-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(name, 0o644)
	if err := os.Rename(name, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func dirOf(path string) string {
	i := len(path) - 1
	for i >= 0 && path[i] != '/' && path[i] != '\\' {
		i--
	}
	if i < 0 {
		return ""
	}
	if i == 0 {
		if path[0] == '/' {
			return "/"
		}
		return ""
	}
	return path[:i]
}
