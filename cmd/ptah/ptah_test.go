package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"perankh/internal/e2e"
)

var ptahBin string

func TestMain(m *testing.M) {
	os.Exit(e2e.Main(m, "ptah", &ptahBin))
}

func ptah(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return e2e.Run(t, ptahBin, dir, args...)
}

func mustPtah(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return e2e.MustRun(t, ptahBin, dir, args...)
}

func addTask(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return strings.TrimSpace(mustPtah(t, dir, append([]string{"add"}, args...)...))
}

// recset edits tasks.rec behind ptah's back, as a hand edit or merge would.
func recset(t *testing.T, dir, id string, args ...string) {
	t.Helper()
	args = slices.Concat([]string{"-t", "Task", "-e", "Id = '" + id + "'"}, args, []string{filepath.Join(dir, dbFile)})
	if out, err := exec.Command("recset", args...).CombinedOutput(); err != nil {
		t.Fatalf("recset: %v\n%s", err, out)
	}
}

// listIDs returns the first column of ptah's table output, skipping warnings.
func listIDs(t *testing.T, dir string, args ...string) []string {
	t.Helper()
	var ids []string
	for line := range strings.Lines(mustPtah(t, dir, args...)) {
		if !strings.HasPrefix(line, "ptah: warning:") {
			ids = append(ids, strings.Fields(line)[0])
		}
	}
	return ids
}

// ptahWithEditor runs ptah with a shell script as $EDITOR.
func ptahWithEditor(t *testing.T, dir, script string, args ...string) (string, error) {
	t.Helper()
	editor := filepath.Join(dir, "editor.sh")
	if err := os.WriteFile(editor, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(ptahBin, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "VISUAL=", "EDITOR="+editor, noTTYEnv+"=1")
	out, err := c.CombinedOutput()
	return string(out), err
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestAddAndList(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, dbFile)

	mustPtah(t, dir, "init")
	if _, err := ptah(t, dir, "init"); err == nil {
		t.Error("second init succeeded; want refusal to overwrite")
	}

	// Run from a subdirectory to exercise the walk up to tasks.rec.
	bug := addTask(t, sub, "-t", "Bug", "-l", "ui", "fix", "the", "thing")
	if !regexp.MustCompile(`^[a-hjkmnp-z2-9]{4}$`).MatchString(bug) {
		t.Fatalf("id %q doesn't match the schema's Id format", bug)
	}
	second := addTask(t, sub, "second")

	ls := mustPtah(t, dir, "ls")
	for _, want := range []string{bug, second, "ToDo", "Bug", "fix the thing"} {
		if !strings.Contains(ls, want) {
			t.Errorf("ls missing %q:\n%s", want, ls)
		}
	}
	raw := mustPtah(t, dir, "ls", "-rec")
	for _, want := range []string{"Label: ui", "Created: "} {
		if !strings.Contains(raw, want) {
			t.Errorf("ls -rec missing %q:\n%s", want, raw)
		}
	}

	// Closed statuses start at %ptah_closed: Done, so WontDo is closed too.
	recset(t, dir, bug, "-f", "Status", "-s", "WontDo")
	if ls := mustPtah(t, dir, "ls"); strings.Contains(ls, bug) {
		t.Errorf("ls shows closed task %s:\n%s", bug, ls)
	}
	if ls := mustPtah(t, dir, "ls", "-a"); !strings.Contains(ls, bug) {
		t.Errorf("ls -a missing closed task %s:\n%s", bug, ls)
	}

	if _, err := ptah(t, dir, "add", "-t", "NotAType", "x"); err == nil {
		t.Error("add with a type outside the enum succeeded")
	}

	// A hand-broken file is reported up front, naming the bad line.
	f, err := os.OpenFile(db, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\nId: BAD!\nTitle: x\nStatus: ToDo\nCreated: Sat, 05 Dec 2026 00:00:00 +0000\n"); err != nil {
		t.Fatal(err)
	}
	must(t, f.Close())
	out, err := ptah(t, dir, "ls")
	if err == nil || !strings.Contains(out, "tasks.rec:") {
		t.Errorf("ls on broken file: err=%v, want recfix error naming the line:\n%s", err, out)
	}
}

func TestRelations(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	refused := func(args ...string) {
		t.Helper()
		if out, err := ptah(t, dir, args...); err == nil {
			t.Errorf("ptah %v succeeded; want refusal\n%s", args, out)
		}
	}
	db := func() string { return mustPtah(t, dir, "ls", "-a", "-rec") }

	epic := addTask(t, dir, "-t", "Epic", "epic")
	story := addTask(t, dir, "-t", "Story", "story")
	story2 := addTask(t, dir, "-t", "Story", "story two")
	sub := addTask(t, dir, "-t", "Subtask", "sub")
	free := addTask(t, dir, "untyped")

	// Levels: strictly downward, any distance; untyped tasks are unconstrained.
	mustPtah(t, dir, "link", story, "parent", epic)
	mustPtah(t, dir, "link", sub, "parent", story)
	refused("link", epic, "parent", story)
	refused("link", story2, "parent", story)
	mustPtah(t, dir, "link", free, "parent", sub)
	mustPtah(t, dir, "link", sub, "parent", epic) // replaces, doesn't add
	if n := strings.Count(db(), "Parent: "+epic); n != 2 {
		t.Errorf("want 2 tasks parented to %s, got %d:\n%s", epic, n, db())
	}
	refused("link", epic, "parent", epic)

	// A BlockedBy cycle through three tasks is refused.
	mustPtah(t, dir, "link", story, "blocked-by", story2)
	mustPtah(t, dir, "link", story2, "BlockedBy", free)
	refused("link", free, "blocked-by", story)

	// Related is symmetric: stored once, removable from either end.
	mustPtah(t, dir, "link", story, "related", story2)
	mustPtah(t, dir, "link", story2, "related", story)
	if n := strings.Count(db(), "Related: "); n != 1 {
		t.Errorf("want 1 Related field, got %d:\n%s", n, db())
	}
	mustPtah(t, dir, "unlink", story2, "related", story)
	if strings.Contains(db(), "Related: ") {
		t.Errorf("Related link survived unlink:\n%s", db())
	}

	// A dangling reference (as a merge could leave) warns but doesn't block
	// unrelated writes, and unlink repairs it.
	recset(t, dir, epic, "-f", "BlockedBy", "-a", "zzzz")
	out := mustPtah(t, dir, "link", story, "related", sub)
	if !strings.Contains(out, "warning: "+epic+": BlockedBy zzzz: no such task") {
		t.Errorf("no dangling-reference warning:\n%s", out)
	}
	mustPtah(t, dir, "unlink", epic, "blocked-by", "zzzz")
	if out := mustPtah(t, dir, "ls"); strings.Contains(out, "warning") {
		t.Errorf("warning survived unlink:\n%s", out)
	}

	// edit goes through the same checks: retyping sub (parented to epic) as
	// an Epic is refused, the editor reopens with why, and emptying cancels.
	seen := filepath.Join(dir, "seen.txt")
	script := `if grep -q '^# Not saved' "$1"; then cp "$1" ` + seen + `; : > "$1"
else sed -i 's/^Type: .*/Type: Epic/' "$1"; fi
`
	if out, err := ptahWithEditor(t, dir, script, "edit", sub); err == nil {
		t.Errorf("edit to a level-breaking type succeeded:\n%s", out)
	}
	if note, _ := os.ReadFile(seen); !strings.Contains(string(note), "can't be a child of "+epic) {
		t.Errorf("editor reopened without the level error:\n%s", note)
	}
	if out := mustPtah(t, dir, "show", sub); !strings.Contains(out, "Type:     Subtask") {
		t.Errorf("refused edit changed the task:\n%s", out)
	}

	// ls filters: by parent, type, label (all must match), explicit status.
	ids := func(args ...string) []string {
		got := listIDs(t, dir, append([]string{"ls"}, args...)...)
		slices.Sort(got)
		return got
	}
	mustPtah(t, dir, "mv", free, "Done")
	tagged := addTask(t, dir, "-l", "ui", "-l", "api", "tagged")
	mustPtah(t, dir, "add", "-l", "ui", "ui only")
	session := addTask(t, dir, "-d", "Expires the redis cache on logout", "Sessions")
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"-p", epic}, []string{story, sub}},
		{[]string{"-t", "Story"}, []string{story, story2}},
		{[]string{"-l", "ui", "-l", "api"}, []string{tagged}},
		{[]string{"-s", "Done"}, []string{free}},
		{[]string{"-q", "story"}, []string{story, story2}},
		{[]string{"-q", "LOGOUT"}, []string{session}},
	} {
		slices.Sort(tc.want)
		if got := ids(tc.args...); !slices.Equal(got, tc.want) {
			t.Errorf("ls %v = %v, want %v", tc.args, got, tc.want)
		}
	}
	// -q is case-insensitive over title AND description; a no-match is empty.
	if got := ids("-q", "redis"); !slices.Equal(got, []string{session}) {
		t.Errorf("ls -q redis = %v, want just the session task's description match", got)
	}
	if got := listIDs(t, dir, "ls", "-q", "nothingmatches"); len(got) != 0 {
		t.Errorf("ls -q with no match listed %v", got)
	}
	if _, err := ptah(t, dir, "ls", "-s", "Nope"); err == nil {
		t.Error("ls -s with an unknown status succeeded")
	}
}

