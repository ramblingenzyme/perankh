package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"perankh/internal/e2e"
)

var raBin string

// testDir is where test projects keep their ADRs: ra's default.
const testDir = "docs/adr"

func TestMain(m *testing.M) {
	os.Exit(e2e.Main(m, "ra", &raBin))
}

func ra(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return e2e.Run(t, raBin, dir, args...)
}

func mustRA(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return e2e.MustRun(t, raBin, dir, args...)
}

// project returns a directory with an empty docs/adr.
func project(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, testDir), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	return e2e.Read(t, filepath.Join(dir, testDir, name))
}

// write puts an ADR in place behind ra's back, as a hand edit or merge would.
func write(t *testing.T, dir, name, content string) {
	t.Helper()
	e2e.Write(t, filepath.Join(dir, testDir, name), content)
}

func accept(t *testing.T, dir, name string) {
	t.Helper()
	write(t, dir, name, strings.Replace(read(t, dir, name), "status: proposed", "status: accepted", 1))
}

func TestNew(t *testing.T) {
	bare := t.TempDir()
	if out, err := ra(t, bare, "new", "x"); err == nil || !strings.Contains(out, "mkdir -p docs/adr") {
		t.Errorf("new without docs/adr: want an error naming the mkdir, got %v:\n%s", err, out)
	}

	dir := project(t)
	sub := filepath.Join(dir, "src", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// MADR keeps non-ADR files in the directory; they don't take a number.
	write(t, dir, "README.md", "# Decisions\n")
	write(t, dir, "adr-template.md", "# {title}\n")

	// From a subdirectory, to exercise the walk up to docs/adr.
	if got := strings.TrimSpace(mustRA(t, sub, "new", "Use", "Postgres!")); got != "../../docs/adr/0001-use-postgres.md" {
		t.Errorf("new printed %q; want the path relative to the working directory", got)
	}
	mustRA(t, dir, "new", "Cache: in-process")
	got := read(t, dir, "0002-cache-in-process.md")
	for _, want := range []string{"---\nstatus: proposed\ndate: ", "\n---\n\n# Cache: in-process\n",
		// Each MADR section says what belongs in it, in a line the writer replaces.
		"## Context and Problem Statement\n\n{The situation", "## Considered Options\n\n{Each option", "## Decision Outcome\n\n{The option chosen", "### Consequences\n\n{What follows"} {
		if !strings.Contains(got, want) {
			t.Errorf("new ADR lacks %q:\n%s", want, got)
		}
	}
	if out, err := ra(t, dir, "new", "?!"); err == nil {
		t.Errorf("new with a title that can't name a file succeeded:\n%s", out)
	}
	if out := mustRA(t, dir, "check"); out != "2 ADRs, no problems\n" {
		t.Errorf("check:\n%s", out)
	}
	one := project(t)
	mustRA(t, one, "new", "Only")
	if out := mustRA(t, one, "check"); out != "1 ADR, no problems\n" {
		t.Errorf("check with one ADR:\n%s", out)
	}
}

func TestSupersede(t *testing.T) {
	dir := project(t)
	mustRA(t, dir, "new", "Use Postgres")
	if out, err := ra(t, dir, "supersede", "1", "Use SQLite"); err == nil || !strings.Contains(out, "only an accepted or amended ADR") {
		t.Errorf("superseding a proposed ADR: want refusal, got %v:\n%s", err, out)
	}
	accept(t, dir, "0001-use-postgres.md")

	mustRA(t, dir, "supersede", "0001-use-postgres", "Use", "SQLite")
	old := read(t, dir, "0001-use-postgres.md")
	if !strings.Contains(old, "\nstatus: superseded by [ADR-0002](0002-use-sqlite.md)\n") {
		t.Errorf("old ADR's status doesn't link its replacement:\n%s", old)
	}
	if replacement := read(t, dir, "0002-use-sqlite.md"); !strings.Contains(replacement, "Replaces [ADR-0001](0001-use-postgres.md).") {
		t.Errorf("replacement doesn't say what it replaces:\n%s", replacement)
	}
	mustRA(t, dir, "check")
}

func TestAmend(t *testing.T) {
	dir := project(t)
	mustRA(t, dir, "new", "Store tasks in one file")
	if out, err := ra(t, dir, "amend", "1", "Archive"); err == nil || !strings.Contains(out, "can be amended") {
		t.Errorf("amending a proposed ADR: want refusal, got %v:\n%s", err, out)
	}
	accept(t, dir, "0001-store-tasks-in-one-file.md")

	mustRA(t, dir, "amend", "1", "Archive closed tasks")
	accept(t, dir, "0002-archive-closed-tasks.md")
	mustRA(t, dir, "amend", "1", "Split by year")
	if got := read(t, dir, "0001-store-tasks-in-one-file.md"); !strings.Contains(got,
		"\nstatus: amended by [ADR-0002](0002-archive-closed-tasks.md), [ADR-0003](0003-split-by-year.md)\n") {
		t.Errorf("amended ADR's status doesn't list both amendments:\n%s", got)
	}
	if got := read(t, dir, "0003-split-by-year.md"); !strings.Contains(got, "Amends [ADR-0001](0001-store-tasks-in-one-file.md).") {
		t.Errorf("amendment doesn't say what it amends:\n%s", got)
	}
	// An amended decision can still be replaced outright.
	mustRA(t, dir, "supersede", "1", "Use a database")
	mustRA(t, dir, "check")
}

func TestCheck(t *testing.T) {
	dir := project(t)
	write(t, dir, "0001-no-front.md", "# No frontmatter\n")
	write(t, dir, "0002-bad-status.md", "---\nstatus: done\n---\n# Bad status\n")
	write(t, dir, "0003-bare-number.md", "---\nstatus: superseded by ADR-0004\n---\n# Bare\n")
	write(t, dir, "0004-missing.md", "---\nstatus: superseded by [ADR-0099](0099-gone.md)\n---\n# Missing\n")
	write(t, dir, "0005-to-rejected.md", "---\nstatus: superseded by [ADR-0006](0006-rejected.md)\n---\n# To rejected\n")
	write(t, dir, "0006-rejected.md", "---\nstatus: \"rejected\"\n---\n# Rejected, quoted as MADR's template does\n")
	write(t, dir, "0007-cycle-a.md", "---\nstatus: superseded by [ADR-0008](0008-cycle-b.md)\n---\n# A\n")
	write(t, dir, "0008-cycle-b.md", "---\nstatus: superseded by [ADR-0007](./0007-cycle-a.md)\n---\n# B\n")
	write(t, dir, "0009-untitled.md", "---\nstatus: accepted\n---\n")
	write(t, dir, "0010-amended.md", "---\nstatus: amended by [ADR-0011](0011-amends.md), [ADR-0006](0006-rejected.md), [ADR-0098](0098-gone.md)\n---\n# Amended\n")
	write(t, dir, "0011-amends.md", "---\nstatus: accepted\n---\n# Amends\n")
	write(t, dir, "0012-amended-bare.md", "---\nstatus: amended by ADR-0011\n---\n# Amended bare\n")
	write(t, dir, "0013-body-links.md", "---\nstatus: accepted\n---\n# Body links\n\nSee [gone](0099-nope.md), [here](0011-amends.md), and [site](https://example.com/1-2.md).\n")

	out, err := ra(t, dir, "check")
	if err == nil {
		t.Fatalf("check passed:\n%s", out)
	}
	for _, want := range []string{
		"0001-no-front.md: no status",
		`0002-bad-status.md: status "done" isn't one of: proposed, accepted`,
		"0003-bare-number.md: status \"superseded by ADR-0004\" must link the replacement",
		"0004-missing.md: superseded by 0099-gone.md, which isn't in",
		"0005-to-rejected.md: superseded by 0006-rejected, which was rejected",
		"0007-cycle-a.md: supersede cycle: 0007-cycle-a → 0008-cycle-b → 0007-cycle-a",
		"0008-cycle-b.md: supersede cycle",
		`0009-untitled.md: no "# Title" heading`,
		"0010-amended.md: amended by 0006-rejected, which was rejected",
		"0010-amended.md: amended by 0098-gone.md, which isn't in",
		"0012-amended-bare.md: status \"amended by ADR-0011\" must link each amending ADR",
		"0013-body-links.md: links to 0099-nope.md, which isn't in",
		"12 problems",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "0006-rejected.md") {
		t.Errorf("check flagged a quoted status:\n%s", out)
	}
	// A body link to an ADR in the set, and an external URL that happens to
	// match the ADR filename shape, are both fine and must not be reported.
	if strings.Contains(out, "1-2.md") || strings.Contains(out, "links to 0011-amends.md") {
		t.Errorf("check flagged a valid body link or an external URL:\n%s", out)
	}
}

// Two branches each add ADR 0002, one of them supersedes 0001, and a third
// mentions one of them in prose. After the merge, check reports the clash,
// and renumbering one rewrites exactly the links to it.
func TestRenumberAfterMerge(t *testing.T) {
	dir := project(t)
	write(t, dir, "0001-use-postgres.md", "---\nstatus: superseded by [ADR-0002](0002-use-sqlite.md)\n---\n# 1. Use Postgres\n")
	write(t, dir, "0002-use-sqlite.md", "---\nstatus: accepted\n---\n# 2. Use SQLite\n\nReplaces [ADR-0001](0001-use-postgres.md).\n")
	write(t, dir, "0002-cache-in-process.md", "---\nstatus: accepted\n---\n# 2. Cache in process\n\nSee [ADR-0002](0002-use-sqlite.md) and [the cache](0002-cache-in-process.md).\n")
	write(t, dir, "0003-logging.md", "---\nstatus: accepted\n---\n# 3. Logging\n\nAs ADR 2 says, the cache is local.\n")

	out, err := ra(t, dir, "check")
	if err == nil || !strings.Contains(out, "2 ADRs share number 2") ||
		!strings.Contains(out, "ra renumber 0002-use-sqlite") || !strings.Contains(out, "ra renumber 0002-cache-in-process") {
		t.Fatalf("check doesn't report the clash with both commands:\n%s", out)
	}
	if out, err := ra(t, dir, "renumber", "2"); err == nil || !strings.Contains(out, "0002-cache-in-process, 0002-use-sqlite") {
		t.Errorf("renumber by a shared number: want refusal listing both, got %v:\n%s", err, out)
	}

	out = mustRA(t, dir, "renumber", "0002-use-sqlite")
	if !strings.Contains(out, "0003-logging.md:6: As ADR 2 says") {
		t.Errorf("renumber didn't report the prose mention:\n%s", out)
	}
	if strings.Contains(out, "0002-cache-in-process.md:") {
		t.Errorf("renumber reported a mention inside a link as prose:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, testDir, "0002-use-sqlite.md")); err == nil {
		t.Error("old file still exists")
	}
	for name, want := range map[string]string{
		"0004-use-sqlite.md":       "# 4. Use SQLite\n",
		"0001-use-postgres.md":     "status: superseded by [ADR-0004](0004-use-sqlite.md)\n",
		"0002-cache-in-process.md": "See [ADR-0004](0004-use-sqlite.md) and [the cache](0002-cache-in-process.md).",
	} {
		if got := read(t, dir, name); !strings.Contains(got, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, got)
		}
	}
	if got := read(t, dir, "0003-logging.md"); !strings.Contains(got, "As ADR 2 says") {
		t.Errorf("renumber rewrote prose it can't be sure of:\n%s", got)
	}
	mustRA(t, dir, "check")
}

func TestPrime(t *testing.T) {
	dir := project(t)
	mustRA(t, dir, "new", "Use Postgres")
	accept(t, dir, "0001-use-postgres.md")
	mustRA(t, dir, "supersede", "1", "Use SQLite")
	mustRA(t, dir, "new", "Cache in process")
	write(t, dir, "0004-tried-redis.md", "---\nstatus: rejected\n---\n# Tried Redis\n")
	write(t, dir, "0005-cache-size.md", "---\nstatus: amended by [ADR-0006](0006-cache-ttl.md)\n---\n# Cache size\n")
	write(t, dir, "0006-cache-ttl.md", "---\nstatus: accepted\n---\n# Cache TTL\n")

	out := mustRA(t, dir, "prime")
	guide, inForce, ok := strings.Cut(out, "# Decisions in force or proposed")
	if !ok {
		t.Fatalf("prime layout:\n%s", out)
	}
	// The commands an agent needs, and the rules it would otherwise break.
	for _, w := range []string{"ra new", "ra supersede", "ra amend", "ra check", "renumber", "Only the user accepts", "raise it with the user", "replace each {…} line"} {
		if !strings.Contains(guide, w) {
			t.Errorf("prime's guidance doesn't mention %q", w)
		}
	}
	// The directory once, then a number per ADR rather than its path.
	for _, w := range []string{" in docs/adr\n", "0002  Use SQLite        proposed", "Cache in process",
		"0005  Cache size        amended by ADR-0006\n", "Cache TTL"} {
		if !strings.Contains(inForce, w) {
			t.Errorf("decisions in force lack %q:\n%s", w, inForce)
		}
	}
	for _, w := range []string{"Use Postgres", "Tried Redis", ".md"} {
		if strings.Contains(inForce, w) {
			t.Errorf("decisions in force list %q, which isn't in force:\n%s", w, inForce)
		}
	}

	if out := mustRA(t, project(t), "prime"); !strings.HasSuffix(out, "# Decisions in force or proposed, in docs/adr\n(none)\n") {
		t.Errorf("prime with no ADRs:\n%s", out)
	}
}

// ls lists every ADR with its title and status, in number order, using
// prime's table but without its guidance or its in-force filter: the
// superseded and rejected decisions a person is deciding whether to clean up
// are exactly what ls should show.
func TestLs(t *testing.T) {
	dir := project(t)
	write(t, dir, "0001-use-postgres.md", "---\nstatus: accepted\n---\n# Use Postgres\n")
	write(t, dir, "0002-use-sqlite.md", "---\nstatus: proposed\n---\n# Use SQLite\n")
	write(t, dir, "0003-use-mongo.md", "---\nstatus: rejected\n---\n# Use Mongo\n")
	write(t, dir, "0004-use-mysql.md", "---\nstatus: superseded by [ADR-0002](0002-use-sqlite.md)\n---\n# Use MySQL\n")

	out := mustRA(t, dir, "ls")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("ls lists every ADR, want 4 lines:\n%s", out)
	}
	for i, want := range []string{"0001", "0002", "0003", "0004"} {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("ls line %d should start with %s:\n%s", i+1, want, out)
		}
	}
	// Every status appears, including the ones prime omits; a status link
	// shows as its label, not its path.
	for _, w := range []string{"accepted", "proposed", "rejected", "superseded by ADR-0002\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("ls lacks status %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, ".md") || strings.Contains(out, "# ") {
		t.Errorf("ls shows a path or a heading, not just title and status:\n%s", out)
	}

	// The distinction from prime: a superseded ADR is history, shown by ls
	// but left out of prime's in-force list.
	if prime := mustRA(t, dir, "prime"); strings.Contains(prime, "Use MySQL") {
		t.Errorf("prime should omit the superseded ADR that ls lists:\n%s", prime)
	}

	if out := mustRA(t, project(t), "ls"); out != "" {
		t.Errorf("ls with no ADRs should print nothing, got:\n%s", out)
	}
	if out, err := ra(t, dir, "ls", "-x"); err == nil || !strings.Contains(out, "usage: ra ls") {
		t.Errorf("ls with an argument: want usage, got %v:\n%s", err, out)
	}
}

