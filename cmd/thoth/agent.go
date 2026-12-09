package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"perankh/internal/cli"
	"perankh/internal/files"
)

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
	first := fmt.Sprintf(`Create changes/categories at the repository root: the project's
   categories, one per line, in the order a release lists them. Propose
   thoth's default, %s, and ask the user what to change.
   The file also keeps changes/ in git once a release empties it`, strings.Join(coreCategories, ", "))
	if p, err := openProject(); err == nil && p.declared {
		first = fmt.Sprintf("Skip: the categories are listed in %s", files.Display(p.categoriesPath()))
	}
	fmt.Fprintf(out, `# Setting up thoth in this repository

thoth keeps the project's changelog: each change a user would notice is a
file in changes/, and a release collects them into CHANGELOG.md. A file
per change means branches never conflict over the changelog.

1. %s
2. Run thoth check. If CHANGELOG.md has an Unreleased section, move each of
   its entries into changes/ with thoth add <category> <bump> text, then
   delete it
3. Have agents load the workflow at session start. Show the user the change
   before making it.
   - Claude Code: add this SessionStart hook to .claude/settings.json,
     keeping any hooks already there:
     {"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "thoth prime"}]}]}}
   - Other agents: add this line to AGENTS.md:
     Run `+"`thoth prime`"+` before starting work.
4. Run thoth check in CI or a pre-commit hook, so a malformed change fails
   before it merges
`, first)
	return nil
}

// cmdPrime prints the agent workflow and the unreleased changes. It is the
// one place the workflow is written down, so a SessionStart hook or a line
// in AGENTS.md points at it instead of copying it.
func cmdPrime(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	p, err := openProject()
	if err != nil {
		return err
	}
	fmt.Fprint(out, `# Changelog: one file per change, released into CHANGELOG.md

- When you make a change a user would notice, record it in the same commit: thoth add <category> <bump> text
- Bump major if the change breaks something users rely on, minor if it adds something, else patch. Before 1.0, each lands one level lower: major takes 0.4.2 to 0.5.0
- Write for users: what they can now do, or what behaves differently. Not how it was done, and no task IDs or commit hashes
- Skip refactors, tests, internal renames and anything else users can't see
- Use the categories below; list a new one in changes/categories only with the user's agreement
- To correct an unreleased change, edit its file; to drop it, delete the file
- Never edit a released section of CHANGELOG.md: a correction goes in a new change
- Only the user releases: run thoth release only when asked
- After editing changes/ or a merge: thoth check, which names the fix for each problem

# Categories
`)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, c := range p.categories {
		fmt.Fprintf(w, "%s\t%s\n", c, meanings[c])
	}
	w.Flush()
	fmt.Fprint(out, "\n# Unreleased changes\n")
	return p.list(out)
}
