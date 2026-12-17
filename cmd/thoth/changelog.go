package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/files"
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

func (p *project) changelogPath() string {
	return filepath.Join(p.root, "CHANGELOG.md")
}

func (p *project) readChangelog() (*changelog, error) {
	b, err := os.ReadFile(p.changelogPath())
	if errors.Is(err, fs.ErrNotExist) {
		b, err = []byte(newChangelog), nil
	}
	if err != nil {
		return nil, err
	}
	return parseChangelog(p.changelogPath(), string(b)), nil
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
// moves one. at is the line index of the newest release's, which the new one
// goes above. def is "" when the file has no definition to follow or the one
// it finds fits neither form, so a hand-kept scheme is left alone.
func (c *changelog) nextDef(newVersion string) (def string, at int) {
	if len(c.releases) == 0 {
		return "", 0
	}
	newest := trimV(c.releases[0].version)
	i, ok := c.defLine(newest)
	if !ok {
		return "", 0
	}
	_, url, _ := strings.Cut(strings.TrimRight(c.lines[i], "\n"), "]: ")
	// The key must match the new heading verbatim (section writes "## [version]"),
	// while the URL's version tokens keep the file's tag style.
	if base, tip, found := strings.Cut(url, "..."); found {
		v := versionToken.FindString(base)
		if v == "" || trimV(tip) != newest {
			return "", 0
		}
		return "[" + newVersion + "]: " + strings.TrimSuffix(base, v) + tip + "..." + vStyle(tip, newVersion), i
	}
	v := versionToken.FindString(url)
	if v == "" || trimV(v) != newest {
		return "", 0
	}
	return "[" + newVersion + "]: " + strings.TrimSuffix(url, v) + vStyle(v, newVersion), i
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

// find returns the index in releases of version, taking v1.0 and 1.0 as
// the same.
func (c *changelog) find(version string) (int, bool) {
	for i, r := range c.releases {
		if trimV(r.version) == trimV(version) {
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
