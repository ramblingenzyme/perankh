package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// recorder stands in for a *testing.T, to test the helpers' failures: its
// Fatal records the message and ends the goroutine, as the real one does.
type recorder struct {
	testing.TB
	msg string
}

func (r *recorder) Helper() {}

func (r *recorder) Fatal(args ...any) {
	r.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

func (r *recorder) Fatalf(format string, args ...any) {
	r.msg = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// fatal runs f against a recorder and returns what it failed with, or ""
// if it didn't.
func fatal(f func(t testing.TB)) string {
	r := &recorder{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		f(r)
	}()
	<-done
	return r.msg
}

type runner struct{ ran bool }

func (r *runner) Run() int {
	r.ran = true
	return 3
}

func TestMainBuildsAndRuns(t *testing.T) {
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	stderr := os.Stderr
	os.Stderr = devNull
	defer func() { os.Stderr = stderr }()

	dir := t.TempDir()
	Write(t, filepath.Join(dir, "go.mod"), "module hello\n")
	Write(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() { println(\"hello\") }\n")
	t.Chdir(dir)
	var bin string
	r := &runner{}
	if code := Main(r, "hello", &bin); code != 3 || !r.ran {
		t.Errorf("Main = %d, ran %v; want the tests' code, 3, after running them", code, r.ran)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Errorf("Main left the binary at %s", bin)
	}

	cover := filepath.Join(dir, "cover")
	t.Setenv("GOCOVERDIR", cover)
	r = &runner{}
	if code := Main(r, "hello", &bin); code != 3 || !r.ran || !isDir(cover) {
		t.Errorf("Main with GOCOVERDIR = %d, ran %v; want 3 after running, with %s created", code, r.ran, cover)
	}
	t.Setenv("GOCOVERDIR", filepath.Join(dir, "main.go", "cover"))
	if code := Main(&runner{}, "hello", &bin); code != 1 {
		t.Errorf("Main with a GOCOVERDIR it can't create = %d, want 1", code)
	}
	t.Setenv("GOCOVERDIR", "")

	Write(t, filepath.Join(dir, "main.go"), "package main\n\nbroken\n")
	r = &runner{}
	if code := Main(r, "hello", &bin); code != 1 || r.ran {
		t.Errorf("Main of a package that doesn't build = %d, ran %v; want 1 without running", code, r.ran)
	}

	t.Setenv("TMPDIR", filepath.Join(dir, "missing"))
	if code := Main(&runner{}, "hello", &bin); code != 1 {
		t.Errorf("Main without a temporary directory = %d, want 1", code)
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	if out := MustRun(t, "/bin/sh", dir, "-c", "pwd; echo err >&2"); !strings.HasSuffix(out, filepath.Base(dir)+"\nerr\n") {
		t.Errorf("MustRun should run in dir and return stdout and stderr together, got %q", out)
	}
	msg := fatal(func(tb testing.TB) { tb.Helper(); MustRun(tb, "/bin/sh", dir, "-c", "echo why; exit 2") })
	if !strings.Contains(msg, "sh [-c echo why; exit 2]: exit status 2\nwhy") {
		t.Errorf("MustRun of a failing command should fail the test with its output, got %q", msg)
	}
}

func TestReadWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "f")
	Write(t, path, "content")
	if got := Read(t, path); got != "content" {
		t.Errorf("Read after Write = %q", got)
	}
	if msg := fatal(func(tb testing.TB) { tb.Helper(); Read(tb, filepath.Join(dir, "missing")) }); msg == "" {
		t.Error("Read of a missing file didn't fail the test")
	}
	if msg := fatal(func(tb testing.TB) { tb.Helper(); Write(tb, filepath.Join(path, "under-a-file"), "x") }); msg == "" {
		t.Error("Write under a file didn't fail the test")
	}
	if msg := fatal(func(tb testing.TB) { tb.Helper(); Write(tb, filepath.Join(dir, "a"), "x") }); msg == "" {
		t.Error("Write over a directory didn't fail the test")
	}
}

func TestGit(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		if err := Git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := Git(dir, "log", "--format=%an"); err != nil {
		t.Fatal(err)
	}
	if err := Git(dir, "nonsense"); err == nil || !strings.Contains(err.Error(), "git [nonsense]") {
		t.Errorf("a failing git call should say what ran, got %v", err)
	}
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}
