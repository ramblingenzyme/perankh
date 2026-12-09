package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"perankh/internal/files"
)

// check lists what would make a release come out wrong: a change that
// renders badly, a hand-kept Unreleased section, release headings that
// repeat or run out of order, and a released section edited since its tag.
// Each problem names its fix.
func (p *project) check() ([]string, error) {
	problems := p.changeProblems()
	cl, err := p.readChangelog()
	if err != nil {
		return nil, err
	}
	if cl.unreleased > 0 {
		problems = append(problems, cl.unreleasedProblem())
	}
	for i, r := range cl.releases {
		at := fmt.Sprintf("%s:%d", files.Display(cl.path), r.line)
		if first, _ := cl.find(r.version); cl.releases[first].line != r.line {
			problems = append(problems, fmt.Sprintf("%s: %s repeats the section at line %d; merge the two", at, r.version, cl.releases[first].line))
			continue
		}
		if i > 0 && older(cl.releases[i-1].version, r.version) {
			problems = append(problems, fmt.Sprintf("%s: %s is listed below %s, which is older; newest goes first", at, r.version, cl.releases[i-1].version))
		}
		if tagged, tag, ok := taggedBody(cl, r.version); ok && tagged != cl.body(i) {
			problems = append(problems, fmt.Sprintf("%s: the %s section differs from tag %s; a released section is history, so restore it from git show %s:./%s and put any correction in a new change", at, r.version, tag, tag, files.Display(cl.path)))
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

// taggedBody returns version's section as the changelog read at the
// version's tag, and the tag. Projects tag 1.2.0 as v1.2.0 as often as not,
// so either spelling counts. It reports false when there is nothing to
// compare: no git repository, no such tag yet, which is normal between a
// release and its tag, or a tag from before the changelog had the section.
//
// ponytail: up to two git processes per release. git cat-file --batch
// would read every tag in one, if a long history makes check slow.
func taggedBody(cl *changelog, version string) (body, tag string, ok bool) {
	bare := strings.TrimPrefix(version, "v")
	for _, tag := range []string{version, bare, "v" + bare} {
		cmd := exec.Command("git", "show", "refs/tags/"+tag+":./"+filepath.Base(cl.path))
		cmd.Dir = filepath.Dir(cl.path)
		out, err := cmd.Output()
		if err != nil {
			continue
		}
		tagged := parseChangelog(cl.path, string(out))
		if i, ok := tagged.find(version); ok {
			return tagged.body(i), tag, true
		}
		return "", "", false
	}
	return "", "", false
}
