package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"perankh/internal/e2e"
)

var thothBin string

func TestMain(m *testing.M) {
	os.Exit(e2e.Main(m, "thoth", &thothBin))
}

func thoth(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return e2e.Run(t, thothBin, dir, args...)
}

func mustThoth(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return e2e.MustRun(t, thothBin, dir, args...)
}

// newProject returns a repository root with an empty changes/. A bare
// .git directory is enough for thoth to find the root; tests that need git
// itself run git init over it.
func newProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{".git", "changes"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAdd(t *testing.T) {
	if out, err := thoth(t, t.TempDir(), "add", "fixed", "patch", "x"); err == nil || !strings.Contains(out, "not in a git repository") {
		t.Errorf("add outside a repository: want an error, got %v:\n%s", err, out)
	}
	bare := t.TempDir()
	e2e.Write(t, filepath.Join(bare, ".git", "HEAD"), "")
	if out, err := thoth(t, bare, "add", "fixed", "patch", "x"); err == nil || !strings.Contains(out, "mkdir changes") {
		t.Errorf("add without changes/: want an error naming the mkdir, got %v:\n%s", err, out)
	}

	dir := newProject(t)
	sub := filepath.Join(dir, "src", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out := mustThoth(t, sub, "add", "fixed", "patch", "Login no longer loops when the session expires")
	want := filepath.Join("..", "..", "changes", "fixed", "login-no-longer-loops-when-the.md")
	if strings.TrimSpace(out) != want {
		t.Errorf("add from a subdirectory printed %q, want %q", out, want)
	}
	if got := e2e.Read(t, filepath.Join(sub, want)); got != "---\nbump: patch\n---\nLogin no longer loops when the session expires\n" {
		t.Errorf("change file holds %q", got)
	}
	if got := e2e.Read(t, filepath.Join(dir, "changes", "categories")); got != "added\nchanged\ndeprecated\nremoved\nfixed\nsecurity\n" {
		t.Errorf("first add should write the default categories, wrote %q", got)
	}

	out = mustThoth(t, dir, "add", "fixed", "patch", "Login no longer loops when the session ends")
	if strings.TrimSpace(out) != filepath.Join("changes", "fixed", "login-no-longer-loops-when-the-2.md") {
		t.Errorf("add with a taken name printed %q, want a -2 suffix", out)
	}

	if out, err := thoth(t, dir, "add", "fix", "patch", "x"); err == nil || !strings.Contains(out, "added, changed, deprecated, removed, fixed, security") {
		t.Errorf("add to an unknown category: want an error listing the categories, got %v:\n%s", err, out)
	}
	if out, err := thoth(t, dir, "add", "fixed", "small", "x"); err == nil || !strings.Contains(out, "use major if") {
		t.Errorf("add with an unknown bump: want an error explaining the bumps, got %v:\n%s", err, out)
	}
	if out, err := thoth(t, dir, "add", "fixed", "patch", "  "); err == nil || !strings.Contains(out, "no text") {
		t.Errorf("add with blank text: want an error, got %v:\n%s", err, out)
	}

	// Another tool's changes/ below the root, like db/changes for
	// migrations, isn't thoth's.
	db := filepath.Join(dir, "db")
	e2e.Write(t, filepath.Join(db, "changes", "v2", "notes.md"), "Migration notes\n")
	if out := mustThoth(t, db, "ls"); !strings.Contains(out, "login-no-longer-loops") {
		t.Errorf("ls from a directory with its own changes/ should list the root's:\n%s", out)
	}
}

func TestLs(t *testing.T) {
	dir := newProject(t)
	if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "no unreleased changes") {
		t.Errorf("ls with no changes printed:\n%s", out)
	}
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	mustThoth(t, dir, "add", "added", "minor", "A feature")
	e2e.Write(t, filepath.Join(dir, "changes", "fixed", ".gitkeep"), "")
	e2e.Write(t, filepath.Join(dir, "changes", "README.md"), "One file per change.\n")
	out := mustThoth(t, dir, "ls")
	if strings.Index(out, "Added") > strings.Index(out, "Fixed") || !strings.Contains(out, "A feature") || !strings.Contains(out, "A bug") {
		t.Errorf("ls should list Added before Fixed, each with its change:\n%s", out)
	}
	if strings.Contains(out, "gitkeep") || strings.Contains(out, "One file") {
		t.Errorf("ls listed a file outside a category directory or not ending in .md:\n%s", out)
	}

	e2e.Write(t, filepath.Join(dir, "changes", "fix", "typo.md"), "Lost\n")
	if out, err := thoth(t, dir, "ls"); err == nil || !strings.Contains(out, "isn't a category") {
		t.Errorf("ls with changes in an unknown directory: want an error, got %v:\n%s", err, out)
	}
}

func TestRelease(t *testing.T) {
	dir := newProject(t)
	if out, err := thoth(t, dir, "release", "1.0.0"); err == nil || !strings.Contains(out, "thoth add") {
		t.Errorf("release with nothing to release: want an error naming thoth add, got %v:\n%s", err, out)
	}
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	mustThoth(t, dir, "add", "added", "minor", "A feature")
	e2e.Write(t, filepath.Join(dir, "changes", "added", "long.md"), "---\nbump: minor\n---\nBulk import\n\nIt reads CSV and JSON.\n")
	mustThoth(t, dir, "release", "1.0.0")

	today := time.Now().Format(time.DateOnly)
	want := "# Changelog\n\n## [1.0.0] - " + today + `

### Added

- A feature
- Bulk import

  It reads CSV and JSON.

### Fixed

- A bug
`
	changelog := filepath.Join(dir, "CHANGELOG.md")
	if got := e2e.Read(t, changelog); got != want {
		t.Errorf("first release wrote:\n%s\nwant:\n%s", got, want)
	}
	if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "no unreleased changes") {
		t.Errorf("release left changes behind:\n%s", out)
	}

	mustThoth(t, dir, "add", "security", "patch", "A hole")
	out := mustThoth(t, dir, "release")
	if !strings.Contains(out, "released 1.0.1 with 1 change") {
		t.Errorf("release without a version after 1.0.0 with a patch change:\n%s", out)
	}
	// A real release names the next steps, so check's edited-since-tag guard
	// can work: tag it, or publish with gh using the notes the tool prints.
	if !strings.Contains(out, "git tag v1.0.1") ||
		!strings.Contains(out, "gh release create v1.0.1 --notes-file <(thoth notes 1.0.1)") {
		t.Errorf("release should print the tag/gh next steps:\n%s", out)
	}
	got := e2e.Read(t, changelog)
	if !strings.HasPrefix(got, "# Changelog\n\n## [1.0.1] - "+today+"\n\n### Security\n\n- A hole\n\n## [1.0.0]") {
		t.Errorf("second release should go above the first:\n%s", got)
	}

	mustThoth(t, dir, "add", "fixed", "patch", "Another")
	if out, err := thoth(t, dir, "release", "v1.0.1"); err == nil || !strings.Contains(out, "already has a section") {
		t.Errorf("release of a version already there: want an error, got %v:\n%s", err, out)
	}

	e2e.Write(t, changelog, "# Changelog\n\n## [Unreleased]\n\n- Hand-kept\n")
	if out, err := thoth(t, dir, "release", "2.0.0"); err == nil || !strings.Contains(out, "CHANGELOG.md:3") {
		t.Errorf("release over a hand-kept Unreleased section: want an error naming its line, got %v:\n%s", err, out)
	}
}

