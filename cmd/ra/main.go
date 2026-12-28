// Command ra keeps a project's architecture decision records: numbered MADR
// markdown files with their status in YAML frontmatter.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/cli"
	"github.com/ramblingenzyme/perankh/internal/files"
)

var tool = cli.Tool{
	Name: "ra",
	Commands: []cli.Command{
		{Name: "new", Args: "<title>", Summary: "write a proposed ADR, print its path", Run: overSet(1, -1, cmdNew)},
		{Name: "supersede", Args: "<adr> <title>", Summary: "write a proposed ADR that replaces an accepted one", Run: overSet(2, -1, cmdSupersede)},
		{Name: "amend", Args: "<adr> <title>", Summary: "write a proposed ADR amending one, which still holds", Run: overSet(2, -1, cmdAmend)},
		{Name: "renumber", Args: "<adr>", Summary: "move an ADR to the next free number, fixing links", Run: overSet(1, 1, cmdRenumber)},
		{Name: "check", Args: "", Summary: "report bad statuses, broken links, missing sections and shared numbers", Run: overSet(0, 0, cmdCheck)},
		{Name: "ls", Args: "", Summary: "list every ADR with its title and status", Run: overSet(0, 0, cmdLs)},
		{Name: "prime", Args: "", Summary: "agent briefing: guidance and current decisions", Run: overSet(0, 0, cmdPrime)},
		{Name: "onboard", Args: "", Summary: "steps for an agent setting up ra in a repository", Run: cmdOnboard},
	},
	Footer: "<adr> is a file name like 0009-use-postgres, or its number if unique.",
}

func main() {
	os.Exit(tool.Main())
}

func overSet(lo, hi int, run func(set *set, args []string, out io.Writer) error) func([]string, io.Writer) error {
	return cli.With(openSet, lo, hi, run)
}

func cmdNew(set *set, args []string, out io.Writer) error {
	title := strings.Join(args, " ")
	if title == "" {
		return cli.ErrUsage
	}
	a, err := set.create(title, "")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, files.Display(a.path))
	return nil
}

func cmdSupersede(set *set, args []string, out io.Writer) error {
	return follow(set, args, out, "superseded", "Replaces", func(_, a *adr) string {
		return "superseded by " + a.link()
	})
}

func cmdAmend(set *set, args []string, out io.Writer) error {
	return follow(set, args, out, "amended", "Amends", func(old, a *adr) string {
		if old.amended() {
			return old.status + ", " + a.link()
		}
		return "amended by " + a.link()
	})
}

// follow writes a proposed ADR that begins by naming the one in args[0],
// then gives that one the status the new ADR earns it.
func follow(set *set, args []string, out io.Writer, verb, intro string, status func(old, a *adr) string) error {
	old, err := set.resolve(args[0])
	if err != nil {
		return err
	}
	if old.status != "accepted" && !old.amended() {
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
	fmt.Fprintln(out, files.Display(a.path))
	return nil
}

func cmdRenumber(set *set, args []string, out io.Writer) error {
	a, err := set.resolve(args[0])
	if err != nil {
		return err
	}
	prose, err := set.renumber(a)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, files.Display(a.path))
	if len(prose) > 0 {
		fmt.Fprintf(out, "\nThese lines mention the old number outside a link, so ra can't tell which ADR they mean. Check them by hand:\n")
		for _, p := range prose {
			fmt.Fprintln(out, p)
		}
	}
	return nil
}

func cmdCheck(set *set, _ []string, out io.Writer) error {
	return cli.Report(out, set.check(), cli.Count(len(set.adrs), "ADR"))
}

// cmdLs lists every ADR by number, title and status, using the same table
// prime shows for the decisions in force. Unlike prime it carries no
// guidance, so it drops cleanly into a shell.
func cmdLs(set *set, _ []string, out io.Writer) error {
	adrTable(out, set.adrs)
	return nil
}
