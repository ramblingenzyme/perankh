package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

func tool(footer string) *Tool {
	return &Tool{
		Name: "tool",
		Commands: []Command{
			{Name: "echo", Args: "text", Summary: "print text", Run: func(args []string, out io.Writer) error {
				if len(args) == 0 {
					return ErrUsage
				}
				_, err := fmt.Fprintln(out, strings.Join(args, " "))
				return err
			}},
			{Name: "fail", Summary: "always fail", Run: func([]string, io.Writer) error {
				return errors.New("failed")
			}},
		},
		Footer: footer,
	}
}

func TestRun(t *testing.T) {
	cases := []struct {
		args []string
		out  string
		err  string
	}{
		{nil, "", "usage: tool <command> [args]\n       tool -v | --version\n\n  echo text  print text\n  fail       always fail\n\ntext is anything"},
		{[]string{"nope"}, "", "unknown command \"nope\"\nusage: tool <command>"},
		{[]string{"echo", "-h"}, "", "usage: tool echo text\nprint text"},
		{[]string{"echo", "--help"}, "", "usage: tool echo text\nprint text"},
		{[]string{"echo", "the", "-h", "flag"}, "the -h flag\n", ""},
		{[]string{"echo"}, "", "usage: tool echo text"},
		{[]string{"fail"}, "", "failed"},
		{[]string{"fail", "-help"}, "", "usage: tool fail\nalways fail"},
	}
	for _, c := range cases {
		var out strings.Builder
		err := tool("text is anything").Run(c.args, &out)
		if out.String() != c.out {
			t.Errorf("Run(%q) printed %q, want %q", c.args, out.String(), c.out)
		}
		switch {
		case c.err == "" && err != nil:
			t.Errorf("Run(%q): unexpected error %v", c.args, err)
		case c.err != "" && (err == nil || !strings.HasPrefix(err.Error(), c.err)):
			t.Errorf("Run(%q) = %v, want an error starting %q", c.args, err, c.err)
		}
	}
	if err := tool("").Run(nil, io.Discard); strings.HasSuffix(err.Error(), "\n") || !strings.HasSuffix(err.Error(), "always fail") {
		t.Errorf("usage without a footer should end at the last command:\n%q", err)
	}
}

func TestRunWithFlags(t *testing.T) {
	flagged := tool("")
	flagged.Flags = true
	for _, c := range []struct{ args, want string }{
		{"", "usage: tool <command> [flags] [args]\n       tool -v | --version\n\n  echo text"},
		{"echo", "usage: tool echo text\ntool echo -h for details"},
		{"fail -h", "failed"},
	} {
		if err := flagged.Run(strings.Fields(c.args), io.Discard); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("Run(%q) = %v, want an error starting %q", c.args, err, c.want)
		}
	}
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"-v", "-version", "--version"} {
		var out strings.Builder
		if err := tool("").Run([]string{arg}, &out); err != nil || len(strings.Fields(out.String())) < 2 || !strings.HasPrefix(out.String(), "tool ") {
			t.Errorf("Run(%q) = %v, printed %q, want the tool's name and version", arg, err, out.String())
		}
	}
}

func TestRender(t *testing.T) {
	var out strings.Builder
	if err := Render(&out, "in {{.}}\n", "docs"); err != nil || out.String() != "in docs\n" {
		t.Errorf("Render = %v, wrote %q", err, out.String())
	}
}

func TestMainExitCode(t *testing.T) {
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	args, stdout, stderr := os.Args, os.Stdout, os.Stderr
	os.Stdout, os.Stderr = devNull, devNull
	defer func() { os.Args, os.Stdout, os.Stderr = args, stdout, stderr }()
	for line, want := range map[string]int{"echo hi": 0, "fail": 1} {
		os.Args = append([]string{"tool"}, strings.Fields(line)...)
		if got := tool("").Main(); got != want {
			t.Errorf("Main with %q returned %d, want %d", line, got, want)
		}
	}
}

func TestCount(t *testing.T) {
	for n, want := range map[int]string{0: "0 problems", 1: "1 problem", 2: "2 problems"} {
		if got := Count(n, "problem"); got != want {
			t.Errorf("Count(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestWith(t *testing.T) {
	failing := errors.New("can't open")
	open := func() (string, error) { return "opened", nil }
	for _, c := range []struct {
		open   func() (string, error)
		lo, hi int
		want   error
	}{
		{open, 2, 2, nil},
		{open, 0, -1, nil},
		{open, 3, -1, ErrUsage},
		{open, 0, 1, ErrUsage},
		{func() (string, error) { return "", failing }, 0, -1, failing},
	} {
		err := With(c.open, c.lo, c.hi, func(v string, args []string, out io.Writer) error {
			_, err := fmt.Fprintln(out, v, args)
			return err
		})([]string{"a", "b"}, io.Discard)
		if !errors.Is(err, c.want) {
			t.Errorf("With %d to %d arguments, given 2: %v, want %v", c.lo, c.hi, err, c.want)
		}
	}
}

func TestReport(t *testing.T) {
	var out strings.Builder
	if err := Report(&out, nil, "3 ADRs"); err != nil || out.String() != "3 ADRs, no problems\n" {
		t.Errorf("Report without problems = %v, printed %q", err, out.String())
	}
	out.Reset()
	if err := Report(&out, []string{"bad", "worse"}, ""); err == nil || err.Error() != "2 problems" || out.String() != "bad\nworse\n" {
		t.Errorf("Report of two problems = %v, printed %q", err, out.String())
	}
}