// release -n shows the section a release would write and changes nothing:
// no CHANGELOG.md edit, no deleted changes, no changes/categories created.
func TestReleasePreview(t *testing.T) {
	dir := newProject(t)
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, "# Changelog\n\n## [1.0.0] - 2026-01-01\n")
	// A hand-written change, so thoth never declares changes/categories: a
	// real release would create it, preview must not.
	e2e.Write(t, filepath.Join(dir, "changes", "added", "bulk-import.md"), "---\nbump: minor\n---\nBulk import\n")
	before := e2e.Read(t, changelog)

	out := mustThoth(t, dir, "release", "-n", "1.1.0")
	today := time.Now().Format(time.DateOnly)
	want := "## [1.1.0] - " + today + "\n\n### Added\n\n- Bulk import\n"
	if out != want {
		t.Errorf("release -n 1.1.0 printed:\n%s\nwant:\n%s", out, want)
	}

	// Bare -n resolves the next version the same way a bare release would.
	if out := mustThoth(t, dir, "release", "-n"); !strings.Contains(out, "## [1.1.0] - ") {
		t.Errorf("bare release -n should resolve the next version:\n%s", out)
	}

	if got := e2e.Read(t, changelog); got != before {
		t.Errorf("release -n changed CHANGELOG.md:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "changes", "added", "bulk-import.md")); err != nil {
		t.Errorf("release -n deleted the change: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "changes", "categories")); !os.IsNotExist(err) {
		t.Errorf("release -n wrote changes/categories, which only a real release declares")
	}

	// A version a release would refuse, -n refuses the same way.
	if out, err := thoth(t, dir, "release", "-n", "0.5.0"); err == nil || !strings.Contains(out, "is older than") {
		t.Errorf("release -n of an older version: want the same refusal as release, got %v:\n%s", err, out)
	}
}

// release extends Keep a Changelog's link definitions when they follow a
// recognizable pattern: a compare range shifts both endpoints, a tag link
// moves one. No definitions, or a scheme thoth can't read, are left alone.
func TestReleaseLinkDef(t *testing.T) {
	cases := []struct {
		name, defs, wantAdded string
		wantNone              bool
	}{
		{"compare", "[1.2.0]: https://e.com/c/compare/v1.1.0...v1.2.0\n", "[1.3.0]: https://e.com/c/compare/v1.2.0...v1.3.0", false},
		{"tag", "[1.2.0]: https://e.com/c/releases/tag/v1.2.0\n", "[1.3.0]: https://e.com/c/releases/tag/v1.3.0", false},
		{"none", "", "", true},
		{"unrecognized", "[1.2.0]: https://blog.e.com/own/1.2.0/nice\n", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := newProject(t)
			e2e.Write(t, filepath.Join(dir, "CHANGELOG.md"), "# Changelog\n\n## [1.2.0] - 2026-01-01\n\n- Older\n\n"+c.defs)
			e2e.Write(t, filepath.Join(dir, "changes", "added", "a.md"), "---\nbump: minor\n---\nFeature\n")
			mustThoth(t, dir, "release", "1.3.0")
			got := e2e.Read(t, filepath.Join(dir, "CHANGELOG.md"))
			if c.wantNone {
				if strings.Contains(got, "[1.3.0]:") {
					t.Errorf("release added a definition it couldn't derive:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, "## [1.3.0] - ") || !strings.Contains(got, c.wantAdded) {
				t.Errorf("release %s: want heading and\n  %s\ngot:\n%s", c.name, c.wantAdded, got)
			}
		})
	}

	// -n previews the definition line too, and writes nothing.
	dir := newProject(t)
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, "# Changelog\n\n## [1.2.0] - 2026-01-01\n\n- Older\n\n[1.2.0]: https://e.com/c/compare/v1.1.0...v1.2.0\n")
	e2e.Write(t, filepath.Join(dir, "changes", "added", "a.md"), "---\nbump: minor\n---\nFeature\n")
	before := e2e.Read(t, changelog)
	out := mustThoth(t, dir, "release", "-n", "1.3.0")
	if !strings.Contains(out, "[1.3.0]: https://e.com/c/compare/v1.2.0...v1.3.0") {
		t.Errorf("release -n should preview the new definition:\n%s", out)
	}
	if got := e2e.Read(t, changelog); got != before {
		t.Errorf("release -n wrote to CHANGELOG.md:\n%s", got)
	}
}

// notes prints a released section's body without its heading, for release
// tools, reusing the same find and body the checks use.
func TestNotes(t *testing.T) {
	dir := newProject(t)
	e2e.Write(t, filepath.Join(dir, "CHANGELOG.md"), "# Changelog\n\n## [1.1.0] - 2026-02-01\n\n### Added\n\n- Bulk import\n\n## [1.0.0] - 2026-01-01\n\n### Fixed\n\n- First bug\n\n[1.1.0]: https://example.com/1.1.0\n")
	if out := mustThoth(t, dir, "notes", "1.1.0"); out != "### Added\n\n- Bulk import\n" {
		t.Errorf("notes 1.1.0 printed:\n%q", out)
	}
	// v prefix matches; the link-definition line is not part of the body.
	if out := mustThoth(t, dir, "notes", "v1.0.0"); out != "### Fixed\n\n- First bug\n" {
		t.Errorf("notes v1.0.0 printed:\n%q", out)
	}
	if out, err := thoth(t, dir, "notes", "2.0.0"); err == nil || !strings.Contains(out, "no released section for 2.0.0") {
		t.Errorf("notes of an unreleased version: want an error, got %v:\n%s", err, out)
	}
	if out, err := thoth(t, dir, "notes"); err == nil || !strings.Contains(out, "usage: thoth notes <version>") {
		t.Errorf("notes with no version: want usage, got %v:\n%s", err, out)
	}
}

func TestHelp(t *testing.T) {
	dir := newProject(t)
	if out, err := thoth(t, dir, "add", "-h"); err == nil || !strings.Contains(out, "usage: thoth add <category> <bump> text") {
		t.Errorf("add -h: want usage, got %v:\n%s", err, out)
	}
	if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "no unreleased changes") {
		t.Errorf("add -h recorded a change:\n%s", out)
	}
	mustThoth(t, dir, "add", "fixed", "patch", "The", "-h", "flag prints help")
	if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "The -h flag prints help") {
		t.Errorf("a change mentioning -h wasn't recorded:\n%s", out)
	}
}