func TestShowAndNext(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	closeTask := func(id string) { recset(t, dir, id, "-f", "Status", "-s", "Done") }
	next := func() []string { return listIDs(t, dir, "next") }
	wantNext := func(want ...string) {
		t.Helper()
		got := next()
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("next = %v, want %v", got, want)
		}
	}

	epic := addTask(t, dir, "-t", "Epic", "epic")
	story := addTask(t, dir, "-t", "Story", "story")
	sub := addTask(t, dir, "-t", "Subtask", "sub")
	waiting := addTask(t, dir, "waiting")
	blocker := addTask(t, dir, "blocker")
	mustPtah(t, dir, "link", story, "parent", epic)
	mustPtah(t, dir, "link", sub, "parent", story)
	mustPtah(t, dir, "link", waiting, "blocked-by", blocker)
	mustPtah(t, dir, "link", waiting, "related", blocker)

	// Containers wait for their children; blocked tasks wait for blockers.
	wantNext(sub, blocker)
	closeTask(blocker)
	wantNext(sub, waiting)
	closeTask(sub)
	wantNext(story, waiting)

	// Both directions of every relation.
	for id, want := range map[string][]string{
		story:   {"Parent:\n" + epic, "Children:\n" + sub},
		waiting: {"Blocked by:\n" + blocker, "Related:\n" + blocker},
		blocker: {"Blocks:\n" + waiting, "Related:\n" + waiting},
	} {
		out := mustPtah(t, dir, "show", id)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("show %s missing %q:\n%s", id, w, out)
			}
		}
	}

	// A dangling blocker can't block, and show keeps it visible.
	recset(t, dir, story, "-f", "BlockedBy", "-a", "zzzz")
	wantNext(story, waiting)
	if out := mustPtah(t, dir, "show", story); !strings.Contains(out, "zzzz") || !strings.Contains(out, "(no such task)") {
		t.Errorf("show hides dangling reference:\n%s", out)
	}

	// Started work comes first, though story was created earlier.
	mustPtah(t, dir, "mv", waiting, "InProgress")
	if got := next(); got[0] != waiting {
		t.Errorf("next = %v, want %s (InProgress) first", got, waiting)
	}

	// A blocker on the epic holds back the story under it too.
	mustPtah(t, dir, "unlink", story, "blocked-by", "zzzz")
	epicBlocker := addTask(t, dir, "epic blocker")
	mustPtah(t, dir, "link", epic, "blocked-by", epicBlocker)
	wantNext(waiting, epicBlocker)

	// But a parent waiting on its own child doesn't block that child.
	mustPtah(t, dir, "unlink", epic, "blocked-by", epicBlocker)
	part := addTask(t, dir, "-t", "Subtask", "-p", story, "part")
	mustPtah(t, dir, "link", story, "blocked-by", part)
	wantNext(waiting, epicBlocker, part)
}

func TestMvEditRm(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	show := func(id string) string { return mustPtah(t, dir, "show", id) }

	story := addTask(t, dir, "-t", "Story", "story")
	blocker := addTask(t, dir, "blocker")
	sub := addTask(t, dir, "-t", "Subtask", "sub")
	other := addTask(t, dir, "other")
	mustPtah(t, dir, "link", sub, "parent", story)
	mustPtah(t, dir, "link", story, "blocked-by", blocker)
	mustPtah(t, dir, "link", story, "blocked-by", other)
	mustPtah(t, dir, "link", other, "related", blocker)

	// mv: enum-checked, warns on open blockers but still moves.
	if _, err := ptah(t, dir, "mv", story, "Nope"); err == nil {
		t.Error("mv to unknown status succeeded")
	}
	out := mustPtah(t, dir, "mv", story, "InProgress")
	if !strings.Contains(out, "still blocked by "+blocker+", "+other) {
		t.Errorf("mv didn't warn about open blockers:\n%s", out)
	}
	if !strings.Contains(show(story), "Status:   InProgress") {
		t.Errorf("mv didn't move:\n%s", show(story))
	}
	if out := mustPtah(t, dir, "mv", story, "WontDo"); strings.Contains(out, "warning") {
		t.Errorf("closing a blocked task warned:\n%s", out)
	}
	mustPtah(t, dir, "mv", story, "InProgress")

	// edit: the editor is a script. First pass writes an invalid record;
	// once ptah reopens it with the error on top, it writes a valid one.
	script := `if grep -q '^# Not saved' "$1"; then
  sed -i -e '/^#/d' -e 's/^Type: .*/Type: Bug/' "$1"
else
  sed -i -e 's/^Title: .*/Title: renamed/' -e 's/^Type: .*/Type: Nope/' "$1"
  printf 'Description: line one\n+ line two\n' >> "$1"
fi
`
	if out, err := ptahWithEditor(t, dir, script, "edit", story); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	got := show(story)
	for _, want := range []string{"renamed", "Type:     Bug", "line one\nline two", "Blocked by:"} {
		if !strings.Contains(got, want) {
			t.Errorf("after edit, show missing %q:\n%s", want, got)
		}
	}
	// Edited in place: still the first task in the file.
	data, err := os.ReadFile(filepath.Join(dir, dbFile))
	if err != nil {
		t.Fatal(err)
	}
	if first := regexp.MustCompile(`(?m)^Id: (\w+)`).FindStringSubmatch(string(data)); first == nil || first[1] != story {
		t.Errorf("edit moved the record:\n%s", data)
	}

	// rm removes every reference in the same write.
	out = mustPtah(t, dir, "rm", blocker)
	for _, want := range []string{story + " BlockedBy", other + " Related"} {
		if !strings.Contains(out, "unlink "+want) {
			t.Errorf("rm output missing %q:\n%s", want, out)
		}
	}
	if raw := mustPtah(t, dir, "ls", "-a", "-rec"); strings.Contains(raw, blocker) {
		t.Errorf("references to %s survived rm:\n%s", blocker, raw)
	}
	if !strings.Contains(show(story), other) {
		t.Errorf("rm took the other blocker with it:\n%s", show(story))
	}
	mustPtah(t, dir, "rm", story)
	if strings.Contains(show(sub), "Parent:") {
		t.Errorf("child kept a parent that was removed:\n%s", show(sub))
	}
}

func TestRmRecursive(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	rmWith := func(answer string, args ...string) (string, error) {
		c := exec.Command(ptahBin, append([]string{"rm"}, args...)...)
		c.Dir = dir
		c.Stdin = strings.NewReader(answer)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	all := func() string { return mustPtah(t, dir, "ls", "-a") }

	epic := addTask(t, dir, "-t", "Epic", "epic")
	story := addTask(t, dir, "-t", "Story", "story")
	sub := addTask(t, dir, "-t", "Subtask", "sub")
	leaf := addTask(t, dir, "leaf under sub")
	outside := addTask(t, dir, "outside")
	mustPtah(t, dir, "link", story, "parent", epic)
	mustPtah(t, dir, "link", sub, "parent", story)
	mustPtah(t, dir, "link", leaf, "parent", sub)
	mustPtah(t, dir, "link", outside, "blocked-by", sub)

	// Declining deletes nothing.
	if out, err := rmWith("n\n", "-r", story); err == nil || !strings.Contains(out, "Delete these 3 tasks?") {
		t.Errorf("rm -r declined: err=%v\n%s", err, out)
	}
	for _, id := range []string{story, sub, leaf} {
		if !strings.Contains(all(), id) {
			t.Errorf("declined rm -r deleted %s", id)
		}
	}

	// Confirming deletes the subtree, lists it first, and unlinks survivors.
	out, err := rmWith("y\n", "-r", story)
	if err != nil {
		t.Fatalf("rm -r: %v\n%s", err, out)
	}
	for _, want := range []string{story, sub, leaf, "unlink " + outside + " BlockedBy " + sub} {
		if !strings.Contains(out, want) {
			t.Errorf("rm -r output missing %q:\n%s", want, out)
		}
	}
	got := all()
	for _, id := range []string{story, sub, leaf} {
		if strings.Contains(got, id) {
			t.Errorf("rm -r left %s:\n%s", id, got)
		}
	}
	for _, id := range []string{epic, outside} {
		if !strings.Contains(got, id) {
			t.Errorf("rm -r took %s outside the subtree:\n%s", id, got)
		}
	}

	// No children: nothing to confirm.
	if out, err := rmWith("", "-r", outside); err != nil || strings.Contains(out, "Delete these") {
		t.Errorf("rm -r on a leaf prompted or failed: err=%v\n%s", err, out)
	}
}

// gitRepo runs git isolated from the user's config.
func gitRepo(t *testing.T, dir string) func(args ...string) error {
	t.Helper()
	return func(args ...string) error {
		return e2e.Git(dir, args...)
	}
}

func TestFixMergesByRecord(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	path := filepath.Join(dir, dbFile)

	must(t, git("init", "-q", "-b", "main"))
	mustPtah(t, dir, "init")
	a, b, c := addTask(t, dir, "alpha"), addTask(t, dir, "beta"), addTask(t, dir, "gamma")
	must(t, git("add", "."))
	must(t, git("commit", "-qm", "base"))

	must(t, git("checkout", "-qb", "theirs"))
	recset(t, dir, a, "-f", "Title", "-s", "alpha theirs")
	recset(t, dir, b, "-f", "Label", "-a", "api")
	mustPtah(t, dir, "rm", c)
	theirsNew := addTask(t, dir, "theirs new")
	must(t, git("commit", "-qam", "theirs"))

	must(t, git("checkout", "-q", "main"))
	mustPtah(t, dir, "mv", a, "InProgress")
	recset(t, dir, b, "-f", "Label", "-a", "ui")
	oursNew := addTask(t, dir, "ours new")
	must(t, git("commit", "-qam", "ours"))

	if git("merge", "-q", "theirs") == nil {
		t.Fatal("merge succeeded as text; the test needs a line conflict")
	}
	if out, err := ptah(t, dir, "fix"); err == nil || !strings.Contains(out, "conflict markers") {
		t.Errorf("fix without -write on a conflicted file: err=%v\n%s", err, out)
	}
	mustPtah(t, dir, "fix", "-write")

	// Each side's change to a different field of the same task survives,
	// labels merge as a set, adds from both sides stay, theirs' delete holds.
	if out := mustPtah(t, dir, "show", a); !strings.Contains(out, "alpha theirs") || !strings.Contains(out, "InProgress") {
		t.Errorf("field-level merge lost a side:\n%s", out)
	}
	if out := mustPtah(t, dir, "show", b); !strings.Contains(out, "Labels:   ui, api") {
		t.Errorf("labels didn't merge as a set:\n%s", out)
	}
	all := mustPtah(t, dir, "ls", "-a")
	if !strings.Contains(all, theirsNew) || !strings.Contains(all, oursNew) || strings.Contains(all, c) {
		t.Errorf("want both new tasks and no %s:\n%s", c, all)
	}
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "# Task database for ptah.") {
		t.Errorf("merge dropped the header comment:\n%s", data)
	}

	// Dangling references: reported, then removed by -write.
	recset(t, dir, a, "-f", "BlockedBy", "-a", "zzzz")
	out, err := ptah(t, dir, "fix")
	if err == nil || !strings.Contains(out, "BlockedBy zzzz: no such task") {
		t.Errorf("fix didn't report the dangling reference: err=%v\n%s", err, out)
	}
	if !strings.Contains(out, "would") || !strings.Contains(out, "  unlink "+a+" BlockedBy zzzz") {
		t.Errorf("fix didn't preview the repair:\n%s", out)
	}
	if out := mustPtah(t, dir, "fix", "-write"); !strings.Contains(out, "unlink "+a+" BlockedBy zzzz") {
		t.Errorf("fix -write didn't unlink:\n%s", out)
	}
	if out := mustPtah(t, dir, "fix"); out != "no problems\n" {
		t.Errorf("fix after repair:\n%s", out)
	}
}

