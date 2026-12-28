// Package cli runs a command-line tool from a table of commands: dispatch,
// the usage text a bare run prints, and -h.
package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"text/template"
)

// Command is one row of a tool's table. Args is its argument line as usage
// shows it, like "<adr> <title>" or "[version]"; Summary says what it does. Neighbours with the
// same Args and Summary share a line in the command list, as "link|unlink".
// Group, set on the first command of a group, is the heading above it there.
type Command struct {
	Group, Name, Args, Summary string
	Run                        func(args []string, out io.Writer) error
}

// ErrUsage makes the tool print a command's usage line instead of an error,
// when the command's Run returns it.
var ErrUsage = errors.New("usage")

// Tool is a command-line tool: its name, its commands, and Footer, printed
// after the command list to explain arguments the commands share. With
// Flags, commands take flags and answer -h themselves, starting from Help.
type Tool struct {
	Name     string
	Commands []Command
	Footer   string
	Flags    bool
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

// Run runs the command args[0] names with the rest of args, or prints the
// version for -v or --version, or every command for -h or --help. With no arguments or an unknown command, the error
// lists every command.
func (t *Tool) Run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(t.usage())
	}
	if slices.Contains([]string{"-v", "-version", "--version"}, args[0]) {
		fmt.Fprintln(out, t.Name, version())
		return nil
	}
	if IsHelp(args[0]) {
		fmt.Fprintln(out, t.usage())
		return nil
	}
	i := slices.IndexFunc(t.Commands, func(c Command) bool { return c.Name == args[0] })
	if i < 0 {
		return fmt.Errorf("unknown command %q\n%s", args[0], t.usage())
	}
	c := t.Commands[i]
	// With no flags, "release -h" would otherwise release version -h. Only
	// the first argument counts, so free text, like a title, can mention -h.
	if !t.Flags && len(args) > 1 && IsHelp(args[1]) {
		fmt.Fprintln(out, t.Help(c.Name))
		return nil
	}
	err := c.Run(args[1:], out)
	if errors.Is(err, ErrUsage) {
		line, _, _ := strings.Cut(t.Help(c.Name), "\n")
		if t.Flags {
			line += fmt.Sprintf("\n%s %s -h for details", t.Name, c.Name)
		}
		return errors.New(line)
	}
	return err
}

// IsHelp reports whether arg asks for help, in any spelling package flag takes.
func IsHelp(arg string) bool {
	return slices.Contains([]string{"-h", "-help", "--help"}, arg)
}

// Help is the named command's usage line and summary.
func (t *Tool) Help(name string) string {
	c := t.Commands[slices.IndexFunc(t.Commands, func(c Command) bool { return c.Name == name })]
	return fmt.Sprintf("usage: %s %s\n%s", t.Name, strings.TrimSpace(c.Name+" "+c.Args), c.Summary)
}

// Render writes text, a text/template, filled in from data. It panics on
// text that doesn't parse, since the tools embed theirs.
func Render(out io.Writer, text string, data any) error {
	return template.Must(template.New("").Parse(text)).Execute(out, data)
}

// version is the module version Go stamps into the binary: the tag for go
// install @v1.2.0, one derived from the commit for a build in the repository.
func version() string {
	v := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		v = info.Main.Version
	}
	return cmp.Or(v, "(unknown version)")
}

func (t *Tool) usage() string {
	var b strings.Builder
	flags := ""
	if t.Flags {
		flags = "[flags] "
	}
	fmt.Fprintf(&b, "usage: %s <command> %s[args]\n\n", t.Name, flags)
	// Not a tabwriter: a heading would end its columns, and each group would
	// line up on its own.
	type row struct{ group, usage, summary string }
	var rows []row
	width := 0
	for i := 0; i < len(t.Commands); {
		c := t.Commands[i]
		names := []string{c.Name}
		for i++; i < len(t.Commands) && t.Commands[i].Group == "" && t.Commands[i].Args == c.Args && t.Commands[i].Summary == c.Summary; i++ {
			names = append(names, t.Commands[i].Name)
		}
		usage := strings.TrimSpace(strings.Join(names, "|") + " " + c.Args)
		rows = append(rows, row{c.Group, usage, c.Summary})
		width = max(width, len(usage))
	}
	for i, r := range rows {
		if r.group != "" {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString(r.group + ":\n")
		}
		fmt.Fprintf(&b, "  %-*s  %s\n", width, r.usage, r.summary)
	}
	b.WriteString("\n")
	if t.Footer != "" {
		b.WriteString(t.Footer + "\n")
	}
	fmt.Fprintf(&b, "Run %s -v for its version.", t.Name)
	return b.String()
}

// Count phrases n of noun, adding an s unless n is 1: "1 problem", "3 ADRs".
func Count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// With makes a command's Run out of one that works on what open loads, like
// a project. Fewer than lo arguments, or more than hi unless it's negative,
// is a usage error.
func With[T any](open func() (T, error), lo, hi int, run func(v T, args []string, out io.Writer) error) func([]string, io.Writer) error {
	return func(args []string, out io.Writer) error {
		if len(args) < lo || hi >= 0 && len(args) > hi {
			return ErrUsage
		}
		v, err := open()
		if err != nil {
			return err
		}
		return run(v, args, out)
	}
}

// Report prints a check's problems and fails if there are any; otherwise it
// says what was checked, like "3 ADRs".
func Report(out io.Writer, problems []string, checked string) error {
	for _, p := range problems {
		fmt.Fprintln(out, p)
	}
	if len(problems) > 0 {
		return errors.New(Count(len(problems), "problem"))
	}
	fmt.Fprintf(out, "%s, no problems\n", checked)
	return nil
}
