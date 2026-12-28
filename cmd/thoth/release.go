package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ramblingenzyme/perankh/internal/files"
)

// release writes every unreleased change into a new section at the top of
// CHANGELOG.md, then deletes the change files, and returns the version it
// released. Without a version, it bumps the newest release by the largest
// bump a change asks for. The changelog is written first: if a delete
// fails, the files left over show up in thoth ls, and the version check
// stops a second release from listing them twice.
func (p *project) release(version string) (string, error) {
	version, c, err := p.plan(version)
	if err != nil {
		return "", err
	}
	if err := p.declare(); err != nil {
		return "", err
	}
	section := p.section(version)
	if def, at := c.nextDef(version); def != "" {
		c.lines = slices.Insert(c.lines, at, def+"\n")
	}
	var content string
	if len(c.releases) == 0 {
		content = strings.TrimRight(strings.Join(c.lines, ""), "\n") + "\n\n" + section
	} else {
		at := c.releases[0].line - 1
		content = strings.Join(c.lines[:at], "") + section + "\n" + strings.Join(c.lines[at:], "")
	}
	if err := files.Write(c.path, content); err != nil {
		return "", err
	}
	var left []string
	for _, c := range p.changes {
		if err := os.Remove(c.path); err != nil {
			left = append(left, files.Display(c.path))
		}
	}
	if len(left) > 0 {
		return "", fmt.Errorf("released %s, but couldn't delete these changes; delete them by hand:\n  %s", version, strings.Join(left, "\n  "))
	}
	return version, nil
}

// preview prints the section a release of version would write, without
// writing it, creating changes/categories or deleting any change. It runs
// the same checks as release, so it refuses exactly what release would.
func (p *project) preview(version string, out io.Writer) error {
	version, c, err := p.plan(version)
	if err != nil {
		return err
	}
	fmt.Fprint(out, p.section(version))
	if def, _ := c.nextDef(version); def != "" {
		fmt.Fprintln(out, "\n"+def)
	}
	return nil
}

// plan validates a release of version and resolves the version to write,
// bumping the newest when version is empty. It reads the changelog but
// changes nothing on disk: release goes on to write it, preview just shows
// what would be written.
func (p *project) plan(version string) (string, *changelog, error) {
	if len(p.changes) == 0 {
		return "", nil, errors.New("no unreleased changes to release; record one with thoth add <category> <bump> <text>")
	}
	problems, err := p.check()
	if err != nil {
		return "", nil, err
	}
	if len(problems) > 0 {
		return "", nil, fmt.Errorf("fix these first:\n  %s", strings.Join(problems, "\n  "))
	}
	c, err := p.readChangelog()
	if err != nil {
		return "", nil, err
	}
	if version == "" {
		if len(c.releases) == 0 {
			return "", nil, fmt.Errorf("%s has no release to bump from; name the first version, like thoth release 0.1.0", files.Display(c.path))
		}
		if version, err = nextVersion(c.releases[0].version, p.pending()); err != nil {
			return "", nil, err
		}
	}
	if _, ok := numbers(version); !ok || strings.ContainsAny(version, " \t\n[]()") {
		return "", nil, fmt.Errorf("%q isn't a version thoth can order; use dotted numbers like 1.4.0, optionally with a -pre-release suffix", version)
	}
	if i, ok := c.find(version); ok {
		return "", nil, fmt.Errorf("%s:%d already has a section for %s; pick a new version", files.Display(c.path), c.releases[i].line, version)
	}
	if len(c.releases) > 0 && older(version, c.releases[0].version) {
		return "", nil, fmt.Errorf("%s is older than %s, the newest release; pick a newer version, or run thoth release without one", version, c.releases[0].version)
	}
	return version, c, nil
}

// section renders the release in Keep a Changelog's format, with the major
// changes pulled out of their categories into a section above them. Each
// names the category it left, since text like "The -x flag" under Removed
// says nothing without it.
func (p *project) section(version string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## [%s] - %s\n", version, time.Now().Format(time.DateOnly))
	current := ""
	entry := func(under, text string) {
		if under != current {
			current = under
			fmt.Fprintf(&b, "\n### %s\n\n", under)
		}
		for i, line := range strings.Split(text, "\n") {
			switch {
			case i == 0:
				b.WriteString("- " + line)
			case line != "":
				b.WriteString("  " + line)
			}
			b.WriteString("\n")
		}
	}
	for _, c := range p.changes {
		if c.bump == "major" {
			entry("Breaking changes", "**"+heading(c.category)+":** "+c.text)
		}
	}
	for _, c := range p.changes {
		if c.bump != "major" {
			entry(heading(c.category), c.text)
		}
	}
	return b.String()
}

func heading(category string) string {
	r, n := utf8.DecodeRuneInString(category)
	return string(unicode.ToUpper(r)) + category[n:]
}