func TestFixMergeConflictsAndCollisions(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	path := filepath.Join(dir, dbFile)
	recins := func(id, title string) {
		t.Helper()
		if out, err := exec.Command("recins", "-t", "Task", "-f", "Id", "-v", id, "-f", "Title", "-v", title, "-f", "Status", "-v", "ToDo", path).CombinedOutput(); err != nil {
			t.Fatalf("recins: %v\n%s", err, out)
		}
	}
	title := func(id string) string {
		out, err := exec.Command("recsel", "-t", "Task", "-e", "Id = '"+id+"'", "-P", "Title", path).CombinedOutput()
		if err != nil {
			t.Fatalf("recsel: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	must(t, git("init", "-q", "-b", "main"))
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "x")
	must(t, git("add", "."))
	must(t, git("commit", "-qm", "base"))

	// Both branches retitle x, and both create a task with ID zzzz; theirs
	// also makes a task blocked by its own zzzz.
	must(t, git("checkout", "-qb", "theirs"))
	recset(t, dir, x, "-f", "Title", "-s", "x theirs")
	recins("zzzz", "theirs zzzz")
	waiter := addTask(t, dir, "waiter")
	mustPtah(t, dir, "link", waiter, "blocked-by", "zzzz")
	must(t, git("commit", "-qam", "theirs"))

	must(t, git("checkout", "-q", "main"))
	recset(t, dir, x, "-f", "Title", "-s", "x ours")
	recins("zzzz", "ours zzzz")
	must(t, git("commit", "-qam", "ours"))

	if git("merge", "-q", "theirs") == nil {
		t.Fatal("merge succeeded as text; the test needs a line conflict")
	}
	// The zzzz rename draws an ID, which needs a readable archive.
	archive := filepath.Join(dir, archiveFile)
	if err := os.WriteFile(archive, []byte("<<<<<<< HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := ptah(t, dir, "fix", "-write"); err == nil || !strings.Contains(out, "conflict markers at "+archiveFile) {
		t.Errorf("merge renamed without checking the archive: err=%v\n%s", err, out)
	}
	must(t, os.Remove(archive))
	out, err := ptah(t, dir, "fix", "-write")
	if err == nil || !strings.Contains(out, x+" Title") {
		t.Errorf("fix -write didn't report the Title conflict: err=%v\n%s", err, out)
	}
	renamed := regexp.MustCompile(`rename zzzz → (\w{4})`).FindStringSubmatch(out)
	if renamed == nil {
		t.Fatalf("no rename reported for the zzzz collision:\n%s", out)
	}

	// Markers surround only the Title field; resolve it the way a person would.
	data, _ := os.ReadFile(path)
	block := markOurs + "Title: x ours\n" + markSplit + "Title: x theirs\n" + markTheirs
	if !strings.Contains(string(data), block) {
		t.Fatalf("want markers around Title only:\n%s", data)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), block, "Title: x ours\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Still mid-merge as far as git knows; -write must not merge again over
	// the hand resolution.
	if out := mustPtah(t, dir, "fix", "-write"); strings.Contains(out, "merged") {
		t.Errorf("fix -write merged again after resolution:\n%s", out)
	}
	if got := title(x); got != "x ours" {
		t.Errorf("hand resolution lost: %s = %q", x, got)
	}

	if got := title("zzzz"); got != "ours zzzz" {
		t.Errorf("zzzz = %q, want ours' task", got)
	}
	if got := title(renamed[1]); got != "theirs zzzz" {
		t.Errorf("%s = %q, want theirs' renamed task", renamed[1], got)
	}
	if out := mustPtah(t, dir, "show", waiter); !strings.Contains(out, "Blocked by:\n"+renamed[1]) {
		t.Errorf("theirs' reference didn't follow the rename:\n%s", out)
	}
}

// A task one side deleted and the other changed is kept, in markers, for a
// person to decide: dropping it would lose the change, keeping it silently
// would undo the delete.
func TestFixMergeDeleteVersusChange(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	path := filepath.Join(dir, dbFile)

	must(t, git("init", "-q", "-b", "main"))
	mustPtah(t, dir, "init")
	a, b := addTask(t, dir, "a"), addTask(t, dir, "b")
	must(t, git("add", "."))
	must(t, git("commit", "-qm", "base"))

	must(t, git("checkout", "-qb", "theirs"))
	mustPtah(t, dir, "rm", a)
	mustPtah(t, dir, "set", b, "b theirs")
	must(t, git("commit", "-qam", "theirs"))

	must(t, git("checkout", "-q", "main"))
	mustPtah(t, dir, "set", a, "a ours")
	mustPtah(t, dir, "rm", b)
	must(t, git("commit", "-qam", "ours"))

	if git("merge", "-q", "theirs") == nil {
		t.Fatal("merge succeeded as text; the test needs a line conflict")
	}
	out, err := ptah(t, dir, "fix", "-write")
	if err == nil || !strings.Contains(out, a+" (changed here, deleted on theirs)") || !strings.Contains(out, b+" (deleted here, changed on theirs)") {
		t.Fatalf("fix -write didn't report both delete/change conflicts: err=%v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	oursKept := regexp.MustCompile(regexp.QuoteMeta(markOurs) + `(?:[^\n]+\n)*Title: a ours\n(?:[^\n]+\n)*` + regexp.QuoteMeta(markSplit+markTheirs))
	theirsKept := regexp.MustCompile(regexp.QuoteMeta(markOurs+markSplit) + `(?:[^\n]+\n)*Title: b theirs\n(?:[^\n]+\n)*` + regexp.QuoteMeta(markTheirs))
	if !oursKept.Match(data) || !theirsKept.Match(data) {
		t.Errorf("want each changed side in markers against an empty one:\n%s", data)
	}
}

// Both sides changing the schema differently is left for a person, with
// both descriptors kept; the tasks still merge.
func TestFixMergeSchemaConflict(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	path := filepath.Join(dir, dbFile)
	priorities := func(list string) {
		t.Helper()
		data, err := os.ReadFile(path)
		must(t, err)
		must(t, os.WriteFile(path, []byte(strings.Replace(string(data), "Priority enum P0 P1 P2 P3 P4", "Priority enum "+list, 1)), 0o644))
	}

	must(t, git("init", "-q", "-b", "main"))
	mustPtah(t, dir, "init")
	must(t, git("add", "."))
	must(t, git("commit", "-qm", "base"))

	must(t, git("checkout", "-qb", "theirs"))
	priorities("High Low")
	theirsTask := addTask(t, dir, "theirs task")
	must(t, git("commit", "-qam", "theirs"))

	must(t, git("checkout", "-q", "main"))
	priorities("Urgent Later")
	oursTask := addTask(t, dir, "ours task")
	must(t, git("commit", "-qam", "ours"))

	if git("merge", "-q", "theirs") == nil {
		t.Fatal("merge succeeded as text; the test needs a line conflict")
	}
	out, err := ptah(t, dir, "fix", "-write")
	if err == nil || !strings.Contains(out, "schema (the %rec descriptor)") {
		t.Fatalf("fix -write didn't report the schema conflict: err=%v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	text := string(data)
	for _, w := range []string{markOurs, "Priority enum Urgent Later", markSplit, "Priority enum High Low", markTheirs, "Id: " + oursTask, "Id: " + theirsTask} {
		if !strings.Contains(text, w) {
			t.Errorf("merged file lacks %q:\n%s", w, text)
		}
	}
	if strings.Index(text, "Priority enum Urgent Later") > strings.Index(text, "Priority enum High Low") {
		t.Errorf("ours' descriptor should come first:\n%s", text)
	}
}

func TestFixDuplicateIDs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dbFile)
	mustPtah(t, dir, "init")
	mustPtah(t, dir, "add", "a")
	mustPtah(t, dir, "add", "b")
	base, _ := os.ReadFile(path)
	rec := func(id, title string) string {
		return "\nId: " + id + "\nTitle: " + title + "\nStatus: ToDo\nCreated: Sat, 05 Dec 2026 00:00:00 +0000\n"
	}
	write := func(extra string) {
		t.Helper()
		if err := os.WriteFile(path, append(slices.Clone(base), extra...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []string {
		var got []string
		for line := range strings.Lines(mustPtah(t, dir, "ls", "-a")) {
			got = append(got, strings.Fields(line)[0])
		}
		return got
	}

	// Identical copies collapse; distinct unreferenced copies get a fresh ID
	// and keep their content.
	write(rec("yyyy", "same") + rec("yyyy", "same") + rec("zzzz", "first") + rec("zzzz", "second"))
	if _, err := ptah(t, dir, "ls"); err == nil {
		t.Fatal("ls accepted duplicate IDs")
	}
	if out, err := ptah(t, dir, "fix"); err == nil || !strings.Contains(out, "  remove identical copy of yyyy") {
		t.Errorf("fix didn't preview the dedupe: err=%v\n%s", err, out)
	}
	out := mustPtah(t, dir, "fix", "-write")
	if !strings.Contains(out, "remove identical copy of yyyy") || !strings.Contains(out, "rename duplicate zzzz → ") {
		t.Errorf("fix -write output:\n%s", out)
	}
	got := ids()
	if len(got) != 5 {
		t.Errorf("want a, b, yyyy, zzzz and one renamed task, got %v", got)
	}
	all := mustPtah(t, dir, "ls", "-a")
	for _, want := range []string{"same", "first", "second"} {
		if !strings.Contains(all, want) {
			t.Errorf("lost task %q:\n%s", want, all)
		}
	}

	// A referenced duplicate is ambiguous: reported, file untouched.
	write(rec("zzzz", "first") + rec("zzzz", "second") +
		strings.Replace(rec("wwww", "waiter"), "Status: ToDo\n", "Status: ToDo\nBlockedBy: zzzz\n", 1))
	before, _ := os.ReadFile(path)
	out, err := ptah(t, dir, "fix", "-write")
	if err == nil || !strings.Contains(out, "duplicate ID zzzz is referenced by wwww") {
		t.Errorf("referenced duplicate: err=%v\n%s", err, out)
	}
	if after, _ := os.ReadFile(path); !slices.Equal(before, after) {
		t.Error("fix -write changed the file despite an ambiguous duplicate")
	}
}

// Every new ID is checked against the archive. A random draw can't be steered
// onto an archived ID, so a conflicted archive stands in: each path that
// draws must refuse it rather than skip the check.
func TestNewIDsCheckTheArchive(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	base, _ := os.ReadFile(filepath.Join(dir, dbFile))
	conflicted := func() {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, archiveFile), []byte("<<<<<<< HEAD\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(args ...string) {
		t.Helper()
		if out, err := ptah(t, dir, args...); err == nil || !strings.Contains(out, "conflict markers at "+archiveFile) {
			t.Errorf("ptah %v drew an ID without the archive: err=%v\n%s", args, err, out)
		}
	}

	conflicted()
	refused("add", "x")

	dup := "\nId: zzzz\nTitle: first\nStatus: ToDo\n\nId: zzzz\nTitle: second\nStatus: ToDo\n"
	if err := os.WriteFile(filepath.Join(dir, dbFile), append(base, dup...), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("fix", "-write")
}

func TestClosedDate(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "x")
	closed := func() string {
		out, err := exec.Command("recsel", "-t", "Task", "-e", "Id = '"+x+"'", "-P", "Closed", filepath.Join(dir, dbFile)).CombinedOutput()
		if err != nil {
			t.Fatalf("recsel: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}

	mustPtah(t, dir, "mv", x, "Done")
	stamped := closed()
	if _, err := time.Parse(time.RFC1123Z, stamped); err != nil {
		t.Fatalf("closing didn't stamp a date: %q", stamped)
	}
	mustPtah(t, dir, "mv", x, "WontDo")
	if got := closed(); got != stamped {
		t.Errorf("closed → closed changed the date: %q → %q", stamped, got)
	}
	mustPtah(t, dir, "mv", x, "ToDo")
	if got := closed(); got != "" {
		t.Errorf("reopening kept Closed: %q", got)
	}

	// edit can close and backdate in one go.
	backdated := "Mon, 01 Jan 2024 09:00:00 +0000"
	script := `sed -i 's/^Status: .*/Status: Done/' "$1"; echo 'Closed: ` + backdated + `' >> "$1"`
	if out, err := ptahWithEditor(t, dir, script, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	if got := closed(); got != backdated {
		t.Errorf("edit's Closed date = %q, want %q", got, backdated)
	}
}

func TestBoard(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	todo := addTask(t, dir, "-t", "Bug", "-l", "ui", "fix login")
	doing := addTask(t, dir, "-t", "Task", "wire up auth")
	blocked := addTask(t, dir, "-t", "Story", "rate limiting for the public api and the admin console")
	mustPtah(t, dir, "link", blocked, "blocked-by", doing)
	mustPtah(t, dir, "mv", doing, "InProgress")
	// Six closed tasks, closed on days 1–6; the last is WontDo.
	var closed []string
	for day := 1; day <= 6; day++ {
		id := addTask(t, dir, fmt.Sprintf("closed %d", day))
		status := "Done"
		if day == 6 {
			status = "WontDo"
		}
		recset(t, dir, id, "-f", "Status", "-s", status)
		recset(t, dir, id, "-f", "Closed", "-a", fmt.Sprintf("Mon, %02d Jan 2024 09:00:00 +0000", day))
		closed = append(closed, id)
	}

	const width, colWide = 78, 26 // three columns: ToDo, InProgress, Closed
	board := mustPtah(t, dir, "board", "-w", fmt.Sprint(width))
	column := func(id string) int {
		for line := range strings.Lines(board) {
			if before, _, ok := strings.Cut(line, id); ok {
				return runes(before) / colWide
			}
		}
		return -1
	}
	for line := range strings.Lines(board) {
		if n := runes(strings.TrimSuffix(line, "\n")); n != width {
			t.Fatalf("line is %d wide, want %d: %q", n, width, line)
		}
	}
	for id, want := range map[string]int{todo: 0, blocked: 0, doing: 1, closed[5]: 2, closed[1]: 2, closed[0]: -1} {
		if got := column(id); got != want {
			t.Errorf("%s in column %d, want %d\n%s", id, got, want, board)
		}
	}
	for _, want := range []string{"Closed (6)", "…1 more", "! " + blocked, closed[5] + " · WontDo", "closed 6 Jan 2024"} {
		if !strings.Contains(board, want) {
			t.Errorf("board missing %q:\n%s", want, board)
		}
	}
	// Most recently closed first.
	if strings.Index(board, closed[5]) > strings.Index(board, closed[1]) {
		t.Errorf("closed column not newest first:\n%s", board)
	}

	if all := mustPtah(t, dir, "board", "-w", "78", "-a"); !strings.Contains(all, closed[0]) || strings.Contains(all, "more") {
		t.Errorf("board -a hid closed tasks:\n%s", all)
	}
	if bugs := mustPtah(t, dir, "board", "-w", "78", "-t", "Bug"); !strings.Contains(bugs, todo) || strings.Contains(bugs, doing) {
		t.Errorf("board -t Bug:\n%s", bugs)
	}
	// -q shares ls's filter: a board narrowed to a title match.
	if hits := mustPtah(t, dir, "board", "-w", "78", "-q", "login"); !strings.Contains(hits, todo) || strings.Contains(hits, doing) {
		t.Errorf("board -q login:\n%s", hits)
	}
}

func TestFixClearsClosedOnOpenTasks(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "reopened by a merge")
	recset(t, dir, x, "-f", "Closed", "-a", "Mon, 01 Jan 2024 09:00:00 +0000")

	out, err := ptah(t, dir, "fix")
	if err == nil || !strings.Contains(out, x+": ToDo, but has a Closed date") || !strings.Contains(out, "  clear Closed on "+x) {
		t.Errorf("fix: err=%v\n%s", err, out)
	}
	mustPtah(t, dir, "fix", "-write")
	mustPtah(t, dir, "fix")
	if out := mustPtah(t, dir, "show", x); strings.Contains(out, "Closed:") {
		t.Errorf("Closed survived fix -write:\n%s", out)
	}
}

func TestAddFlags(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	epic := addTask(t, dir, "-t", "Epic", "launch")
	story := addTask(t, dir, "fix", "login", "-t", "Story", "-l", "ui", "-p", epic, "-d", "first\nsecond")
	out := mustPtah(t, dir, "show", story)
	for _, want := range []string{"fix login\n", "Type:     Story", "Labels:   ui", epic + "  ToDo  Epic  launch", "first\nsecond"} {
		if !strings.Contains(out, want) {
			t.Errorf("show missing %q:\n%s", want, out)
		}
	}
	if out, err := ptah(t, dir, "add", "-t", "Epic", "-p", story, "upside down"); err == nil || !strings.Contains(out, "can't be a child of") {
		t.Errorf("add with a parent on a lower level: err=%v\n%s", err, out)
	}
	if out, err := ptah(t, dir, "add", "-p", "zzzz", "orphan"); err == nil {
		t.Errorf("add with a missing parent succeeded:\n%s", out)
	}
	dash := addTask(t, dir, "--", "-5", "degrees")
	if out := mustPtah(t, dir, "show", dash); !strings.HasPrefix(out, dash+"  -5 degrees\n") {
		t.Errorf("title after --:\n%s", out)
	}
}

func TestEnumComments(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	path := filepath.Join(dir, dbFile)
	data, err := os.ReadFile(path)
	must(t, err)
	commented := strings.Replace(string(data), "enum ToDo InProgress", "enum ToDo (not started) InProgress (being\n+ worked on)", 1)
	if commented == string(data) {
		t.Fatal("template's Status line changed; update this test")
	}
	must(t, os.WriteFile(path, []byte(commented), 0o644))

	x := addTask(t, dir, "x")
	mustPtah(t, dir, "mv", x, "InProgress")
	if out, err := ptah(t, dir, "mv", x, "started)"); err == nil {
		t.Errorf("a word from an enum comment became a status:\n%s", out)
	}
	if board := mustPtah(t, dir, "board", "-w", "78"); strings.Contains(board, "(not") {
		t.Errorf("comment became a column:\n%s", board)
	}
}

func TestConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	const n = 20
	errs := make(chan error, n)
	for i := range n {
		go func() {
			_, err := ptah(t, dir, "add", fmt.Sprintf("task %d", i))
			errs <- err
		}()
	}
	for range n {
		must(t, <-errs)
	}
	if got := len(listIDs(t, dir, "ls")); got != n {
		t.Errorf("%d of %d concurrent adds survived", got, n)
	}
}

func TestEditConflict(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "original")
	seen := filepath.Join(dir, "second-round.rec")
	// Round one changes the task behind the editor's back, then edits the
	// title; round two keeps a copy of what it was shown and saves.
	script := fmt.Sprintf(`if grep -q 'changed while you were editing' "$1"; then
	cp "$1" %q
	sed -i 's/^Title: .*/Title: reconciled/' "$1"
else
	%q mv %s InProgress
	sed -i 's/^Title: .*/Title: mine/' "$1"
fi`, seen, ptahBin, x)
	if out, err := ptahWithEditor(t, dir, script, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	shown, err := os.ReadFile(seen)
	must(t, err)
	if !strings.Contains(string(shown), "Title: mine") || !strings.Contains(string(shown), "# Status: InProgress") {
		t.Errorf("second round didn't show both versions:\n%s", shown)
	}
	if out := mustPtah(t, dir, "show", x); !strings.HasPrefix(out, x+"  reconciled\n") {
		t.Errorf("after reconciling:\n%s", out)
	}
}

// Writes change only the lines that changed: no field moves, so diffs of
// tasks.rec stay reviewable.
func TestWritesTouchOnlyChangedLines(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	path := filepath.Join(dir, dbFile)
	read := func() string {
		data, err := os.ReadFile(path)
		must(t, err)
		return string(data)
	}
	x := addTask(t, dir, "-l", "ui", "-l", "db", "-d", "one\ntwo", "first")

	before := read()
	mustPtah(t, dir, "mv", x, "InProgress")
	if want := strings.Replace(before, "Status: ToDo", "Status: InProgress", 1); read() != want {
		t.Errorf("mv changed more than Status:\n%s", read())
	}

	before = read()
	if out, err := ptahWithEditor(t, dir, `sed -i -e 's/^Title: first/Title: renamed/' -e '/^Label: ui/d' "$1"`, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	want := strings.Replace(strings.Replace(before, "Title: first", "Title: renamed", 1), "Label: ui\n", "", 1)
	if read() != want {
		t.Errorf("edit changed more than it was asked to:\n%s", read())
	}
}

// A value's second line without "+ " would otherwise become a field named
// after the line, and the text would leave the value without a word.
func TestEditRejectsBareLine(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "task")
	script := `if grep -q '^# Not saved: not a field: "second"' "$1"; then
	sed -i -e '/^#/d' -e 's/^second$/+ second/' "$1"
else
	printf 'Description: first\nsecond\n' >> "$1"
fi`
	if out, err := ptahWithEditor(t, dir, script, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	if out := mustPtah(t, dir, "show", x); !strings.HasSuffix(out, "\nfirst\nsecond\n") {
		t.Errorf("description lost its second line:\n%s", out)
	}
}

// edit's errors name the accepted values, like set's, rather than recfix's.
// The editor opens with a guide built from the schema, like git's commit
// template, and a field added below the guide still belongs to the record.
func TestEditGuide(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "task")
	seen := filepath.Join(dir, "seen.txt")
	script := `cp "$1" ` + seen + `; echo 'Label: ui' >> "$1"`
	if out, err := ptahWithEditor(t, dir, script, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	b, err := os.ReadFile(seen)
	must(t, err)
	for _, want := range []string{
		"Status: ToDo\n#\n# Editing task " + x,
		"an empty\n# file cancels the edit",
		`"+ "`,
		"#   Id           must stay " + x + "\n",
		"#   Status       ToDo InProgress Done WontDo; required, once\n",
		"#   Priority     P0 P1 P2 P3 P4, most urgent first; once\n",
		"#   Label        matching /^[a-z0-9-]+$/\n",
		"#   Note         any text\n",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("editor text lacks %q:\n%s", want, b)
		}
	}
	if out := mustPtah(t, dir, "show", x); !strings.Contains(out, "ui") {
		t.Errorf("label added below the guide wasn't saved:\n%s", out)
	}
}

func TestEditRejectsUnknownEnumValue(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "task")
	script := `if grep -q '^# Not saved: unknown priority "P9" (one of: P0 P1 P2 P3 P4)' "$1"; then
	sed -i -e '/^#/d' -e 's/^Priority: P9$/Priority: P1/' "$1"
elif grep -q '^# Not saved' "$1"; then
	: > "$1"
else
	echo 'Priority: P9' >> "$1"
fi`
	if out, err := ptahWithEditor(t, dir, script, "edit", x); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	if out := mustPtah(t, dir, "show", x); !strings.Contains(out, "Priority:  P1") {
		t.Errorf("priority not saved after the fix:\n%s", out)
	}
}

func TestFixMergeSplitUniqueAndRecreatedConflict(t *testing.T) {
	dir := t.TempDir()
	git := gitRepo(t, dir)
	path := filepath.Join(dir, dbFile)

	must(t, git("init", "-q", "-b", "main"))
	mustPtah(t, dir, "init")
	data, err := os.ReadFile(path)
	must(t, err)
	split := strings.Replace(string(data), "%unique: Title Status ", "%unique: Title\n%unique: Status ", 1)
	must(t, os.WriteFile(path, []byte(split), 0o644))
	x := addTask(t, dir, "x")
	must(t, git("add", "."))
	must(t, git("commit", "-qm", "base"))

	must(t, git("checkout", "-qb", "theirs"))
	mustPtah(t, dir, "mv", x, "WontDo")
	must(t, git("commit", "-qam", "theirs"))
	must(t, git("checkout", "-q", "main"))
	mustPtah(t, dir, "mv", x, "InProgress")
	must(t, git("commit", "-qam", "ours"))
	if git("merge", "-q", "theirs") == nil {
		t.Fatal("merge succeeded as text; the test needs a line conflict")
	}

	// Status is single-valued through the second %unique line: a conflict,
	// not both values.
	for range 2 {
		out, err := ptah(t, dir, "fix", "-write")
		if err == nil || !strings.Contains(out, x+" Status") {
			t.Fatalf("want a Status conflict on %s: err=%v\n%s", x, err, out)
		}
		// git's own markers here say "ours" too; fix must still merge them.
		must(t, git("checkout", "--conflict=merge", dbFile))
	}
}

// set is edit without an editor, so scripts and agents can change a task.
func TestSetAndRec(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "-t", "Bug", "-l", "ui", "-d", "old", "old title")

	mustPtah(t, dir, "set", x, "-L", "ui", "-l", "api", "-t", "Task", "-d", "", "new", "title")
	rec := mustPtah(t, dir, "show", x, "-rec")
	for _, want := range []string{"Title: new title\n", "Type: Task\n", "Label: api\n"} {
		if !strings.Contains(rec, want) {
			t.Errorf("show -rec missing %q:\n%s", want, rec)
		}
	}
	if strings.Contains(rec, "Label: ui") || strings.Contains(rec, "Description") {
		t.Errorf("set kept a removed field:\n%s", rec)
	}
	if out, err := ptah(t, dir, "set", x, "-L", "nope"); err == nil {
		t.Errorf("removing a missing label succeeded:\n%s", out)
	}
	if got := mustPtah(t, dir, "next", "-rec"); got != rec {
		t.Errorf("next -rec = %q, want %q", got, rec)
	}

	// -L alone, with no other change to copy the task first.
	mustPtah(t, dir, "set", x, "-L", "api")
	if rec := mustPtah(t, dir, "show", x, "-rec"); strings.Contains(rec, "Label") {
		t.Errorf("set -L kept the label:\n%s", rec)
	}
}

// TestUserFields covers fields a project adds to the schema: ptah sets them
// with -f and leaves their checks to recutils, except naming enum values.
func TestUserFields(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	path := filepath.Join(dir, dbFile)
	data, err := os.ReadFile(path)
	must(t, err)
	extended := strings.Replace(string(data), "%auto: Created\n",
		"%auto: Created\n%type: Estimate int\n%type: Area enum frontend backend\n%type: Owner line\n", 1)
	if extended == string(data) {
		t.Fatal("template's %auto line changed; update this test")
	}
	must(t, os.WriteFile(path, []byte(extended), 0o644))

	x := addTask(t, dir, "-f", "Area=backend", "-f", "Estimate=3", "-f", "Owner=", "x")
	rec := mustPtah(t, dir, "show", x, "-rec")
	for _, want := range []string{"Area: backend\n", "Estimate: 3\n"} {
		if !strings.Contains(rec, want) {
			t.Errorf("show -rec missing %q:\n%s", want, rec)
		}
	}
	if strings.Contains(rec, "Owner") {
		t.Errorf("add wrote an empty -f field:\n%s", rec)
	}

	mustPtah(t, dir, "set", x, "-f", "Estimate=", "-f", "Owner=sam")
	rec = mustPtah(t, dir, "show", x, "-rec")
	if strings.Contains(rec, "Estimate") || !strings.Contains(rec, "Owner: sam\n") {
		t.Errorf("set -f didn't clear Estimate and set Owner:\n%s", rec)
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-f", "Area=fronted"}, `unknown area "fronted" (one of: frontend backend)`},
		{[]string{"-f", "Estimate=lots"}, "Estimate is int"},
		{[]string{"-f", "Estmate=3"}, "fields -f can set: Estimate Area Owner"},
		{[]string{"-f", "Status=Done"}, "use ptah mv"},
		{[]string{"-f", "Owner"}, "want Name=value"},
		{[]string{"-f", "Owner=a", "-f", "Owner=b"}, "given twice"},
	} {
		out, err := ptah(t, dir, append([]string{"set", x}, c.args...)...)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("set %v: err=%v, want %q in:\n%s", c.args, err, c.want, out)
		}
	}
	if after := mustPtah(t, dir, "show", x, "-rec"); after != rec {
		t.Errorf("a refused set changed the task:\n%s", after)
	}
}

// ls and board filter by a field the project adds (-f Name=value), and by
// Created/Closed date bounds. Repeating one name is any-of; different names
// all must match; a value or field that could only match nothing is refused.
func TestFilterFieldsAndDates(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	path := filepath.Join(dir, dbFile)
	data, err := os.ReadFile(path)
	must(t, err)
	extended := strings.Replace(string(data), "%auto: Created\n",
		"%auto: Created\n%type: Area enum frontend backend\n%type: Owner line\n", 1)
	if extended == string(data) {
		t.Fatal("template's %auto line changed; update this test")
	}
	must(t, os.WriteFile(path, []byte(extended), 0o644))

	be := addTask(t, dir, "-f", "Area=backend", "-f", "Owner=sam", "be")
	fe := addTask(t, dir, "-f", "Area=frontend", "-f", "Owner=amy", "fe")
	both := addTask(t, dir, "-f", "Area=backend", "-f", "Owner=amy", "both")
	plain := addTask(t, dir, "plain")

	ids := func(args ...string) []string {
		got := listIDs(t, dir, append([]string{"ls"}, args...)...)
		slices.Sort(got)
		return got
	}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"-f", "Area=backend"}, []string{be, both}},
		{[]string{"-f", "Area=backend", "-f", "Area=frontend"}, []string{be, fe, both}}, // same name: any-of
		{[]string{"-f", "Owner=amy", "-f", "Area=backend"}, []string{both}},             // different names: all
		{[]string{"-f", "Owner=nope"}, nil},
		{[]string{"-f", "Area=backend", "-f", "Area=frontend", "-f", "Owner=amy"}, []string{fe, both}}, // (backend|frontend) & amy
	} {
		slices.Sort(c.want)
		if got := ids(c.args...); !slices.Equal(got, c.want) {
			t.Errorf("ls %v = %v, want %v", c.args, got, c.want)
		}
	}
	// plain has no Area, so any -f Area excludes it.
	if got := ids("-f", "Area=backend", "-f", "Area=frontend"); slices.Contains(got, plain) {
		t.Errorf("-f Area matched the task with no Area (%s): %v", plain, got)
	}
	// board shares the same filter: only the frontend task's card remains.
	if out := mustPtah(t, dir, "board", "-w", "60", "-f", "Area=frontend"); !strings.Contains(out, "fe") || strings.Contains(out, "both") || strings.Contains(out, "plain") {
		t.Errorf("board -f Area=frontend should show only fe:\n%s", out)
	}

	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"-f", "Area=fronted"}, `unknown Area "fronted" (one of: frontend backend)`},
		{[]string{"-f", "Status=Done"}, "use -s"},
		{[]string{"-f", "Owner"}, "want Name=value"},
		{[]string{"-f", "Arra=backend"}, "not a field you can filter"},
	} {
		if out, err := ptah(t, dir, append([]string{"ls"}, c.args...)...); err == nil || !strings.Contains(out, c.want) {
			t.Errorf("ls %v: err=%v, want %q in:\n%s", c.args, err, c.want, out)
		}
	}

	// Date bounds. Everything was created today; close one so it has a Closed.
	today := time.Now().Format(time.DateOnly)
	mustPtah(t, dir, "close", be)
	if got := ids("-a", "-closed", today+".."+today); !slices.Equal(got, []string{be}) {
		t.Errorf("-closed today = %v, want just the closed task", got)
	}
	if got := ids("-a", "-closed", "2000-01-01..2000-12-31"); len(got) != 0 {
		t.Errorf("-closed 2000 listed %v, want none", got)
	}
	if got := ids("-created", ".."+today); len(got) != 3 { // plain, fe, both still open
		t.Errorf("-created up to today = %v, want the 3 open tasks", got)
	}
	if out, err := ptah(t, dir, "ls", "-created", "nonsense"); err == nil || !strings.Contains(out, "want YYYY-MM-DD") {
		t.Errorf("bad -created bound: err=%v:\n%s", err, out)
	}
}

func TestNotes(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "x")
	mustPtah(t, dir, "note", x, "found", "the cause")
	mustPtah(t, dir, "note", x, "second: with a colon")
	out := mustPtah(t, dir, "show", x)
	if !regexp.MustCompile(`Notes:\n\d{4}-\d\d-\d\d \d\d:\d\d found the cause\n.* second: with a colon\n$`).MatchString(out) {
		t.Errorf("notes missing or out of order:\n%s", out)
	}
}

