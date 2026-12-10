package main

import (
	_ "embed"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/ramblingenzyme/perankh/internal/cli"
	"github.com/ramblingenzyme/perankh/internal/files"
)

//go:embed prime.tmpl
var primeText string

//go:embed onboard.tmpl
var onboardText string

// meanings are Keep a Changelog's, for choosing a category.
var meanings = map[string]string{
	"added":      "new features",
	"changed":    "changes to how existing features behave",
	"deprecated": "features that still work but will be removed",
	"removed":    "features removed",
	"fixed":      "bug fixes",
	"security":   "vulnerabilities fixed",
}

// cmdOnboard prints the steps to set a repository up with thoth, for an
// agent asked to do it. It prints rather than edits, so the user sees each
// change to their agent files.
func cmdOnboard(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	data := map[string]string{"default": strings.Join(coreCategories, ", ")}
	if p, err := openProject(); err == nil && p.declared {
		data["declared"] = files.Display(p.categoriesPath())
	}
	return cli.Render(out, onboardText, data)
}

// cmdPrime prints the agent workflow and the unreleased changes. It is the
// one place the workflow is written down, so a SessionStart hook or a line
// in AGENTS.md points at it instead of copying it.
func cmdPrime(p *project, _ []string, out io.Writer) error {
	if err := cli.Render(out, primeText, nil); err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, c := range p.categories {
		fmt.Fprintf(w, "%s\t%s\n", c, meanings[c])
	}
	w.Flush()
	fmt.Fprint(out, "\n# Unreleased changes\n")
	return cmdLs(p, nil, out)
}
