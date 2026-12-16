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
		problems = append(problems, fmt.Sprintf("%s:%d has an Unreleased section; move each entry into changes/ with thoth add <category> <bump> text, then delete the section", files.Display(cl.path), cl.unreleased))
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
// couldn't place: each must have a bump and plain text.
func (p *project) changeProblems() []string {
	var problems []string
	for _, c := range p.changes {
		report := func(problem string) {
			problems = append(problems, files.Display(c.path)+": "+problem)
		}
		switch {
		case c.bump == "":
			report(fmt.Sprintf("no bump; begin the file with the lines ---, bump: patch (or %s), ---", strings.Join(bumps, ", ")))
		case !slices.Contains(bumps, c.bump):
			report(fmt.Sprintf("bump %q isn't one of: %s", c.bump, strings.Join(bumps, ", ")))
		}
		if c.text == "" {
			report("empty; write the change, or delete the file")
			continue
		}
		if strings.HasPrefix(c.text, "- ") || strings.HasPrefix(c.text, "* ") {
			report("starts with a list marker; remove it, since a release adds one")
		}
		for line := range strings.SplitSeq(c.text, "\n") {
			if strings.HasPrefix(line, "#") {
				report("has a heading line; a release puts each change under its category's heading, so write plain text")
				break
			}
		}
	}
	return problems
}