func TestStartClose(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	blocker := addTask(t, dir, "blocker")
	x := addTask(t, dir, "-b", blocker, "x")

	if out := mustPtah(t, dir, "start", x); !strings.Contains(out, "still blocked by "+blocker) {
		t.Errorf("start on blocked work: want mv's warning, got:\n%s", out)
	}
	mustPtah(t, dir, "close", x, "shipped", "in v2")
	out := mustPtah(t, dir, "show", x)
	for _, want := range []string{"Status:   Done", "Closed: ", " shipped in v2\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("after close, show lacks %q:\n%s", want, out)
		}
	}
	mustPtah(t, dir, "close", blocker)
	if out := mustPtah(t, dir, "show", blocker); strings.Contains(out, "Notes:") {
		t.Errorf("close without a note added one:\n%s", out)
	}

	// A schema whose only open status is the first has nothing to start.
	db := filepath.Join(dir, dbFile)
	b, err := os.ReadFile(db)
	must(t, err)
	must(t, os.WriteFile(db, []byte(strings.Replace(string(b), "ToDo InProgress Done", "ToDo Done", 1)), 0o644))
	y := addTask(t, dir, "y")
	if out, err := ptah(t, dir, "start", y); err == nil || !strings.Contains(out, "ptah close <id>") {
		t.Errorf("start with no in-progress status: want refusal naming close, got %v:\n%s", err, out)
	}
	if out := mustPtah(t, dir, "prime"); strings.Contains(out, "ptah start") {
		t.Errorf("prime suggests ptah start on a schema without an in-progress status:\n%s", out)
	}
}

