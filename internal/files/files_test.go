package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	for _, content := range []string{"first\n", "second\n"} {
		if err := Write(path, content); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != content {
			t.Errorf("Write left %q, want %q", b, content)
		}
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
		t.Errorf("Write left mode %v, want 0644: the file is meant to be committed", fi.Mode().Perm())
	}

	if err := Write(filepath.Join(dir, "missing", "f"), "x"); err == nil {
		t.Error("Write into a missing directory succeeded")
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(dir, "sub"), "x"); err == nil {
		t.Error("Write over a directory succeeded")
	}
	assertOnly(t, dir, "CHANGELOG.md", "sub")
}

// TestWriteFails makes the write itself fail, with a file size limit
// smaller than the content, and checks the old file survives whole.
func TestWriteFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := Write(path, "old\n"); err != nil {
		t.Fatal(err)
	}
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 1, Max: limit.Max}); err != nil {
		t.Fatal(err)
	}
	err := Write(path, "much longer than one byte\n")
	createErr := Create(filepath.Join(dir, "new"), "much longer than one byte\n")
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	if err == nil || createErr == nil {
		t.Fatalf("past the file size limit, Write = %v and Create = %v", err, createErr)
	}
	if b, _ := os.ReadFile(path); string(b) != "old\n" {
		t.Errorf("a failed Write left %q, want the old file whole", b)
	}
	assertOnly(t, dir, "f")
}

func TestEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := Edit(path, "new", 0o600, func(tmp string) error { return os.WriteFile(tmp, []byte("edited"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "edited" {
		t.Errorf("Edit left %q, want edit's version", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("Edit left mode %v, want 0600", fi.Mode().Perm())
	}
	for _, edit := range []func(string) error{func(string) error { return os.ErrInvalid }, os.Remove} {
		if err := Edit(path, "bad", 0o600, edit); err == nil {
			t.Error("Edit succeeded without a file to rename")
		}
	}
	if b, _ := os.ReadFile(path); string(b) != "edited" {
		t.Errorf("a refused Edit left %q", b)
	}
	assertOnly(t, dir, "f")
}

func TestCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := Create(path, "first"); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, "second"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Create over a file = %v, want fs.ErrExist", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "first" {
		t.Errorf("Create left %q", b)
	}
}

func TestUp(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	notFound := errors.New("not found")
	at := func(want string, err error) func(string) (string, error) {
		return func(d string) (string, error) {
			if d == want {
				return d, err
			}
			return "", nil
		}
	}
	if got, err := Up(notFound, at(dir, nil)); got != dir || err != nil {
		t.Errorf("Up = %q, %v, want %q", got, err, dir)
	}
	if _, err := Up(notFound, at(dir, os.ErrInvalid)); !errors.Is(err, os.ErrInvalid) {
		t.Errorf("Up = %v, want find's error", err)
	}
	if got, err := Up(notFound, at("nowhere", nil)); got != "" || !errors.Is(err, notFound) {
		t.Errorf("Up finding nothing = %q, %v, want notFound", got, err)
	}
	if err := Create(filepath.Join(dir, "a", ".git"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Up(notFound, at(dir, nil)); !errors.Is(err, notFound) {
		t.Errorf("Up past a repository root = %v, want notFound", err)
	}
	if got, err := Up(notFound, at(filepath.Join(dir, "a"), nil)); got != filepath.Join(dir, "a") || err != nil {
		t.Errorf("Up at a repository root = %q, %v", got, err)
	}
	if err := os.Remove(sub); err != nil {
		t.Fatal(err)
	}
	if _, err := Up(notFound, at(dir, nil)); err == nil {
		t.Error("Up without a working directory succeeded")
	}
}

func TestSlug(t *testing.T) {
	for _, c := range []struct {
		text, want string
		words      int
	}{
		{"Cache: in-process!", "cache-in-process", 0},
		{"  One two three", "one-two", 2},
		{"Été", "été", 6},
		{"?!", "", 0},
	} {
		if got := Slug(c.text, c.words); got != c.want {
			t.Errorf("Slug(%q, %d) = %q, want %q", c.text, c.words, got, c.want)
		}
	}
}

// assertOnly checks dir holds exactly names: no temporary file was left.
func assertOnly(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, " ") != strings.Join(names, " ") {
		t.Errorf("%s holds %q, want only %q", dir, got, names)
	}
}

func TestDisplay(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if got := Display(filepath.Join(dir, "changes", "fixed")); got != filepath.Join("changes", "fixed") {
		t.Errorf("Display inside the working directory = %q", got)
	}
	if got := Display("relative"); got != "relative" {
		t.Errorf("Display of a path Rel can't relate = %q, want it unchanged", got)
	}
	gone := filepath.Join(dir, "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(gone)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if got := Display("/abs/path"); got != "/abs/path" {
		t.Errorf("Display without a working directory = %q, want the path unchanged", got)
	}
}

func TestIsDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{dir: true, file: false, filepath.Join(dir, "missing"): false} {
		if got := IsDir(path); got != want {
			t.Errorf("IsDir(%s) = %v, want %v", path, got, want)
		}
	}
}
