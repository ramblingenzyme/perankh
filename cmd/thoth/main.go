// Command thoth keeps a project's changelog: one markdown file per change
// under changes/<category>/, collected into CHANGELOG.md at each release.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/ramblingenzyme/perankh/internal/cli"
	"github.com/ramblingenzyme/perankh/internal/files"
)

var tool = cli.Tool{
	Name: "thoth",
	Commands: []cli.Command{
		{Name: "add", Args: "<category> <bump> text", Summary: "write an unreleased change, print its path", Run: overProject(3, -1, cmdAdd)},
		{Name: "ls", Args: "", Summary: "list unreleased changes by category", Run: overProject(0, 0, cmdLs)},
		{Name: "release", Args: "[-n] [version]", Summary: "move unreleased changes into CHANGELOG.md; without a version, bump the newest; with -n, print the section without writing",
			Run: cmdRelease},
		{Name: "notes", Args: "<version>", Summary: "print a released section's body, for gh release create --notes-file",
			Run: overProject(1, 1, cmdNotes)},
		{Name: "check", Args: "", Summary: "report malformed changes, non-version ## headings and misordered releases", Run: overProject(0, 0, cmdCheck)},
		{Name: "prime", Args: "", Summary: "agent briefing: workflow and unreleased changes", Run: overProject(0, 0, cmdPrime)},
		{Name: "onboard", Args: "", Summary: "steps for an agent setting up thoth in a repository", Run: cmdOnboard},
	},
	Footer: "<category> is one listed in changes/categories, by default: " + strings.Join(coreCategories, ", ") +
		"\n<bump> is major if the change breaks something users rely on, minor if it adds something, else patch",
}

func main() {
	os.Exit(tool.Main())
}

func overProject(lo, hi int, run func(p *project, args []string, out io.Writer) error) func([]string, io.Writer) error {
	return cli.With(openProject, lo, hi, run)
}

func cmdAdd(p *project, args []string, out io.Writer) error {
	if !slices.Contains(p.categories, args[0]) {
		return fmt.Errorf("%q isn't a category; use one of: %s, or list a new one in %s", args[0], strings.Join(p.categories, ", "), files.Display(p.categoriesPath()))
	}
	if !slices.Contains(bumps, args[1]) {
		return fmt.Errorf("%q isn't a bump; use major if the change breaks something users rely on, minor if it adds something, else patch", args[1])
	}
	if strings.TrimSpace(strings.Join(args[2:], " ")) == "" {
		return errors.New("the change has no text; say what changed for users")
	}
	path, err := p.add(args[0], args[1], strings.Join(args[2:], " "))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, files.Display(path))
	return nil
}

func cmdLs(p *project, _ []string, out io.Writer) error {
	if len(p.changes) == 0 {
		fmt.Fprintln(out, "no unreleased changes")
		return nil
	}
	fmt.Fprintf(out, "%s\n\n", p.upcoming())
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	category := ""
	for _, c := range p.changes {
		if c.category != category {
			if category != "" {
				fmt.Fprintln(w)
			}
			category = c.category
			fmt.Fprintln(w, heading(category))
		}
		fmt.Fprintf(w, "  %s\t%s\t%s\n", c.bump, files.Display(c.path), firstLine(c.text))
	}
	return w.Flush()
}

func cmdRelease(args []string, out io.Writer) error {
	preview := slices.Contains(args, "-n")
	rest := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "-n" })
	if len(rest) > 1 {
		return cli.ErrUsage
	}
	p, err := openProject()
	if err != nil {
		return err
	}
	if preview {
		var b strings.Builder
		if err := p.preview(strings.Join(rest, ""), &b); err != nil {
			return err
		}
		return page(out, b.String())
	}
	version, err := p.release(strings.Join(rest, ""))
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "released %s with %s into %s\n", version, cli.Count(len(p.changes), "change"), files.Display(p.changelog()))
	tag := vStyle("v", version)
	fmt.Fprintf(out, "now tag it and publish:\n"+
		"  git tag %s && git push --tags\n"+
		"  gh release create %s --notes-file <(thoth notes %s)\n"+
		"then git fetch --tags\n", tag, tag, version)
	return nil
}

// page shows text through $PAGER (default less) when out is a terminal, and
// writes it straight otherwise, so agents and pipes never wait on a pager.
func page(out io.Writer, text string) error {
	f, ok := out.(*os.File)
	pager, set := os.LookupEnv("PAGER")
	if !set {
		pager = "less"
	}
	if !ok || !term.IsTerminal(int(f.Fd())) || pager == "" || pager == "cat" {
		_, err := io.WriteString(out, text)
		return err
	}
	// Through sh so PAGER can carry arguments, as git does. LESS=FRX, git's
	// default too, makes less exit at once when the text fits one screen.
	c := exec.Command("sh", "-c", pager)
	c.Stdin, c.Stdout, c.Stderr = strings.NewReader(text), f, os.Stderr
	c.Env = os.Environ()
	if _, set := os.LookupEnv("LESS"); !set {
		c.Env = append(c.Env, "LESS=FRX")
	}
	if err := c.Run(); err != nil {
		return fmt.Errorf("pager %q: %w; set PAGER=cat to print without one", pager, err)
	}
	return nil
}

func cmdNotes(p *project, args []string, out io.Writer) error {
	return p.notes(args[0], out)
}

func cmdCheck(p *project, _ []string, out io.Writer) error {
	problems, err := p.check()
	if err != nil {
		return err
	}
	return cli.Report(out, problems, cli.Count(len(p.changes), "unreleased change"))
}