func TestRtDirectivesNameTheMigration(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	db := filepath.Join(dir, dbFile)
	b, err := os.ReadFile(db)
	must(t, err)
	must(t, os.WriteFile(db, []byte(strings.ReplaceAll(string(b), "%ptah_", "%rt_")), 0o644))
	if out, err := ptah(t, dir, "ls"); err == nil || !strings.Contains(out, "sed -i 's/%rt_/%ptah_/' tasks.rec") {
		t.Errorf("a tasks.rec with rt's directives: want the sed that migrates it, got %v:\n%s", err, out)
	}
}

// A hand-edited schema that ptah can't work with is refused on every
// command, with an error naming the directive and the bad value.
func TestSchemaErrors(t *testing.T) {
	for _, c := range []struct{ old, new, want string }{
		{"%ptah_closed: Done", "%ptah_closed: Finished", `%ptah_closed: "Finished" is not a Status value`},
		{"%ptah_closed: Done", "%ptah_closed: ToDo", `"ToDo" is the default for new tasks, so it must be open`},
		{"%ptah_level: Subtask", "%ptah_level: Subtask Chore", `%ptah_level: "Chore" is not a Type value`},
		{"%ptah_level: Subtask", "%ptah_level: Subtask Bug", `%ptah_level: "Bug" is on more than one level`},
		{"%type: Status enum ToDo InProgress Done WontDo", "%type: Status line", "Status must be an enum"},
		{"%type: Status enum ToDo InProgress Done WontDo\n", "", "missing %type: Status enum"},
		{"%type: Priority enum P0 P1 P2 P3 P4", "%type: Priority int", "Priority must be an enum or a range, e.g."},
		{"%type: Priority enum P0 P1 P2 P3 P4", "%type: Priority range MIN 100", "ptah needs whole-number bounds, like range 1 100"},
		{"%type: Priority enum P0 P1 P2 P3 P4", "%type: Priority range 1 100\n%ptah_urgent: 50", `%ptah_urgent: "50" must be one end of the Priority range: 1 or 100`},
		{"%type: Priority enum P0 P1 P2 P3 P4", "%type: Priority enum P0 P1 P2 P3 P4\n%ptah_urgent: P0", "%ptah_urgent: only for a range Priority"},
	} {
		dir := t.TempDir()
		mustPtah(t, dir, "init")
		db := filepath.Join(dir, dbFile)
		text := fileText(t, db)
		if !strings.Contains(text, c.old) {
			t.Fatalf("template lacks %q", c.old)
		}
		must(t, os.WriteFile(db, []byte(strings.Replace(text, c.old, c.new, 1)), 0o644))
		if out, err := ptah(t, dir, "ls"); err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%q → %q: want %q, got err=%v\n%s", c.old, c.new, c.want, err, out)
		}
	}
}

