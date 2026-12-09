// Command ra keeps a project's architecture decision records: numbered MADR
// markdown files with their status in YAML frontmatter.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
)

type command struct {
	name, args, summary string
	run                 func(args []string, out io.Writer) error
}

var commands = []command{
	{"new", "title", "write a proposed ADR, print its path", cmdNew},
	{"supersede", "<adr> title", "write a proposed ADR that replaces an accepted one", cmdSupersede},
	{"amend", "<adr> title", "write a proposed ADR amending one, which still holds", cmdAmend},
	{"renumber", "<adr>", "move an ADR to the next free number, fixing links", cmdRenumber},
	{"check", "", "report bad statuses, broken links and shared numbers", cmdCheck},
	{"prime", "", "agent briefing: guidance and current decisions", cmdPrime},
	{"onboard", "", "steps for an agent setting up ra in a repository", cmdOnboard},
}

// errUsage from a command makes run print that command's usage line.
var errUsage = errors.New("usage")

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ra:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage())
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		return fmt.Errorf("unknown command %q\n%s", args[0], usage())
	}
	c := commands[i]
	// ra has no flags, so without this "ra new -h" would write an ADR titled -h.
	if slices.ContainsFunc(args[1:], func(a string) bool { return a == "-h" || a == "-help" || a == "--help" }) {
		return fmt.Errorf("usage: ra %s\n%s", strings.TrimSpace(c.name+" "+c.args), c.summary)
	}
	err := c.run(args[1:], out)
	if errors.Is(err, errUsage) {
		return fmt.Errorf("usage: ra %s", strings.TrimSpace(c.name+" "+c.args))
	}
	return err
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: ra <command> [args]\n\n")
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		fmt.Fprintf(w, "  %s %s\t%s\n", c.name, c.args, c.summary)
	}
	w.Flush()
	b.WriteString("\n<adr> is a file name like 0009-use-postgres, or its number if unique.")
	return b.String()
}

func cmdNew(args []string, out io.Writer) error {
	title := strings.Join(args, " ")
	if title == "" {
		return errUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	a, err := set.create(title, "")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, display(a.path))
	return nil
}

func cmdSupersede(args []string, out io.Writer) error {
	return follow(args, out, "superseded", "Replaces", func(_, a *adr) string {
		return "superseded by " + a.link()
	})
}

func cmdAmend(args []string, out io.Writer) error {
	return follow(args, out, "amended", "Amends", func(old, a *adr) string {
		if _, amended := old.amendments(); amended {
			return old.status + ", " + a.link()
		}
		return "amended by " + a.link()
	})
}

// follow writes a proposed ADR that begins by naming the one in args[0],
// then gives that one the status the new ADR earns it.
func follow(args []string, out io.Writer, verb, intro string, status func(old, a *adr) string) error {
	if len(args) < 2 {
		return errUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	old, err := set.resolve(args[0])
	if err != nil {
		return err
	}
	if _, amended := old.amendments(); old.status != "accepted" && !amended {
		return fmt.Errorf("%s is %s, and only an accepted or amended ADR can be %s; edit a proposed one directly", old.name, quoteStatus(old.status), verb)
	}
	a, err := set.create(strings.Join(args[1:], " "), intro+" "+old.link()+".")
	if err != nil {
		return err
	}
	// The new file goes first so a failure here never leaves the old ADR
	// pointing at nothing.
	if err := old.setStatus(status(old, a)); err != nil {
		os.Remove(a.path)
		return err
	}
	fmt.Fprintln(out, display(a.path))
	return nil
}

func cmdRenumber(args []string, out io.Writer) error {
	if len(args) != 1 {
		return errUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	a, err := set.resolve(args[0])
	if err != nil {
		return err
	}
	prose, err := set.renumber(a, set.next())
	if err != nil {
		return err
	}
	fmt.Fprintln(out, display(a.path))
	if len(prose) > 0 {
		fmt.Fprintf(out, "\nThese lines mention the old number outside a link, so ra can't tell which ADR they mean. Check them by hand:\n")
		for _, p := range prose {
			fmt.Fprintln(out, p)
		}
	}
	return nil
}

func cmdCheck(args []string, out io.Writer) error {
	if len(args) > 0 {
		return errUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	problems := set.check()
	for _, p := range problems {
		fmt.Fprintln(out, p)
	}
	if len(problems) > 0 {
		return errors.New(count(len(problems), "problem"))
	}
	fmt.Fprintf(out, "%s, no problems\n", count(len(set.adrs), "ADR"))
	return nil
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
