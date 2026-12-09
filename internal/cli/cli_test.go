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
		{nil, "", "usage: tool <command> [args]\n\n  echo text  print text\n  fail       always fail\n\ntext is anything"},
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