func TestPriority(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	plain := addTask(t, dir, "plain")
	low := addTask(t, dir, "-P", "P3", "low")
	urgent := addTask(t, dir, "-P", "P0", "urgent")
	started := addTask(t, dir, "started")
	mustPtah(t, dir, "mv", started, "InProgress")

	// Started work first whatever its priority, then most urgent, unset last.
	if got, want := listIDs(t, dir, "next"), []string{started, urgent, low, plain}; !slices.Equal(got, want) {
		t.Errorf("next = %v, want %v", got, want)
	}
	if got := listIDs(t, dir, "ls", "-P", "P3"); !slices.Equal(got, []string{low}) {
		t.Errorf("ls -P P3 = %v, want [%s]", got, low)
	}
	mustPtah(t, dir, "set", urgent, "-P", "")
	if got, want := listIDs(t, dir, "ls", "-s", "ToDo"), []string{low, plain, urgent}; !slices.Equal(got, want) {
		t.Errorf("after clearing: ls = %v, want %v", got, want)
	}
	if out, err := ptah(t, dir, "add", "-P", "P9", "bad"); err == nil {
		t.Errorf("unknown priority accepted:\n%s", out)
	}
}

// A range Priority ranks by number, with the urgent end the project
// declares, and everything that explains -P says which end that is.
func TestPriorityRange(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	db := filepath.Join(dir, dbFile)
	schema := func(urgent string) {
		t.Helper()
		text := regexp.MustCompile(`%type: Priority .*\n(%ptah_urgent: .*\n)?`).ReplaceAllString(fileText(t, db), "%type: Priority range 1 100\n"+urgent)
		must(t, os.WriteFile(db, []byte(text), 0o644))
	}

	schema("%ptah_urgent: 100\n")
	low, high := addTask(t, dir, "-P", "20", "low"), addTask(t, dir, "-P", "90", "high")
	plain := addTask(t, dir, "plain")
	if got, want := listIDs(t, dir, "next"), []string{high, low, plain}; !slices.Equal(got, want) {
		t.Errorf("100 most urgent: next = %v, want %v", got, want)
	}
	for _, p := range []string{"0", "101", "high"} {
		if out, err := ptah(t, dir, "add", "-P", p, "x"); err == nil || !strings.Contains(out, "(1-100, 100 most urgent)") {
			t.Errorf("add -P %s: err=%v\n%s", p, err, out)
		}
	}
	if out := mustPtah(t, dir, "add", "-h"); !strings.Contains(out, "priority (1-100, 100 most urgent)") {
		t.Errorf("add -h:\n%s", out)
	}
	if out := mustPtah(t, dir, "prime"); !strings.Contains(out, "ptah add -P 1-100 ") || !strings.Contains(out, "Set priority (100 is most urgent)") {
		t.Errorf("prime doesn't explain the range:\n%s", out)
	}
	seen := filepath.Join(dir, "seen.txt")
	if out, err := ptahWithEditor(t, dir, `cp "$1" `+seen, "edit", low); err != nil {
		t.Fatalf("edit: %v\n%s", err, out)
	}
	if guide := fileText(t, seen); !strings.Contains(guide, "#   Priority     1-100, 100 most urgent; once\n") {
		t.Errorf("edit guide doesn't explain the range:\n%s", guide)
	}

	// Without the directive the low end is most urgent, as P0 is.
	schema("")
	if got, want := listIDs(t, dir, "next"), []string{low, high, plain}; !slices.Equal(got, want) {
		t.Errorf("1 most urgent: next = %v, want %v", got, want)
	}
}

