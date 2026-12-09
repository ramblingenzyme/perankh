// Package cli runs a flagless command-line tool from a table of commands:
// dispatch, the usage text a bare run prints, and -h.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
)

// Command is one row of a tool's table. Args is its argument line as usage
// shows it, like "<adr> title"; Summary says what it does.
type Command struct {
	Name, Args, Summary string
	Run                 func(args []string, out io.Writer) error
}

// ErrUsage makes the tool print a command's usage line instead of an error,
// when the command's Run returns it.
var ErrUsage = errors.New("usage")

// Tool is a command-line tool: its name, its commands, and Footer, printed
// after the command list to explain arguments the commands share.
type Tool struct {
	Name     string
	Commands []Command
	Footer   string
}

// Main runs the command os.Args names and returns the exit code for
// main to pass to os.Exit: on error, 1, after printing the error to stderr
// prefixed with the tool's name.
func (t *Tool) Main() int {
	if err := t.Run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, t.Name+":", err)
		return 1
	}
	return 0
}

// Run runs the command args[0] names with the rest of args. With no
// arguments or an unknown command, the error lists every command.
func (t *Tool) Run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(t.usage())
	}
	i := slices.IndexFunc(t.Commands, func(c Command) bool { return c.Name == args[0] })
	if i < 0 {
		return fmt.Errorf("unknown command %q\n%s", args[0], t.usage())
	}
	c := t.Commands[i]
	line := fmt.Sprintf("usage: %s %s", t.Name, strings.TrimSpace(c.Name+" "+c.Args))
	// With no flags, "release -h" would otherwise release version -h. Only
	// the first argument counts, so free text, like a title, can mention -h.
	if len(args) > 1 && slices.Contains([]string{"-h", "-help", "--help"}, args[1]) {
		return fmt.Errorf("%s\n%s", line, c.Summary)
	}
	err := c.Run(args[1:], out)
	if errors.Is(err, ErrUsage) {
		return errors.New(line)
	}
	return err
}

func (t *Tool) usage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "usage: %s <command> [args]\n\n", t.Name)
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, c := range t.Commands {
		fmt.Fprintf(w, "  %s %s\t%s\n", c.Name, c.Args, c.Summary)
	}
	w.Flush()
	if t.Footer != "" {
		b.WriteString("\n" + t.Footer)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Count phrases n of noun, adding an s unless n is 1: "1 problem", "3 ADRs".
func Count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
