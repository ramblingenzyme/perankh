// Package e2e is the harness the tools' end-to-end tests share: build the
// binary once, run it in a temporary project, and read and write that
// project's files behind the tool's back, as a hand edit or merge would.
package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Main builds the package in the working directory, which for a test is
// the package under test, names the binary in *bin, runs the tests and
// removes the binary. It returns the exit code for TestMain to pass to
// os.Exit. m is a *testing.M.
//
// With GOCOVERDIR set, the binary is built for coverage, and every run of
// it writes counters there for go tool covdata. go test -cover can't count
// them: it reports only the test binary's own code, and the tools' code
// runs in the child.
func Main(m interface{ Run() int }, name string, bin *string) int {
	dir, err := os.MkdirTemp("", name+"-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	*bin = filepath.Join(dir, name)
	build := []string{"build", "-o", *bin}
	if cover := os.Getenv("GOCOVERDIR"); cover != "" {
		if err := os.MkdirAll(cover, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		build = append(build, "-cover")
	}
	if out, err := exec.Command("go", append(build, ".")...).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building %s: %v\n%s", name, err, out)
		return 1
	}
	return m.Run()
}

// Run runs bin in dir and returns what it printed, stdout and stderr
// together, as a person would see it.
func Run(tb testing.TB, bin, dir string, args ...string) (string, error) {
	tb.Helper()
	c := exec.Command(bin, args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	return string(out), err
}

// MustRun is Run for a call the test expects to succeed: it fails the test
// otherwise, with the output.
func MustRun(tb testing.TB, bin, dir string, args ...string) string {
	tb.Helper()
	out, err := Run(tb, bin, dir, args...)
	if err != nil {
		tb.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, out)
	}
	return out
}

// Read returns the content of path, failing the test if it can't.
func Read(tb testing.TB, path string) string {
	tb.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return string(b)
}

// Write puts content at path, creating its directories, failing the test
// if it can't.
func Write(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatal(err)
	}
}

// Git runs git in dir as a fixed author, ignoring the user's and system's
// git config, so a test behaves the same on every machine. The error
// carries git's output.
func Git(dir string, args ...string) error {
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %w\n%s", args, err, out)
	}
	return nil
}