func TestArchive(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	archive := filepath.Join(dir, archiveFile)
	epic := addTask(t, dir, "-t", "Epic", "epic")
	child := addTask(t, dir, "-t", "Story", "-p", epic, "child")
	blocker := addTask(t, dir, "blocker")
	waiting := addTask(t, dir, "waiting")
	recent := addTask(t, dir, "recent")
	mustPtah(t, dir, "link", waiting, "blocked-by", blocker)
	for _, id := range []string{epic, blocker, recent} {
		mustPtah(t, dir, "mv", id, "Done")
	}
	for _, id := range []string{epic, blocker} {
		recset(t, dir, id, "-f", "Closed", "-s", "Mon, 01 Jan 2024 09:00:00 +0000")
	}

	// recent closed after the cutoff; epic still has an open child.
	out := mustPtah(t, dir, "archive", "-before", "2025-01-01")
	if !strings.Contains(out, "unlink "+waiting+" BlockedBy "+blocker) || !strings.Contains(out, "archived 1 task(s)") {
		t.Errorf("archive -before:\n%s", out)
	}
	left := listIDs(t, dir, "ls", "-a")
	slices.Sort(left)
	want := []string{epic, child, waiting, recent}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left in tasks.rec: %v, want %v", left, want)
	}
	recsel := func(args ...string) string {
		out, err := exec.Command("recsel", append(args, archive)...).CombinedOutput()
		if err != nil {
			t.Fatalf("recsel on the archive: %v\n%s", err, out)
		}
		return string(out)
	}
	if got := recsel("-t", "Task", "-P", "Id"); got != blocker+"\n" {
		t.Errorf("archive holds %q, want %s", got, blocker)
	}

	// Once the child closes, the epic can go too. A copy left by an earlier
	// failed run is skipped, not duplicated.
	mustPtah(t, dir, "mv", child, "WontDo")
	data, err := os.ReadFile(filepath.Join(dir, dbFile))
	must(t, err)
	epicRec := regexp.MustCompile(`(?m)^Created: .*\nId: ` + epic + `\n(?:[^\n]+\n)*`).Find(data)
	f, err := os.OpenFile(archive, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	_, err = f.Write(append([]byte("\n"), epicRec...))
	must(t, err)
	must(t, f.Close())
	mustPtah(t, dir, "archive")
	if got := listIDs(t, dir, "ls", "-a"); !slices.Equal(got, []string{waiting}) {
		t.Errorf("after archiving all: %v", got)
	}
	if got := recsel("-t", "Task", "-c"); got != "4\n" {
		t.Errorf("archive holds %q tasks, want 4", got)
	}
}

// After a task is archived, show finds it in tasks-archive.rec: marked
// archived, read-only, and its relations still resolve even when the related
// task is archived too. A never-existing id is still "no task".
func TestShowArchived(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	epic := addTask(t, dir, "-t", "Epic", "old epic")
	story := addTask(t, dir, "-t", "Story", "-p", epic, "shipped thing")
	mustPtah(t, dir, "close", story, "done in v1")
	mustPtah(t, dir, "mv", epic, "Done")
	mustPtah(t, dir, "archive", story, epic) // by id; epic goes with it

	out := mustPtah(t, dir, "show", story)
	if !strings.Contains(out, "shipped thing (archived)") {
		t.Errorf("show of an archived task lacks the marker:\n%s", out)
	}
	// The Parent epic is archived too, yet still resolves (not "no such task").
	if !strings.Contains(out, "Parent:") || !strings.Contains(out, epic+"  Done") || strings.Contains(out, "(no such task)") {
		t.Errorf("archived show did not resolve its archived parent:\n%s", out)
	}
	if !strings.Contains(out, "done in v1") {
		t.Errorf("archived show lost the close note:\n%s", out)
	}
	if raw := mustPtah(t, dir, "show", story, "-rec"); !strings.Contains(raw, "Id: "+story) {
		t.Errorf("show -rec of an archived task:\n%s", raw)
	}

	// Read-only: show must not resurrect it into the live list.
	if slices.Contains(listIDs(t, dir, "ls", "-a"), story) {
		t.Errorf("show put the archived task back in tasks.rec:\n%s", mustPtah(t, dir, "ls", "-a"))
	}
	// A never-existing id is still "no task", not an archive read error.
	if out, err := ptah(t, dir, "show", "zzzz"); err == nil || !strings.Contains(out, `no task "zzzz"`) {
		t.Errorf("show of a nonexistent id: %v:\n%s", err, out)
	}
}

// An archived copy that differs from the task being archived means two
// histories; archive refuses rather than pick one, and changes neither file.
func TestArchiveRefusesConflictingCopy(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	db, archive := filepath.Join(dir, dbFile), filepath.Join(dir, archiveFile)
	first, x := addTask(t, dir, "first"), addTask(t, dir, "x")
	mustPtah(t, dir, "close", first)
	mustPtah(t, dir, "archive", first)
	mustPtah(t, dir, "close", x)

	data, err := os.ReadFile(db)
	must(t, err)
	xRec := regexp.MustCompile(`(?m)^Created: .*\nId: ` + x + `\n(?:[^\n]+\n)*`).Find(data)
	f, err := os.OpenFile(archive, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	_, err = f.Write([]byte("\n" + strings.Replace(string(xRec), "Title: x", "Title: x elsewhere", 1)))
	must(t, err)
	must(t, f.Close())
	dbBefore, archiveBefore := fileText(t, db), fileText(t, archive)

	if out, err := ptah(t, dir, "archive"); err == nil || !strings.Contains(out, x+" is already in "+archiveFile+" with different content") {
		t.Errorf("archive over a differing copy: err=%v\n%s", err, out)
	}
	if fileText(t, db) != dbBefore || fileText(t, archive) != archiveBefore {
		t.Error("a refused archive changed a file")
	}
	if out, err := ptah(t, dir, "archive", "-before", "June 1"); err == nil || !strings.Contains(out, "want YYYY-MM-DD") {
		t.Errorf("archive -before with a bad date: err=%v\n%s", err, out)
	}
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	return e2e.Read(t, path)
}

func TestArchiveByID(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	epic := addTask(t, dir, "epic")
	child := addTask(t, dir, "-p", epic, "child")
	open := addTask(t, dir, "open")
	other := addTask(t, dir, "other")
	for _, id := range []string{epic, child, other} {
		mustPtah(t, dir, "mv", id, "Done")
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, err := ptah(t, dir, append([]string{"archive"}, args...)...); err == nil || !strings.Contains(out, want) {
			t.Errorf("ptah archive %v: want refusal %q, got err=%v\n%s", args, want, err, out)
		}
	}
	refused(open+" is ToDo, not closed; close it first: ptah mv "+open+" Done|WontDo", open)
	refused("name them too: ptah archive "+epic+" "+child, epic)
	refused("give one or the other", "-before", "2025-01-01", other)
	refused(`no task "zzzz"`, "zzzz")

	// Only the named tasks go, even though other is closed too.
	if out := mustPtah(t, dir, "archive", epic, child); !strings.Contains(out, "archived 2 task(s)") {
		t.Errorf("archive by ID:\n%s", out)
	}
	left := listIDs(t, dir, "ls", "-a")
	slices.Sort(left)
	want := []string{open, other}
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left in tasks.rec: %v, want %v", left, want)
	}
}

