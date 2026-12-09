package files

import (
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
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	if err == nil {
		t.Fatal("Write past the file size limit succeeded")
	}
	if b, _ := os.ReadFile(path); string(b) != "old\n" {
		t.Errorf("a failed Write left %q, want the old file whole", b)
	}
	assertOnly(t, dir, "f")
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
