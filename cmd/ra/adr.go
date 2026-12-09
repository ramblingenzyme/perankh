package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"perankh/internal/files"
	"perankh/internal/frontmatter"
)

// adrDirs are where repositories usually keep ADRs, ra's default first:
// MADR's, adr-tools', and a layout common in the wild. Anywhere else needs
// an .adr-dir file.
var adrDirs = []string{"docs/adr", "docs/decisions", "doc/adr", "docs/architecture/decisions"}

//go:embed template.md
var template string

// set is every ADR in one directory. Files that don't start with a number,
// like MADR's README.md and adr-template.md, aren't ADRs.
type set struct {
	dir  string
	adrs []*adr
}

type adr struct {
	path    string
	name    string // file name without .md: 0009-use-postgres
	number  int
	digits  string // the number as written, so a rewrite keeps its padding
	title   string
	status  string // quotes stripped; "" when the frontmatter has none
	body    string // content after the frontmatter, where a body link can hide
	content string
}

var (
	adrFile = regexp.MustCompile(`^(\d+)-.+\.md$`)
	// MADR's status for a replaced decision: superseded by [ADR-0009](0009-use-postgres.md).
	// The link target, not the label, says which ADR: two can share a number.
	supersededBy = regexp.MustCompile(`^superseded by \[([^\]]*)\]\(([^)\s]+)\)$`)
	// An amended decision stays in force alongside each ADR that amends it.
	// MADR's status list ends in "…", leaving room for this one.
	amendedBy     = regexp.MustCompile(`^amended by \[[^\]]*\]\([^)\s]+\)(, \[[^\]]*\]\([^)\s]+\))*$`)
	linkTarget    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	plainStatuses = []string{"proposed", "accepted", "rejected", "deprecated"}
	statuses      = slices.Concat(plainStatuses, []string{"amended by [ADR-NNNN](NNNN-title.md)[, ...]", "superseded by [ADR-NNNN](NNNN-title.md)"})
)

// openSet finds the ADR directory and loads it.
func openSet() (*set, error) {
	dir, err := findDir()
	if err != nil {
		return nil, err
	}
	return loadSet(dir)
}

// findDir walks up from the working directory, the way git finds its
// repository, so ra works from anywhere in the project. At each level an
// .adr-dir file, adr-tools' convention, names the directory relative to
// itself; failing that, one of the usual directories counts, unless two do.
func findDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		marker := filepath.Join(dir, ".adr-dir")
		if b, err := os.ReadFile(marker); err == nil {
			named := strings.TrimSpace(string(b))
			if named == "" {
				return "", fmt.Errorf("%s is empty; write the ADR directory's path into it, relative to the file", files.Display(marker))
			}
			if !filepath.IsAbs(named) {
				named = filepath.Join(dir, named)
			}
			if !files.IsDir(named) {
				return "", fmt.Errorf("%s names %s, which isn't a directory; create it, or correct the path", files.Display(marker), files.Display(named))
			}
			return named, nil
		}
		var found []string
		for _, d := range adrDirs {
			if files.IsDir(filepath.Join(dir, d)) {
				found = append(found, filepath.Join(dir, d))
			}
		}
		switch len(found) {
		case 0:
		case 1:
			return found[0], nil
		default:
			for i := range found {
				found[i] = files.Display(found[i])
			}
			return "", fmt.Errorf("found %s; write the one that holds ADRs into %s", strings.Join(found, " and "), files.Display(marker))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no ADR directory here or above, either named in .adr-dir or at %s; create one at the repository root with mkdir -p %s, or write your directory's path into .adr-dir", strings.Join(adrDirs, ", "), adrDirs[0])
		}
		dir = parent
	}
}

func loadSet(dir string) (*set, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	s := &set{dir: dir}
	for _, e := range entries {
		m := adrFile.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		n, _ := strconv.Atoi(m[1])
		a := &adr{path: path, name: strings.TrimSuffix(e.Name(), ".md"), number: n, digits: m[1]}
		a.parse(string(b))
		s.adrs = append(s.adrs, a)
	}
	return s, nil
}

func (a *adr) parse(content string) {
	a.content = content
	front, body := frontmatter.Split(content)
	a.status, _ = frontmatter.Get(front, "status")
	a.body = body
	a.title = ""
	for line := range strings.Lines(body) {
		if t, ok := strings.CutPrefix(line, "# "); ok {
			a.title = strings.TrimSpace(t)
			break
		}
	}
}

func (a *adr) link() string {
	return fmt.Sprintf("[ADR-%s](%s.md)", a.digits, a.name)
}

func (a *adr) inForce() bool {
	_, amended := a.amendments()
	return a.status == "accepted" || a.status == "proposed" || amended
}

// amendments are the file names an amended ADR's status links to.
func (a *adr) amendments() ([]string, bool) {
	if !amendedBy.MatchString(a.status) {
		return nil, false
	}
	var names []string
	for _, m := range linkTarget.FindAllStringSubmatch(a.status, -1) {
		names = append(names, strings.TrimSuffix(filepath.Base(m[1]), ".md"))
	}
	return names, true
}

// replacement is the file name a superseded ADR's status links to.
func (a *adr) replacement() (string, bool) {
	m := supersededBy.FindStringSubmatch(a.status)
	if m == nil {
		return "", false
	}
	return strings.TrimSuffix(filepath.Base(m[2]), ".md"), true
}

