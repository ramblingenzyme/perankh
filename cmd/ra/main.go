// Command ra keeps a project's architecture decision records: numbered MADR
// markdown files with their status in YAML frontmatter.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"perankh/internal/cli"
	"perankh/internal/files"
)

var tool = cli.Tool{
	Name: "ra",
	Commands: []cli.Command{
		{Name: "new", Args: "title", Summary: "write a proposed ADR, print its path", Run: cmdNew},
		{Name: "supersede", Args: "<adr> title", Summary: "write a proposed ADR that replaces an accepted one", Run: cmdSupersede},
		{Name: "amend", Args: "<adr> title", Summary: "write a proposed ADR amending one, which still holds", Run: cmdAmend},
		{Name: "renumber", Args: "<adr>", Summary: "move an ADR to the next free number, fixing links", Run: cmdRenumber},
		{Name: "check", Args: "", Summary: "report bad statuses, broken links and shared numbers", Run: cmdCheck},
		{Name: "ls", Args: "", Summary: "list every ADR with its title and status", Run: cmdLs},
		{Name: "prime", Args: "", Summary: "agent briefing: guidance and current decisions", Run: cmdPrime},
		{Name: "onboard", Args: "", Summary: "steps for an agent setting up ra in a repository", Run: cmdOnboard},
	},
	Footer: "<adr> is a file name like 0009-use-postgres, or its number if unique.",
}

func main() {
	os.Exit(tool.Main())
}

func cmdNew(args []string, out io.Writer) error {
	title := strings.Join(args, " ")
	if title == "" {
		return cli.ErrUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	a, err := set.create(title, "")
	if err != nil {
		return err
	}
	fmt.Fprintln(out, files.Display(a.path))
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
		return cli.ErrUsage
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
	fmt.Fprintln(out, files.Display(a.path))
	return nil
}

func cmdRenumber(args []string, out io.Writer) error {
	if len(args) != 1 {
		return cli.ErrUsage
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
	fmt.Fprintln(out, files.Display(a.path))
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
		return cli.ErrUsage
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
		return errors.New(cli.Count(len(problems), "problem"))
	}
	fmt.Fprintf(out, "%s, no problems\n", cli.Count(len(set.adrs), "ADR"))
	return nil
}

// cmdLs lists every ADR by number, title and status, using the same table
// prime shows for the decisions in force. Unlike prime it carries no
// guidance, so it drops cleanly into a shell.
func cmdLs(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	set, err := openSet()
	if err != nil {
		return err
	}
	adrTable(out, set.adrs)
	return nil
}
