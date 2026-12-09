// Package files writes the files the tools keep in a repository, and names
// them the way a person working there would.
package files

import (
	"errors"
	"os"
	"path/filepath"
)

// Write replaces path with content through a rename, so a failed write
// leaves the old file whole rather than truncated. The file is 0644: the
// tools write files meant to be committed.
func Write(path, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(content)
	if err := errors.Join(werr, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Display shortens path to one relative to the working directory, which is
// what a person or agent will type back.
func Display(path string) string {
	wd, err := os.Getwd()
	if err != nil {
		return path
	}
	if rel, err := filepath.Rel(wd, path); err == nil {
		return rel
	}
	return path
}

// IsDir reports whether path is a directory, following symlinks.
func IsDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}
