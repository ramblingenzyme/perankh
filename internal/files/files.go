// Package files finds, names and writes the files the tools keep in a
// repository.
package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Write replaces path with content through a rename, so a failed write
// leaves the old file whole rather than truncated. The file is 0644: the
// tools write files meant to be committed.
func Write(path, content string) error {
	return Edit(path, content, 0o644, func(string) error { return nil })
}

// Edit is Write for content that takes more than one step: edit can change
// or check the temporary file, and an error from it leaves path alone.
func Edit(path, content string, mode fs.FileMode, edit func(tmp string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(content)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return err
	}
	if err := edit(tmp.Name()); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Create writes a new file, failing with fs.ErrExist if path is taken. A
// failed write leaves nothing behind.
func Create(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(path)
	}
	return err
}

// Up calls find on the working directory and each one above it until one
// returns a path or an error. If none does, the error is notFound. It stops
// at the repository root, the directory holding .git, which is a file in a
// worktree or submodule: anything above belongs to some other project.
func Up(notFound error, find func(dir string) (string, error)) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		path, err := find(dir)
		if path != "" || err != nil {
			return path, err
		}
		_, err = os.Stat(filepath.Join(dir, ".git"))
		if err == nil || dir == filepath.Dir(dir) {
			return "", notFound
		}
		dir = filepath.Dir(dir)
	}
}

// Slug makes a file name of text's first words, lowercase and joined by
// dashes; 0 takes them all. It is "" for text with no letters or digits.
func Slug(text string, words int) string {
	fields := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if words > 0 {
		fields = fields[:min(words, len(fields))]
	}
	return strings.Join(fields, "-")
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