func TestCheck(t *testing.T) {
	dir := newProject(t)
	if out := mustThoth(t, dir, "check"); !strings.Contains(out, "0 unreleased changes, no problems") {
		t.Errorf("check on a new project printed:\n%s", out)
	}
	e2e.Write(t, filepath.Join(dir, "changes", "fixed", "empty.md"), "---\nbump: patch\n---\n")
	e2e.Write(t, filepath.Join(dir, "changes", "fixed", "bullet.md"), "---\nbump: patch\n---\n- A bug\n")
	e2e.Write(t, filepath.Join(dir, "changes", "added", "heading.md"), "---\nbump: minor\n---\nImport\n\n## Formats\n\nCSV\n")
	e2e.Write(t, filepath.Join(dir, "changes", "added", "nobump.md"), "Export\n")
	e2e.Write(t, filepath.Join(dir, "changes", "added", "huge.md"), "---\nbump: huge\n---\nRewrite\n")
	e2e.Write(t, filepath.Join(dir, "CHANGELOG.md"), `# Changelog

## [Unreleased]

## [1.2.0] - 2026-02-01

## [1.10.0] - 2026-03-01

## [v1.2.0] - 2026-01-01
`)
	out, err := thoth(t, dir, "check")
	if err == nil {
		t.Fatalf("check with problems succeeded:\n%s", out)
	}
	for _, want := range []string{
		"empty.md: empty",
		"bullet.md: starts with a list marker",
		"heading.md: has a heading line",
		"nobump.md: no bump",
		`huge.md: bump "huge" isn't one of: major, minor, patch`,
		"CHANGELOG.md:3 has an Unreleased section",
		"CHANGELOG.md:7: 1.10.0 is listed below 1.2.0",
		"CHANGELOG.md:9: v1.2.0 repeats the section at line 5",
		"8 problems",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
}

func TestPrime(t *testing.T) {
	dir := newProject(t)
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	out := mustThoth(t, dir, "prime")
	for _, want := range []string{
		"thoth add <category> <bump> text",
		"Only the user releases",
		"deprecated  features that still work but will be removed",
		"# Unreleased changes\nNext release: a patch bump, but CHANGELOG.md has no release",
		"Fixed\n  patch  changes/fixed/a-bug.md  A bug",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("prime lacks %q:\n%s", want, out)
		}
	}
}