func (a *adr) setStatus(status string) error {
	front, body := frontmatter.Split(a.content)
	var b strings.Builder
	found := false
	for line := range strings.Lines(front) {
		if strings.HasPrefix(line, "status:") {
			line = "status: " + status + "\n"
			found = true
		}
		b.WriteString(line)
	}
	if !found {
		return fmt.Errorf("%s has no status in its frontmatter; ra check says how to add one", a.name)
	}
	return a.write("---\n" + b.String() + "---\n" + body)
}

func (a *adr) write(content string) error {
	if err := files.Write(a.path, content); err != nil {
		return err
	}
	a.parse(content)
	return nil
}

// resolve accepts what a person would type: 0009-use-postgres, with or
// without .md or a directory, or the bare number when it names one ADR.
func (s *set) resolve(ref string) (*adr, error) {
	name := strings.TrimSuffix(filepath.Base(ref), ".md")
	for _, a := range s.adrs {
		if a.name == name {
			return a, nil
		}
	}
	n, err := strconv.Atoi(name)
	if err != nil {
		return nil, fmt.Errorf("no ADR %q in %s; name one like 0009-use-postgres, or by number", ref, files.Display(s.dir))
	}
	var matches []string
	var found *adr
	for _, a := range s.adrs {
		if a.number == n {
			matches = append(matches, a.name)
			found = a
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("no ADR numbered %d in %s", n, files.Display(s.dir))
	case 1:
		return found, nil
	}
	return nil, fmt.Errorf("%d ADRs are numbered %d; name one: %s", len(matches), n, strings.Join(matches, ", "))
}

func (s *set) byName(name string) *adr {
	for _, a := range s.adrs {
		if a.name == name {
			return a
		}
	}
	return nil
}

func (s *set) next() int {
	n := 0
	for _, a := range s.adrs {
		n = max(n, a.number)
	}
	return n + 1
}

// create writes a proposed ADR from the template, with context, if any, as
// the start of its Context section.
func (s *set) create(title, context string) (*adr, error) {
	slug := slugify(title)
	if slug == "" {
		return nil, fmt.Errorf("title %q has no letters or digits to name the file with", title)
	}
	n := s.next()
	digits := fmt.Sprintf("%04d", n)
	a := &adr{path: filepath.Join(s.dir, digits+"-"+slug+".md"), name: digits + "-" + slug, number: n, digits: digits}
	if context != "" {
		context += "\n\n"
	}
	content := strings.NewReplacer("{date}", time.Now().Format(time.DateOnly), "{title}", title, "{context}\n\n", context).Replace(template)
	f, err := os.OpenFile(a.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("%s already exists", files.Display(a.path))
	}
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		os.Remove(a.path)
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	a.parse(content)
	s.adrs = append(s.adrs, a)
	return a, nil
}

func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}

// linkTo matches a markdown link to the named ADR, with its label in group 1.
func linkTo(name string) *regexp.Regexp {
	return regexp.MustCompile(`\[([^\]]*)\]\((?:\./)?` + regexp.QuoteMeta(name) + `\.md\)`)
}

var anyLink = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)

// renumber gives a the number n, renaming its file, its "# 9. Title"
// heading if it has one, and every link to it from another ADR. Links name
// the file, so each one is rewritten exactly. A bare "ADR 9" in prose could
// mean either ADR that shared the number, so those lines are returned for a
// person to check.
func (s *set) renumber(a *adr, n int) (prose []string, err error) {
	oldName, oldDigits, oldNumber := a.name, a.digits, a.number
	newDigits := fmt.Sprintf("%0*d", len(oldDigits), n)
	newName := newDigits + strings.TrimPrefix(oldName, oldDigits)
	number := regexp.MustCompile(`\b0*` + strconv.Itoa(oldNumber) + `\b`)

	link := linkTo(oldName)
	for _, other := range s.adrs {
		content := link.ReplaceAllStringFunc(other.content, func(l string) string {
			label := link.FindStringSubmatch(l)[1]
			return "[" + number.ReplaceAllString(label, newDigits) + "](" + newName + ".md)"
		})
		if other == a {
			heading := regexp.MustCompile(`(?m)^# (0*` + strconv.Itoa(oldNumber) + `)\.`)
			content = heading.ReplaceAllStringFunc(content, func(h string) string {
				return fmt.Sprintf("# %0*d.", len(heading.FindStringSubmatch(h)[1]), n)
			})
		}
		if content != other.content {
			if err := other.write(content); err != nil {
				return nil, err
			}
		}
	}

	newPath := filepath.Join(s.dir, newName+".md")
	if _, err := os.Stat(newPath); err == nil {
		return nil, fmt.Errorf("%s already exists", files.Display(newPath))
	}
	if err := os.Rename(a.path, newPath); err != nil {
		return nil, err
	}
	a.path, a.name, a.digits, a.number = newPath, newName, newDigits, n

	mention := regexp.MustCompile(`(?i)\badr[-_ ]?0*` + strconv.Itoa(oldNumber) + `\b`)
	for _, other := range s.adrs {
		i := 0
		for line := range strings.Lines(other.content) {
			i++
			if mention.MatchString(anyLink.ReplaceAllString(line, "")) {
				prose = append(prose, fmt.Sprintf("%s:%d: %s", files.Display(other.path), i, strings.TrimSpace(line)))
			}
		}
	}
	return prose, nil
}

func quoteStatus(status string) string {
	if status == "" {
		return "without a status"
	}
	return strconv.Quote(status)
}
