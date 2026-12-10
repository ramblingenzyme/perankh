package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"perankh/internal/files"
)

const newChangelog = "# Changelog\n"

var (
	// unreleased matches the section a hand-kept changelog collects changes
	// in. thoth's unreleased changes live in changes/ instead.
	unreleased = regexp.MustCompile(`(?i)^## \[?unreleased\]?\s*$`)
	// released also matches release-please's headings, which link the
	// version: ## [1.2.0](https://…) (2026-01-01).
	released = regexp.MustCompile(`^## \[?([^\]\s(]+)\]?(\(|\s|$)`)
)

// changelog is CHANGELOG.md split into lines, each keeping its newline, with
// the line number of each release heading, newest first.
type changelog struct {
	path       string
	lines      []string
	releases   []release
	unreleased int // line of a hand-kept Unreleased heading; 0 if none
}

type release struct {
	version string
	line    int
}

func (p *project) changelog() string {
	return filepath.Join(p.root, "CHANGELOG.md")
}

func (p *project) readChangelog() (*changelog, error) {
	b, err := os.ReadFile(p.changelog())
	if errors.Is(err, fs.ErrNotExist) {
		b, err = []byte(newChangelog), nil
	}
	if err != nil {
		return nil, err
	}
	return parseChangelog(p.changelog(), string(b)), nil
}

func parseChangelog(path, content string) *changelog {
	c := &changelog{path: path, lines: strings.SplitAfter(content, "\n")}
	for i, line := range c.lines {
		if unreleased.MatchString(line) {
			c.unreleased = i + 1
		} else if m := released.FindStringSubmatch(line); m != nil {
			c.releases = append(c.releases, release{m[1], i + 1})
		}
	}
	return c
}

// linkDefinition matches Keep a Changelog's version links at the foot of
// the file, which a hand-kept changelog extends at every release.
var linkDefinition = regexp.MustCompile(`^\[[^\]]+\]:\s`)

// versionToken is a trailing dotted version, with or without a leading v.
var versionToken = regexp.MustCompile(`v?\d[\w.-]*$`)

// nextDef derives the link definition the new version should get, from the
// newest release's own definition. Keep a Changelog files either compare
// ranges, [1.2.0]: …/compare/v1.1.0...v1.2.0, or point at a tag,
// [1.2.0]: …/releases/tag/v1.2.0; a compare shifts both endpoints, a tag
// moves one. It returns "" when the file has no definition to follow or the
// one it finds fits neither form, so a hand-kept scheme is left alone.
func (c *changelog) nextDef(newVersion string) string {
	if len(c.releases) == 0 {
		return ""
	}
	newest := strings.TrimPrefix(c.releases[0].version, "v")
	i, ok := c.defLine(newest)
	if !ok {
		return ""
	}
	_, url, _ := strings.Cut(strings.TrimRight(c.lines[i], "\n"), "]: ")
	// The key must match the new heading verbatim (section writes "## [version]"),
	// while the URL's version tokens keep the file's tag style.
	if base, tip, found := strings.Cut(url, "..."); found {
		v := versionToken.FindString(base)
		if v == "" || trimV(tip) != newest {
			return ""
		}
		return "[" + newVersion + "]: " + strings.TrimSuffix(base, v) + tip + "..." + vStyle(tip, newVersion)
	}
	v := versionToken.FindString(url)
	if v == "" || trimV(v) != newest {
		return ""
	}
	return "[" + newVersion + "]: " + strings.TrimSuffix(url, v) + vStyle(v, newVersion)
}

// defLine is the line index of the definition whose key names version.
func (c *changelog) defLine(version string) (int, bool) {
	for i, line := range c.lines {
		if key, _, found := strings.Cut(strings.TrimRight(line, "\n"), "]: "); found && linkDefinition.MatchString(line) && trimV(strings.TrimPrefix(key, "[")) == version {
			return i, true
		}
	}
	return 0, false
}

// trimV drops a leading v, and vStyle rebuilds version in sample's style, so
// a file that tags v1.2.0 keeps the v and one that doesn't stays without.
func trimV(s string) string { return strings.TrimPrefix(s, "v") }

func vStyle(sample, version string) string {
	if strings.HasPrefix(sample, "v") {
		return "v" + trimV(version)
	}
	return trimV(version)
}

// body returns the text of the i'th release's section, from its heading to
// the next release's, without link definitions or trailing blank lines.
func (c *changelog) body(i int) string {
	end := len(c.lines)
	if i+1 < len(c.releases) {
		end = c.releases[i+1].line - 1
	}
	var b strings.Builder
	for _, line := range c.lines[c.releases[i].line-1 : end] {
		if !linkDefinition.MatchString(line) {
			b.WriteString(line)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (c *changelog) unreleasedProblem() string {
	return fmt.Sprintf("%s:%d has an Unreleased section; move each entry into changes/ with thoth add <category> <bump> text, then delete the section", files.Display(c.path), c.unreleased)
}

// find returns the index in releases of version, taking v1.0 and 1.0 as
// the same.
func (c *changelog) find(version string) (int, bool) {
	for i, r := range c.releases {
		if strings.TrimPrefix(r.version, "v") == strings.TrimPrefix(version, "v") {
			return i, true
		}
	}
	return 0, false
}

// notes prints a released section's body without its "## [version]" heading,
// for release tools that take notes as a file: gh release create v1.3.0
// --notes-file <(thoth notes 1.3.0). The version must already be released;
// pending changes are not notes for a release that hasn't happened.
func (p *project) notes(version string, out io.Writer) error {
	cl, err := p.readChangelog()
	if err != nil {
		return err
	}
	i, ok := cl.find(version)
	if !ok {
		return fmt.Errorf("%s has no released section for %s; release it first, or run thoth ls for what's pending", files.Display(cl.path), version)
	}
	_, rest, _ := strings.Cut(cl.body(i), "\n")
	if rest = strings.TrimLeft(rest, "\n"); rest != "" {
		fmt.Fprintln(out, rest)
	}
	return nil
}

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
	section := p.section(version, time.Now().Format(time.DateOnly))
	if def := c.nextDef(version); def != "" {
		if i, ok := c.defLine(trimV(c.releases[0].version)); ok {
			c.lines = slices.Insert(c.lines, i, def+"\n")
		}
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
	fmt.Fprint(out, p.section(version, time.Now().Format(time.DateOnly)))
	if def := c.nextDef(version); def != "" {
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
		return "", nil, errors.New("no unreleased changes to release; record one with thoth add <category> <bump> text")
	}
	if problems := p.changeProblems(); len(problems) > 0 {
		return "", nil, fmt.Errorf("fix these changes first:\n  %s", strings.Join(problems, "\n  "))
	}
	c, err := p.readChangelog()
	if err != nil {
		return "", nil, err
	}
	if c.unreleased > 0 {
		return "", nil, errors.New(c.unreleasedProblem())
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

// section renders the release in Keep a Changelog's format. Grouping by
// category hides which changes break things, so a major bump says so.
func (p *project) section(version, date string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## [%s] - %s\n", version, date)
	category := ""
	for _, c := range p.changes {
		if c.category != category {
			category = c.category
			fmt.Fprintf(&b, "\n### %s\n\n", heading(category))
		}
		for i, line := range strings.Split(c.text, "\n") {
			switch {
			case i == 0 && c.bump == "major":
				b.WriteString("- **Breaking:** " + line)
			case i == 0:
				b.WriteString("- " + line)
			case line != "":
				b.WriteString("  " + line)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func heading(category string) string {
	r, n := utf8.DecodeRuneInString(category)
	return string(unicode.ToUpper(r)) + category[n:]
}