func TestOnboard(t *testing.T) {
	if out := mustThoth(t, t.TempDir(), "onboard"); !strings.Contains(out, "1. Create changes/categories") || !strings.Contains(out, `"command": "thoth prime"`) {
		t.Errorf("onboard in a new repository:\n%s", out)
	}
	dir := newProject(t)
	if out := mustThoth(t, dir, "onboard"); !strings.Contains(out, "1. Create changes/categories") {
		t.Errorf("onboard where changes/ exists without categories should still create them:\n%s", out)
	}
	e2e.Write(t, filepath.Join(dir, "changes", "categories"), "fixed\n")
	if out := mustThoth(t, dir, "onboard"); !strings.Contains(out, "1. Skip: the categories are listed in changes/categories") {
		t.Errorf("onboard where changes/categories exists should skip it:\n%s", out)
	}
}

func TestCheckTag(t *testing.T) {
	dir := newProject(t)
	git := func(args ...string) {
		t.Helper()
		if err := e2e.Git(dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	mustThoth(t, dir, "release", "1.0.0")
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, e2e.Read(t, changelog)+"\n[1.0.0]: https://example.com/1.0.0\n")
	git("add", "-A")
	git("commit", "-qm", "release")
	git("tag", "v1.0.0")

	mustThoth(t, dir, "add", "added", "minor", "A feature")
	mustThoth(t, dir, "release", "1.1.0")
	e2e.Write(t, changelog, e2e.Read(t, changelog)+"[1.1.0]: https://example.com/1.1.0\n")
	if out := mustThoth(t, dir, "check"); !strings.Contains(out, "no problems") {
		t.Errorf("check after an untagged release and a new link line:\n%s", out)
	}

	e2e.Write(t, changelog, strings.Replace(e2e.Read(t, changelog), "- A bug", "- A different bug", 1))
	out, err := thoth(t, dir, "check")
	if err == nil || !strings.Contains(out, "the 1.0.0 section differs from tag v1.0.0") || !strings.Contains(out, "git show v1.0.0:./CHANGELOG.md") {
		t.Errorf("check after editing a tagged section: want a problem naming git show, got %v:\n%s", err, out)
	}
}

func TestCategories(t *testing.T) {
	dir := newProject(t)
	categories := filepath.Join(dir, "changes", "categories")
	mustThoth(t, dir, "ls")
	if _, err := os.Stat(categories); err == nil {
		t.Error("ls wrote changes/categories; only add and release should")
	}

	e2e.Write(t, categories, "fixed\n\nadded\nperformance\n")
	mustThoth(t, dir, "add", "performance", "patch", "Faster search")
	mustThoth(t, dir, "add", "added", "minor", "Export")
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	if out, err := thoth(t, dir, "add", "security", "patch", "x"); err == nil || !strings.Contains(out, "use one of: fixed, added, performance, or list a new one in changes/categories") {
		t.Errorf("add to a category the file doesn't list: want an error, got %v:\n%s", err, out)
	}
	mustThoth(t, dir, "release", "1.0.0")
	got := e2e.Read(t, filepath.Join(dir, "CHANGELOG.md"))
	fixed, added, performance := strings.Index(got, "### Fixed"), strings.Index(got, "### Added"), strings.Index(got, "### Performance")
	if fixed > added || added > performance {
		t.Errorf("release should list categories in the file's order:\n%s", got)
	}

	e2e.Write(t, categories, "fixed\nfixed\n")
	if out, err := thoth(t, dir, "ls"); err == nil || !strings.Contains(out, "changes/categories:2") {
		t.Errorf("a category listed twice: want an error naming the line, got %v:\n%s", err, out)
	}
}

func TestBump(t *testing.T) {
	cases := []struct{ last, bump, want string }{
		{"1.2.3", "patch", "1.2.4"},
		{"1.2.3", "minor", "1.3.0"},
		{"v1.2.3", "major", "v2.0.0"},
		{"0.4.2", "major", "0.5.0"},
		{"0.4.2", "minor", "0.4.3"},
		{"1.2.0-rc.1", "patch", "1.2.0"},
		{"v2.0.0-beta.2", "major", "v2.0.0"},
	}
	for _, c := range cases {
		dir := newProject(t)
		e2e.Write(t, filepath.Join(dir, "CHANGELOG.md"), "# Changelog\n\n## ["+c.last+"] - 2026-01-01\n")
		mustThoth(t, dir, "add", "fixed", "patch", "A bug")
		mustThoth(t, dir, "add", "changed", c.bump, "A change")
		if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "Next release: "+c.want+" ("+c.bump+")") {
			t.Errorf("ls after %s with a %s change: want %s:\n%s", c.last, c.bump, c.want, out)
		}
		if out := mustThoth(t, dir, "release"); !strings.Contains(out, "released "+c.want) {
			t.Errorf("release after %s with a %s change: want %s:\n%s", c.last, c.bump, c.want, out)
		}
		got := e2e.Read(t, filepath.Join(dir, "CHANGELOG.md"))
		if breaking := strings.Contains(got, "- **Breaking:** A change"); breaking != (c.bump == "major") {
			t.Errorf("a %s change should be marked breaking only if major:\n%s", c.bump, got)
		}
	}

	dir := newProject(t)
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	if out, err := thoth(t, dir, "release"); err == nil || !strings.Contains(out, "thoth release 0.1.0") {
		t.Errorf("first release without a version: want an error naming one, got %v:\n%s", err, out)
	}
	e2e.Write(t, filepath.Join(dir, "CHANGELOG.md"), "# Changelog\n\n## [1.0] - 2026-01-01\n")
	if out, err := thoth(t, dir, "release"); err == nil || !strings.Contains(out, "isn't MAJOR.MINOR.PATCH") {
		t.Errorf("release after a two-part version: want an error, got %v:\n%s", err, out)
	}
	e2e.Write(t, filepath.Join(dir, "changes", "fixed", "nobump.md"), "Another\n")
	if out, err := thoth(t, dir, "release", "2.0.0"); err == nil || !strings.Contains(out, "nobump.md") {
		t.Errorf("release with a change lacking a bump: want an error naming it, got %v:\n%s", err, out)
	}
}

