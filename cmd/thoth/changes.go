package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"perankh/internal/files"
	"perankh/internal/frontmatter"
)

// changesDir holds one directory per category, one file per change. A file
// per change is the point: branches never edit the same lines, so the
// changelog stops conflicting on every merge.
const changesDir = "changes"

// categoriesFile lists the project's categories, one per line, in the order
// a release lists them. Being a committed file, it also keeps changes/ in
// git after a release empties every category directory.
const categoriesFile = "categories"

// coreCategories are Keep a Changelog's: what a project without a
// categories file gets, and what add and release write into a new one.
var coreCategories = []string{"added", "changed", "deprecated", "removed", "fixed", "security"}

// bumps are the semver levels a change can ask for, largest first.
var bumps = []string{"major", "minor", "patch"}

// project is the directory holding changes/ and CHANGELOG.md, its
// categories, and every unreleased change, ordered by category and then
// file name.
type project struct {
	root       string
	categories []string
	declared   bool // whether changes/categories exists
	changes    []*change
}

type change struct {
	path, category, bump, text string
}

// openProject finds the repository root, so thoth works from anywhere in
// it. Only a changes/ at the root counts: one deeper, like db/changes for
// migrations, is someone else's.
func openProject() (*project, error) {
	dir, err := repoRoot()
	if err != nil {
		return nil, err
	}
	if !files.IsDir(filepath.Join(dir, changesDir)) {
		return nil, fmt.Errorf("no %s directory at the repository root, %s; create it with mkdir %s, or see thoth onboard for the full setup", changesDir, files.Display(dir), filepath.Join(files.Display(dir), changesDir))
	}
	p := &project{root: dir}
	if err := p.loadCategories(); err != nil {
		return nil, err
	}
	return p, p.load()
}

// repoRoot walks up from the working directory to the one holding .git,
// which is a file rather than a directory in a worktree or submodule.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("not in a git repository; thoth keeps changes/ at a repository's root, so run it inside one")
		}
		dir = parent
	}
}

func (p *project) categoriesPath() string {
	return filepath.Join(p.root, changesDir, categoriesFile)
}

func (p *project) loadCategories() error {
	b, err := os.ReadFile(p.categoriesPath())
	if errors.Is(err, fs.ErrNotExist) {
		p.categories = coreCategories
		return nil
	}
	if err != nil {
		return err
	}
	p.declared = true
	for i, line := range strings.Split(string(b), "\n") {
		c := strings.TrimSpace(line)
		if c == "" {
			continue
		}
		at := fmt.Sprintf("%s:%d", files.Display(p.categoriesPath()), i+1)
		if strings.ContainsAny(c, "/\\") || strings.HasPrefix(c, ".") {
			return fmt.Errorf("%s: %q can't be a category, since it names a directory under %s; use a plain name like fixed", at, c, changesDir)
		}
		if slices.Contains(p.categories, c) {
			return fmt.Errorf("%s: %q is listed twice; delete one", at, c)
		}
		p.categories = append(p.categories, c)
	}
	if len(p.categories) == 0 {
		return fmt.Errorf("%s lists no categories; write one per line, in the order a release lists them, like: %s", files.Display(p.categoriesPath()), strings.Join(coreCategories, ", "))
	}
	return nil
}

// declare writes the categories in use to changes/categories if it doesn't
// exist, so the project's categories become visible and editable. Only
// commands that already write call it: a fresh clone shouldn't gain an
// untracked file from thoth ls.
func (p *project) declare() error {
	if p.declared {
		return nil
	}
	if err := files.Write(p.categoriesPath(), strings.Join(p.categories, "\n")+"\n"); err != nil {
		return err
	}
	p.declared = true
	return nil
}

// load reads every change. Files outside a category directory, like a
// README or a .gitkeep, aren't changes. A directory that isn't a category
// but holds changes is an error, since a release would silently leave them
// behind.
func (p *project) load() error {
	dir := filepath.Join(p.root, changesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		paths, err := changeFiles(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		if !slices.Contains(p.categories, e.Name()) {
			if len(paths) > 0 {
				return fmt.Errorf("%s holds changes but isn't a category; move them into one of: %s, or add %s to %s", files.Display(filepath.Join(dir, e.Name())), strings.Join(p.categories, ", "), e.Name(), files.Display(p.categoriesPath()))
			}
			continue
		}
		for _, path := range paths {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			front, body := frontmatter.Split(string(b))
			bump, _ := frontmatter.Get(front, "bump")
			p.changes = append(p.changes, &change{path: path, category: e.Name(), bump: bump, text: strings.TrimSpace(body)})
		}
	}
	slices.SortStableFunc(p.changes, func(a, b *change) int {
		return slices.Index(p.categories, a.category) - slices.Index(p.categories, b.category)
	})
	return nil
}

// changeFiles lists the .md files in dir, sorted by name.
//
// ponytail: a release lists a category's changes alphabetically by file
// name, not in the order they were made. Ordering by the commit that added
// each file would fix that, at the cost of running git.
func changeFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	return paths, nil
}

// add writes a change to a file named after its first few words, and
// numbers the name if another change already has it.
func (p *project) add(category, bump, text string) (string, error) {
	if err := p.declare(); err != nil {
		return "", err
	}
	dir := filepath.Join(p.root, changesDir, category)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	slug := slugify(text, 6)
	if slug == "" {
		slug = "change"
	}
	for n := 1; ; n++ {
		name := slug
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		path := filepath.Join(dir, name+".md")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = fmt.Fprintf(f, "---\nbump: %s\n---\n%s\n", bump, strings.TrimSpace(text))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return path, err
	}
}

// slugify lowercases the first words of text and joins them with dashes.
func slugify(text string, words int) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				if words--; words == 0 {
					break
				}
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

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