// Without a terminal an interactive editor would hang the caller.
func TestEditRefusesWithoutTerminal(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	x := addTask(t, dir, "x")
	c := exec.Command(ptahBin, "edit", x)
	c.Dir = dir
	c.Env = append(os.Environ(), "VISUAL=", "EDITOR=false", noTTYEnv+"=")
	out, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "ptah set") {
		t.Errorf("edit without a terminal: err=%v\n%s", err, out)
	}
}

func TestPrime(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	started := addTask(t, dir, "started")
	mustPtah(t, dir, "mv", started, "InProgress")
	mustPtah(t, dir, "note", started, "tried X")
	goal := addTask(t, dir, "-b", started, "goal")
	unrelated := addTask(t, dir, "unrelated")

	out := mustPtah(t, dir, "prime")
	guide, state, ok := strings.Cut(out, "# In progress")
	if !ok {
		t.Fatalf("prime layout:\n%s", out)
	}
	// Every command needed to keep the structure in step, the two not to run
	// unasked, and the rule against working through the backlog unasked.
	for _, w := range []string{"ptah start <id> (to InProgress)", "ptah close <id> [note] (to Done)", "ptah mv <id> WontDo", "ptah add", "-b blocker", "ptah tree",
		"ptah link <id> blocked-by", "ptah note", "ptah set", "Don't rm or archive unless asked", "-rec", "Don't pick up tasks unasked"} {
		if !strings.Contains(guide, w) {
			t.Errorf("prime's guidance doesn't mention %q", w)
		}
	}
	inProgress, fits, ok := strings.Cut(state, "# Where current work fits")
	if !ok {
		t.Fatalf("prime has no goals section:\n%s", out)
	}
	if !strings.Contains(inProgress, "started  "+started) || !regexp.MustCompile(`\n  \d{4}-\d\d-\d\d \d\d:\d\d tried X\n`).MatchString(inProgress) {
		t.Errorf("in-progress section misses %s or its note:\n%s", started, inProgress)
	}
	// The goal the started work serves, not the rest of the backlog, and no
	// ready markers nudging toward a queue.
	if !strings.Contains(fits, "goal  "+goal) || !strings.Contains(fits, "needs  started  "+started) ||
		strings.Contains(fits, unrelated) || strings.Contains(fits, "ready") {
		t.Errorf("goals section:\n%s", fits)
	}
}

// prime runs every session, so it caps what it shows: the most urgent
// started tasks, each with its description's first line and latest notes.
func TestPrimeCaps(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	busy := addTask(t, dir, "-P", "P0", "-d", "first line\nsecond line", "busy")
	mustPtah(t, dir, "start", busy)
	for _, n := range []string{"note one", "note two", "note three", "note four"} {
		mustPtah(t, dir, "note", busy, n)
	}
	for range primeTasks - 1 {
		mustPtah(t, dir, "start", addTask(t, dir, "-P", "P1", "routine"))
	}
	lowest := addTask(t, dir, "-P", "P4", "lowest")
	mustPtah(t, dir, "start", lowest)
	goal := addTask(t, dir, "-b", lowest, "lowest's goal")

	out := mustPtah(t, dir, "prime")
	for _, w := range []string{"first line", "note two", "note four", "(more: ptah show " + busy + ")", "(1 more in progress: ptah ls)"} {
		if !strings.Contains(out, w) {
			t.Errorf("prime lacks %q:\n%s", w, out)
		}
	}
	for _, w := range []string{"second line", "note one", lowest, goal} {
		if strings.Contains(out, w) {
			t.Errorf("prime shows %q, past its caps:\n%s", w, out)
		}
	}
}

func TestOnboard(t *testing.T) {
	dir := t.TempDir()
	if out := mustPtah(t, dir, "onboard"); !strings.Contains(out, "ptah init") || !strings.Contains(out, `"command": "ptah prime"`) || !strings.Contains(out, "tasks-archive.rec") || !strings.Contains(out, "Ask the user what they're working towards") {
		t.Errorf("onboard before init:\n%s", out)
	}
	mustPtah(t, dir, "init")
	if out := mustPtah(t, dir, "onboard"); !strings.Contains(out, "Skip: the task database already exists") {
		t.Errorf("onboard after init:\n%s", out)
	}
}

// Every command answers -h with its usage, in a project or not; inside one,
// flag descriptions list the project's own values.
func TestHelp(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	mustPtah(t, dir, "init")
	for _, c := range commands {
		for _, d := range []string{dir, outside} {
			want := "usage: " + c.usage() + "\n" + c.summary + "\n"
			if out := mustPtah(t, d, c.name, "-h"); !strings.HasPrefix(out, want) {
				t.Errorf("%s -h: want prefix %q, got:\n%s", c.name, want, out)
			}
		}
	}
	if out := mustPtah(t, dir, "add", "-h"); !strings.Contains(out, "type (Epic, Story, Task, Bug, Subtask)") {
		t.Errorf("add -h doesn't list the schema's types:\n%s", out)
	}
	if out, err := ptah(t, dir, "note", "zzzz"); err == nil || !strings.Contains(out, "ptah note -h for details") {
		t.Errorf("note without text: err=%v\n%s", err, out)
	}
	// The command list is read in a terminal: keep it to 80 columns.
	out, _ := ptah(t, dir)
	for line := range strings.Lines(out) {
		if n := runes(strings.TrimSuffix(line, "\n")); n > 80 {
			t.Errorf("command list line is %d columns: %q", n, line)
		}
	}
}

func TestTreeAndGraph(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	epic := addTask(t, dir, "-t", "Epic", "launch")
	story := addTask(t, dir, "-t", "Story", "-p", epic, "signup")
	sub := addTask(t, dir, "-t", "Subtask", "-p", story, "form")
	blocked := addTask(t, dir, "-t", "Story", "-p", epic, `billing "v2"`)
	bug := addTask(t, dir, "-t", "Bug", "api down")
	done := addTask(t, dir, "-t", "Story", "-p", epic, "shipped")
	mustPtah(t, dir, "mv", done, "Done")
	mustPtah(t, dir, "link", blocked, "blocked-by", bug)

	lone := addTask(t, dir, "lone")
	// Goals at the top, what they need below, startable work deepest.
	want := fmt.Sprintf(`launch  %s · ToDo · Epic
├─ signup  %s · ToDo · Story
│  └─ form  %s · ToDo · Subtask  ← ready
└─ billing "v2"  %s · ToDo · Story
   └─ needs  api down  %s · ToDo · Bug  ← ready

Standalone:
  lone  %s · ToDo
`, epic, story, sub, blocked, bug, lone)
	if got := mustPtah(t, dir, "tree"); got != want {
		t.Errorf("tree:\n%s\nwant:\n%s", got, want)
	}
	if got := mustPtah(t, dir, "tree", "-a", epic); !strings.Contains(got, "└─ shipped  "+done+" · Done") {
		t.Errorf("tree -a %s misses the closed child:\n%s", epic, got)
	}

	dot := mustPtah(t, dir, "graph")
	_, cluster, _ := strings.Cut(dot, `subgraph "cluster_`+epic+`"`)
	cluster, _, _ = strings.Cut(cluster, "\n  }")
	if !strings.Contains(cluster, `"`+sub+`" [label=`) {
		t.Errorf("%s isn't drawn inside its epic's box:\n%s", sub, dot)
	}
	for _, w := range []string{
		fmt.Sprintf(`"%s" -> "%s";`, bug, blocked),
		`billing &quot;v2&quot;`,
	} {
		if !strings.Contains(dot, w) {
			t.Errorf("graph missing %s:\n%s", w, dot)
		}
	}
	if strings.Contains(dot, done) {
		t.Errorf("graph without -a shows closed %s:\n%s", done, dot)
	}
	if _, err := exec.LookPath("dot"); err == nil {
		c := exec.Command("dot", "-Tsvg")
		c.Stdin = strings.NewReader(dot)
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("dot rejects the graph: %v\n%s", err, out)
		}
	}
}

// Blockers set at creation, so next never offers work that can't start.
func TestAddBlockers(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	a, b := addTask(t, dir, "a"), addTask(t, dir, "b")
	x := addTask(t, dir, "-b", b, "-b", a, "-b", b, "x")
	if got := mustPtah(t, dir, "show", x, "-rec"); !strings.Contains(got, "BlockedBy: "+b+"\nBlockedBy: "+a+"\n") || strings.Count(got, "BlockedBy") != 2 {
		t.Errorf("want blockers %s, %s once each, in order:\n%s", b, a, got)
	}
	if slices.Contains(listIDs(t, dir, "next"), x) {
		t.Errorf("next offers %s, which is blocked", x)
	}
	if out, err := ptah(t, dir, "add", "-b", "zzzz", "y"); err == nil || !strings.Contains(out, `no task "zzzz"`) {
		t.Errorf("add with a missing blocker: err=%v\n%s", err, out)
	}
}

// A prerequisite shared by two branches prints in full once.
func TestTreeSharedPrerequisite(t *testing.T) {
	dir := t.TempDir()
	mustPtah(t, dir, "init")
	base := addTask(t, dir, "base")
	a := addTask(t, dir, "-b", base, "a")
	b := addTask(t, dir, "-b", base, "b")
	goal := addTask(t, dir, "-b", a, "-b", b, "goal")
	want := fmt.Sprintf(`goal  %s · ToDo
├─ needs  a  %s · ToDo
│  └─ needs  base  %s · ToDo  ← ready
└─ needs  b  %s · ToDo
   └─ needs  %s (above)
`, goal, a, base, b, base)
	if got := mustPtah(t, dir, "tree"); got != want {
		t.Errorf("tree:\n%s\nwant:\n%s", got, want)
	}
}