func TestOnboard(t *testing.T) {
	out := mustRA(t, t.TempDir(), "onboard")
	for _, w := range []string{"Ask the user where", "mkdir -p docs/adr", ".adr-dir", `"command": "ra prime"`, "ra check", "ra new"} {
		if !strings.Contains(out, w) {
			t.Errorf("onboard doesn't mention %q:\n%s", w, out)
		}
	}
	if out := mustRA(t, project(t), "onboard"); !strings.Contains(out, "Skip: ADRs live in docs/adr") {
		t.Errorf("onboard in a set-up repository:\n%s", out)
	}
}

func TestHelpWritesNothing(t *testing.T) {
	dir := project(t)
	out, err := ra(t, dir, "new", "-h")
	if err == nil || !strings.Contains(out, "usage: ra new title") {
		t.Errorf("new -h: want its usage, got %v:\n%s", err, out)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, testDir)); len(entries) > 0 {
		t.Errorf("new -h wrote %s", entries[0].Name())
	}
	if out := mustRA(t, dir, "new", "Drop", "the", "-h", "flag"); !strings.Contains(out, "0001-drop-the-h-flag.md") {
		t.Errorf("a title mentioning -h should still write an ADR, got:\n%s", out)
	}
}

func TestFindDir(t *testing.T) {
	mkdir := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker := func(t *testing.T, dir, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, ".adr-dir"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// MADR's directory needs no .adr-dir.
	dir := t.TempDir()
	mkdir(t, filepath.Join(dir, "docs/decisions"))
	if got := strings.TrimSpace(mustRA(t, dir, "new", "x")); got != "docs/decisions/0001-x.md" {
		t.Errorf("new with docs/decisions wrote %q", got)
	}

	// Two usual directories: ra won't guess.
	mkdir(t, filepath.Join(dir, "doc/adr"))
	if out, err := ra(t, dir, "check"); err == nil || !strings.Contains(out, "docs/decisions and doc/adr") || !strings.Contains(out, ".adr-dir") {
		t.Errorf("two candidate directories: want refusal naming both and .adr-dir, got %v:\n%s", err, out)
	}

	// .adr-dir wins, read from a subdirectory, with adr-tools' trailing newline.
	sub := filepath.Join(dir, "src")
	mkdir(t, sub)
	mkdir(t, filepath.Join(dir, "architecture/records"))
	marker(t, dir, "architecture/records\n")
	if got := strings.TrimSpace(mustRA(t, sub, "new", "y")); got != "../architecture/records/0001-y.md" {
		t.Errorf("new with .adr-dir wrote %q", got)
	}
	if out := mustRA(t, dir, "onboard"); !strings.Contains(out, "Skip: ADRs live in architecture/records") {
		t.Errorf("onboard ignores .adr-dir:\n%s", out)
	}

	marker(t, dir, "nowhere")
	if out, err := ra(t, dir, "check"); err == nil || !strings.Contains(out, "names nowhere, which isn't a directory") {
		t.Errorf(".adr-dir naming a missing directory: got %v:\n%s", err, out)
	}
	marker(t, dir, "  \n")
	if out, err := ra(t, dir, "check"); err == nil || !strings.Contains(out, ".adr-dir is empty") {
		t.Errorf("empty .adr-dir: got %v:\n%s", err, out)
	}
}