func TestReleaseRefuses(t *testing.T) {
	dir := newProject(t)
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, "# Changelog\n\n## [1.0.0] - 2026-01-01\n")
	bullet := filepath.Join(dir, "changes", "fixed", "bullet.md")
	e2e.Write(t, bullet, "---\nbump: patch\n---\n- A bug\n")
	if out, err := thoth(t, dir, "release"); err == nil || !strings.Contains(out, "bullet.md: starts with a list marker") {
		t.Errorf("release with a change check rejects: want an error naming it, got %v:\n%s", err, out)
	}
	e2e.Write(t, bullet, "---\nbump: patch\n---\nA bug\n")
	for _, version := range []string{"0.0.1", "foo"} {
		if out, err := thoth(t, dir, "release", version); err == nil {
			t.Errorf("release %s after 1.0.0 succeeded:\n%s", version, out)
		}
	}
	if got := e2e.Read(t, changelog); got != "# Changelog\n\n## [1.0.0] - 2026-01-01\n" {
		t.Errorf("a refused release changed CHANGELOG.md:\n%s", got)
	}
	mustThoth(t, dir, "release", "1.0.1-rc.1")
	mustThoth(t, dir, "add", "fixed", "patch", "Another")
	mustThoth(t, dir, "release", "1.0.1")
	// A newer pre-release of an unreleased core is allowed, but stepping back
	// to a pre-release of a version already released is not: 1.0.1 is final.
	mustThoth(t, dir, "add", "fixed", "patch", "Yet more")
	if out, err := thoth(t, dir, "release", "1.0.1-rc.2"); err == nil || !strings.Contains(out, "is older than 1.0.1") {
		t.Errorf("release of a pre-release of an already-released version: want a refusal, got %v:\n%s", err, out)
	}
}

