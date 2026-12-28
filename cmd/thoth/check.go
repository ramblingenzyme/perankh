package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/files"
)

// check lists what would make a release come out wrong: a change that
// renders badly, a hand-kept Unreleased section, a ## heading that isn't a
// version, and release headings that repeat or run out of order. Each
// problem names its fix. release refuses on any of them, so the two never
// disagree.
func (p *project) check() ([]string, error) {
	problems := p.changeProblems()
	cl, err := p.readChangelog()
	if err != nil {
		return nil, err
	}
	if cl.unreleased > 0 {
		problems = append(problems, fmt.Sprintf("%s:%d has an Unreleased section; move each entry into changes/ with thoth add <category> <bump> <text>, then delete the section", files.Display(cl.path), cl.unreleased))
	}
	for i, r := range cl.releases {
		at := fmt.Sprintf("%s:%d", files.Display(cl.path), r.line)
		if _, ok := numbers(r.version); !ok {
			problems = append(problems, fmt.Sprintf("%s: %s isn't a version, but every ## heading is a release; make it ### under a release, or remove it", at, strings.TrimSpace(cl.lines[r.line-1])))
			continue
		}
		if first, _ := cl.find(r.version); cl.releases[first].line != r.line {
			problems = append(problems, fmt.Sprintf("%s: %s repeats the section at line %d; merge the two", at, r.version, cl.releases[first].line))
			continue
		}
		if i > 0 && older(cl.releases[i-1].version, r.version) {
			problems = append(problems, fmt.Sprintf("%s: %s is listed below %s, which is older; newest goes first", at, r.version, cl.releases[i-1].version))
		}
	}
	return problems, nil
}

// changeProblems lists the changes a release would render wrong, or
// couldn't place, each prefixed with its file.
func (p *project) changeProblems() []string {
	var problems []string
	for _, c := range p.changes {
		for _, problem := range c.problems() {
			problems = append(problems, files.Display(c.path)+": "+problem)
		}
	}
	return problems
}

// problems lists what's wrong with one change: it must have a bump and plain
// text. add runs it before writing, so add never writes what check rejects.
func (c *change) problems() []string {
	var problems []string
	switch {
	case c.bump == "":
		problems = append(problems, fmt.Sprintf("no bump; begin the file with the lines ---, bump: patch (or %s), ---", strings.Join(bumps, ", ")))
	case !slices.Contains(bumps, c.bump):
		problems = append(problems, fmt.Sprintf("bump %q isn't one of: %s; use major if the change breaks something users rely on, minor if it adds something, else patch", c.bump, strings.Join(bumps, ", ")))
	}
	if c.text == "" {
		return append(problems, "no text; say what changed for users")
	}
	if strings.HasPrefix(c.text, "- ") || strings.HasPrefix(c.text, "* ") {
		problems = append(problems, "starts with a list marker; remove it, since a release adds one")
	}
	for line := range strings.SplitSeq(c.text, "\n") {
		if strings.HasPrefix(line, "#") {
			problems = append(problems, "has a heading line; a release puts each change under its category's heading, so write plain text")
			break
		}
	}
	return problems
}