// A pre-release sorts below the release it previews, so 1.2.0 goes above
// 1.2.0-rc.1, not below. The ordering check reads this off older().
func TestPreReleaseOrdering(t *testing.T) {
	dir := newProject(t)
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, "# Changelog\n\n## [1.2.0] - 2026-02-01\n\n## [1.2.0-rc.1] - 2026-01-20\n")
	if out := mustThoth(t, dir, "check"); !strings.Contains(out, "no problems") {
		t.Errorf("a release above its pre-release is the right order:\n%s", out)
	}
	e2e.Write(t, changelog, "# Changelog\n\n## [1.2.0-rc.1] - 2026-01-20\n\n## [1.2.0] - 2026-02-01\n")
	if out, err := thoth(t, dir, "check"); err == nil || !strings.Contains(out, "1.2.0 is listed below 1.2.0-rc.1") {
		t.Errorf("a pre-release above its release should be flagged as older, got %v:\n%s", err, out)
	}
}

func TestLinkedHeadings(t *testing.T) {
	dir := newProject(t)
	changelog := filepath.Join(dir, "CHANGELOG.md")
	e2e.Write(t, changelog, "# Changelog\n\n## [1.2.0](https://example.com/compare) (2026-01-01)\n\n- Old\n")
	mustThoth(t, dir, "add", "fixed", "patch", "A bug")
	if out := mustThoth(t, dir, "release"); !strings.Contains(out, "released 1.2.1") {
		t.Errorf("release after a linked heading:\n%s", out)
	}
	if got := e2e.Read(t, changelog); strings.Index(got, "## [1.2.1]") > strings.Index(got, "## [1.2.0]") {
		t.Errorf("the new section should go above the linked one:\n%s", got)
	}
}

func TestUnicodeCategory(t *testing.T) {
	dir := newProject(t)
	e2e.Write(t, filepath.Join(dir, "changes", "categories"), "été\n")
	mustThoth(t, dir, "add", "été", "patch", "Sunnier")
	if out := mustThoth(t, dir, "ls"); !strings.Contains(out, "Été\n") {
		t.Errorf("ls should capitalize the category's first letter, not its first byte:\n%s", out)
	}
}

func TestQuotedBump(t *testing.T) {
	dir := newProject(t)
	e2e.Write(t, filepath.Join(dir, "changes", "added", "quoted.md"), "---\nbump: \"minor\"\n---\nExport\n")
	if out := mustThoth(t, dir, "check"); !strings.Contains(out, "no problems") {
		t.Errorf("a quoted bump should read as the bump inside the quotes:\n%s", out)
	}
}
