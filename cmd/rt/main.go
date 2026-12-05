// Command rt tracks tasks in a GNU recutils database that lives in, and is
// versioned with, the project it tracks.
package main

import (
	"bufio"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

//go:embed template.rec
var template string

type command struct {
	name, args, summary string
	access              access
	run                 func(d *db, args []string, out io.Writer) error
}

type access int

const (
	readDB access = iota
	// writeDB holds the write lock from read to write, so the command never
	// acts on a stale read. edit can't hold it while the editor is open, so
	// it locks only to save (see saveEdit).
	writeDB
	// noDB commands get a nil db: init creates it, and fix has to work on one
	// that fails validation, so it takes the lock itself.
	noDB
)

var commands = []command{
	{"init", "", "create tasks.rec in the current directory", noDB, cmdInit},
	{"add", "[-t type] [-l label]... [-p parent] [-d description] title", "add a task, print its ID", writeDB, cmdAdd},
	{"ls", "[flags]", "list open tasks; rt ls -h for filters", readDB, cmdLs},
	{"show", "<id>", "a task and its relations, both directions", readDB, cmdShow},
	{"next", "", "open tasks with no open blockers or children", readDB, cmdNext},
	{"board", "[-a] [-w width] [filters]", "kanban board; closed statuses share one column", readDB, cmdBoard},
	{"mv", "<id> <status>", "change a task's status", writeDB, cmdMv},
	{"edit", "<id>", "edit a task in $VISUAL or $EDITOR", readDB, cmdEdit},
	{"rm", "[-r] <id>", "delete a task and links to it; -r also its subtree", writeDB, cmdRm},
	{"link", "<id> parent|blocked-by|related <id>", "link two tasks", writeDB, cmdLink},
	{"unlink", "<id> parent|blocked-by|related <id>", "remove a link", writeDB, cmdUnlink},
	{"fix", "[-write]", "report problems; -write repairs what it can", noDB, cmdFix},
}

// errUsage from a command makes run print that command's usage line.
var errUsage = errors.New("usage")

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "rt:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage())
	}
	if _, err := exec.LookPath("recsel"); err != nil {
		return errors.New("GNU recutils not found on PATH")
	}
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == args[0] })
	if i < 0 {
		return fmt.Errorf("unknown command %q\n%s", args[0], usage())
	}
	c := commands[i]
	var d *db
	if c.access == writeDB {
		unlock, err := lockDB()
		if err != nil {
			return err
		}
		defer unlock()
	}
	if c.access != noDB {
		var err error
		if d, err = openDB(); err != nil {
			return err
		}
	}
	err := c.run(d, args[1:], out)
	if errors.Is(err, errUsage) {
		return fmt.Errorf("usage: rt %s %s", c.name, c.args)
	}
	return err
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: rt <command> [flags] [args]\n\n")
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		fmt.Fprintf(w, "  %s %s\t%s\n", c.name, c.args, c.summary)
	}
	w.Flush()
	return strings.TrimRight(b.String(), "\n")
}

func cmdInit(_ *db, args []string, _ io.Writer) error {
	if len(args) > 0 {
		return errUsage
	}
	f, err := os.OpenFile(dbFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", dbFile)
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(template); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func cmdAdd(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("add", flag.ExitOnError)
	typ := fl.String("t", "", "task type")
	var labels listFlag
	fl.Var(&labels, "l", "label (repeatable)")
	parent := fl.String("p", "", "parent task")
	desc := fl.String("d", "", "description")
	title := strings.Join(parseInterspersed(fl, args), " ")
	if title == "" {
		return errUsage
	}
	if err := oneOf("type", *typ, d.types); err != nil {
		return err
	}
	if *parent != "" {
		if _, err := d.task(*parent); err != nil {
			return err
		}
	}

	id, err := freshID(d.has)
	if err != nil {
		return err
	}
	r := record{{"Id", id}, {"Title", title}, {"Status", d.statuses[0]}}
	for _, f := range []field{{"Type", *typ}, {"Parent", *parent}, {"Description", *desc}} {
		if f.value != "" {
			r = append(r, f)
		}
	}
	for _, l := range labels {
		r = append(r, field{"Label", l})
	}
	// A transaction, not a bare insert, so a parent on the wrong level is
	// refused like it is in link.
	if err := d.transaction(func(tx *db) error { return tx.insert(r) }); err != nil {
		return err
	}
	fmt.Fprintln(out, id)
	return nil
}

func cmdLs(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("ls", flag.ExitOnError)
	all := fl.Bool("a", false, "include closed tasks")
	status := fl.String("s", "", "only this status (closed or not)")
	f := filterFlags(fl)
	raw := fl.Bool("rec", false, "print raw recutils records")
	fl.Parse(args)
	if err := errors.Join(oneOf("status", *status, d.statuses), f.check(d)); err != nil {
		return err
	}

	tasks := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		if *status != "" {
			return t.status() != *status || !f.match(t)
		}
		return !*all && d.isClosed(t.status()) || !f.match(t)
	})
	d.sortByStatus(tasks)

	if *raw {
		for i, t := range tasks {
			if i > 0 {
				fmt.Fprintln(out)
			}
			fmt.Fprint(out, t)
		}
		return nil
	}
	return printTasks(out, tasks)
}

// filter is the task selection ls and board share.
type filter struct {
	typ, parent string
	labels      listFlag
}

func filterFlags(fl *flag.FlagSet) *filter {
	f := &filter{}
	fl.StringVar(&f.typ, "t", "", "only this type")
	fl.Var(&f.labels, "l", "only tasks with this label (repeatable: all must match)")
	fl.StringVar(&f.parent, "p", "", "only direct children of this task")
	return f
}

// check rejects values that could only match nothing: a typo deserves an
// error, not an empty list.
func (f *filter) check(d *db) error {
	if err := oneOf("type", f.typ, d.types); err != nil {
		return err
	}
	if f.parent != "" {
		_, err := d.task(f.parent)
		return err
	}
	return nil
}

func (f *filter) match(t record) bool {
	return (f.typ == "" || t.typ() == f.typ) &&
		(f.parent == "" || t.parent() == f.parent) &&
		!slices.ContainsFunc(f.labels, func(l string) bool { return !slices.Contains(t.labels(), l) })
}

func cmdShow(d *db, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errUsage
	}
	id := args[0]
	t, err := d.task(id)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%s  %s\n", id, t.title())
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, f := range []struct{ label, value string }{
		{"Status:", t.status()},
		{"Type:", t.typ()},
		{"Labels:", strings.Join(t.labels(), ", ")},
		{"Created:", t.created()},
		{"Closed:", t.closed()},
	} {
		if f.value != "" {
			fmt.Fprintf(w, "%s\t%s\n", f.label, f.value)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}

	for _, sec := range []struct {
		label string
		ids   []string
	}{
		{"Parent", t.all("Parent")},
		{"Children", d.from("Parent", id)},
		{"Blocked by", t.blockedBy()},
		{"Blocks", d.from("BlockedBy", id)},
		{"Related", slices.Concat(t.related(), d.from("Related", id))},
	} {
		if len(sec.ids) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%s:\n", sec.label)
		if err := printTasks(out, d.lookup(sec.ids)); err != nil {
			return err
		}
	}

	if desc := t.description(); desc != "" {
		fmt.Fprintf(out, "\n%s\n", desc)
	}
	return nil
}

// cmdNext lists tasks that can be worked on now. A task with open children
// is a container, not work, so it waits for its children.
func cmdNext(d *db, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errUsage
	}
	ready := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		return d.isClosed(t.status()) ||
			slices.ContainsFunc(t.blockedBy(), d.isOpen) ||
			slices.ContainsFunc(d.from("Parent", t.id()), d.isOpen)
	})
	// Furthest along first: work already started outranks work not begun.
	// Stable, so creation order holds within a status.
	slices.SortStableFunc(ready, func(a, b record) int {
		return d.rank(b.status()) - d.rank(a.status())
	})
	return printTasks(out, ready)
}

func cmdLink(d *db, args []string, _ io.Writer) error {
	from, rel, to, err := parseLink(d, args)
	if err != nil {
		return err
	}
	if from == to {
		return errors.New("can't link a task to itself")
	}
	target, err := d.task(to)
	if err != nil {
		return err
	}
	source, _ := d.task(from)
	if slices.Contains(source.all(rel), to) ||
		rel == "Related" && slices.Contains(target.all(rel), from) {
		return nil
	}

	op := "-a"
	if rel == "Parent" {
		op = "-S"
	}
	return d.transaction(func(tx *db) error { return tx.set(from, "-f", rel, op, to) })
}

// cmdMv warns rather than refuses when starting blocked work: next is
// advice, not a workflow gate. Closing a blocked task needs no warning.
func cmdMv(d *db, args []string, _ io.Writer) error {
	if len(args) != 2 {
		return errUsage
	}
	id, status := args[0], args[1]
	t, err := d.task(id)
	if err != nil {
		return err
	}
	if err := oneOf("status", status, d.statuses); err != nil {
		return err
	}
	moved := slices.Clone(t)
	for i := range moved {
		if moved[i].name == "Status" {
			moved[i].value = status
		}
	}
	moved = d.stampClosed(t, moved, time.Now())
	if err := d.transaction(func(tx *db) error { return tx.replace(id, moved) }); err != nil {
		return err
	}
	open := slices.DeleteFunc(t.blockedBy(), func(b string) bool { return !d.isOpen(b) })
	if status != d.statuses[0] && !d.isClosed(status) && len(open) > 0 {
		fmt.Fprintf(os.Stderr, "rt: warning: %s is still blocked by %s\n", id, strings.Join(open, ", "))
	}
	return nil
}

// cmdEdit reopens the editor with the error on top until the record is
// valid or emptied, so a typo never costs the rest of the edit.
func cmdEdit(d *db, args []string, _ io.Writer) error {
	if len(args) != 1 {
		return errUsage
	}
	id := args[0]
	orig, err := d.task(id)
	if err != nil {
		return err
	}

	f, err := os.CreateTemp("", "rt-"+id+"-*.rec")
	if err != nil {
		return err
	}
	f.Close()
	defer os.Remove(f.Name())

	text := orig.String()
	for {
		if err := os.WriteFile(f.Name(), []byte(text), 0o600); err != nil {
			return err
		}
		if err := runEditor(f.Name()); err != nil {
			return err
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			return err
		}
		edited := parseRecords(string(b))
		switch {
		case len(edited) == 0:
			return errors.New("edit cancelled: empty record")
		case len(edited) == 1 && slices.Equal(edited[0], orig):
			return nil
		case len(edited) > 1:
			err = errors.New("one record only: remove the blank lines between fields")
		case edited[0].id() != id || len(edited[0].all("Id")) != 1:
			err = fmt.Errorf("Id must stay %s", id)
		default:
			var current record
			if current, err = saveEdit(d.path, orig, edited[0]); err == nil && current != nil {
				err = fmt.Errorf("%s changed while you were editing. Your version is below, the current one\n"+
					"after it in comments; whatever you save replaces the current one.", id)
				text = editorNote(err) + withoutComments(string(b)) + "\n" + editorNote(errors.New(current.String()))
				orig = current
				continue
			}
		}
		if err == nil {
			return nil
		}
		text = editorNote(err) + withoutComments(string(b))
	}
}

// saveEdit writes an edited task under the write lock, unless the task
// changed since the editor opened; then it writes nothing and returns the
// current version.
func saveEdit(path string, orig, edited record) (record, error) {
	unlock, err := lockDB()
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, err := loadDB(path)
	if err != nil {
		return nil, err
	}
	current, err := d.task(orig.id())
	if err != nil {
		return nil, err
	}
	if !slices.Equal(current, orig) {
		return current, nil
	}
	next := d.stampClosed(orig, edited, time.Now())
	return nil, d.transaction(func(tx *db) error { return tx.replace(orig.id(), next) })
}

func runEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	// Through sh so EDITOR can carry arguments, e.g. "code -w".
	c := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

func editorNote(err error) string {
	var b strings.Builder
	for line := range strings.Lines(err.Error()) {
		b.WriteString("# " + line)
	}
	b.WriteString("\n# Fix and save, or empty the file to cancel.\n")
	return b.String()
}

func withoutComments(s string) string {
	var b strings.Builder
	for line := range strings.Lines(s) {
		if !strings.HasPrefix(line, "#") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// cmdRm leaves children in place, parentless, unless -r asks for the whole
// subtree; that path lists what goes and asks first.
func cmdRm(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("rm", flag.ExitOnError)
	recursive := fl.Bool("r", false, "also delete children, recursively, after confirmation")
	fl.Parse(args)
	if fl.NArg() != 1 {
		return errUsage
	}
	id := fl.Arg(0)
	if _, err := d.task(id); err != nil {
		return err
	}

	doomed := []string{id}
	if *recursive {
		doomed = d.subtree(id)
	}
	if len(doomed) > 1 {
		printTasks(os.Stderr, d.lookup(doomed))
		fmt.Fprintf(os.Stderr, "Delete these %d tasks? [y/N] ", len(doomed))
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("rm cancelled")
		}
	}

	var match []string
	for _, id := range doomed {
		match = append(match, "Id = '"+id+"'")
	}
	steps := append(d.unlinkSteps(func(id string) bool { return slices.Contains(doomed, id) }),
		step{"", func(tx *db) error {
			_, err := tx.rec("recdel", "-e", strings.Join(match, " || "))
			return err
		}})
	return d.apply(steps, out)
}

// cmdFix reports every problem in tasks.rec. With -write it repairs what has
// one right answer: a conflicted git merge, duplicate IDs no link depends on,
// links to deleted tasks, and Closed dates on open tasks. Cycles and level
// breaks need a human to choose which link goes, so they're only reported.
func cmdFix(_ *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("fix", flag.ExitOnError)
	write := fl.Bool("write", false, "repair what can be repaired")
	fl.Parse(args)
	path, err := findDB()
	if err != nil {
		return err
	}

	if *write {
		unlock, err := lockDB()
		if err != nil {
			return err
		}
		defer unlock()
		if err := resolveMerge(path, out); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if marks := conflictMarkers(string(data)); len(marks) > 0 {
		hint := "resolve by hand"
		if !*write {
			hint = "rt fix -write during the merge resolves what it can"
		}
		return fmt.Errorf("unresolved conflict markers at %s:%s (%s)", dbFile, strings.Join(marks, ","), hint)
	}

	// Repairs are steps: applied with -write, listed without it.
	var preview []step
	dupDB, dupSteps, err := dedupe(path)
	if err != nil {
		return err
	}
	if *write && len(dupSteps) > 0 {
		if err := dupDB.apply(dupSteps, out); err != nil {
			return err
		}
	} else {
		preview = dupSteps
	}

	d, err := loadDB(path)
	if err != nil {
		printPreview(out, preview)
		return err
	}
	linkSteps := append(d.unlinkSteps(func(id string) bool { return !d.has(id) }), d.unclosedSteps()...)
	if *write && len(linkSteps) > 0 {
		if err := d.apply(linkSteps, out); err != nil {
			return err
		}
		if d, err = loadDB(path); err != nil {
			return err
		}
	} else {
		preview = append(preview, linkSteps...)
	}

	vs := d.violations(d.tasks)
	printLines(out, vs)
	printPreview(out, preview)
	switch {
	case len(vs) > 0 && *write:
		return fmt.Errorf("%d problem(s) need a human", len(vs))
	case len(vs) > 0:
		return fmt.Errorf("%d problem(s)", len(vs))
	}
	return nil
}

// printPreview lists planned steps. A rename shows the ID this run drew;
// -write draws again.
func printPreview(out io.Writer, steps []step) {
	if len(steps) == 0 {
		return
	}
	fmt.Fprintln(out, "rt fix -write would:")
	for _, s := range steps {
		fmt.Fprintln(out, "  "+s.desc)
	}
}

// cmdUnlink doesn't require the target to exist, so it can repair a
// reference left dangling by a merge.
func cmdUnlink(d *db, args []string, _ io.Writer) error {
	from, rel, to, err := parseLink(d, args)
	if err != nil {
		return err
	}
	source, _ := d.task(from)
	owner, n := from, slices.Index(source.all(rel), to)
	if target, err := d.task(to); n < 0 && rel == "Related" && err == nil {
		owner, n = to, slices.Index(target.all(rel), from)
	}
	if n < 0 {
		return fmt.Errorf("%s has no %s link to %s", from, rel, to)
	}
	return d.set(owner, "-f", fmt.Sprintf("%s[%d]", rel, n), "-d")
}

// parseLink accepts relation names in any case, with or without hyphens:
// parent, blocked-by, BlockedBy.
func parseLink(d *db, args []string) (from, rel, to string, err error) {
	if len(args) != 3 {
		return "", "", "", errUsage
	}
	name := strings.ReplaceAll(args[1], "-", "")
	i := slices.IndexFunc(relationFields, func(f string) bool { return strings.EqualFold(f, name) })
	if i < 0 {
		return "", "", "", fmt.Errorf("unknown relation %q (parent, blocked-by, related)", args[1])
	}
	if _, err := d.task(args[0]); err != nil {
		return "", "", "", err
	}
	return args[0], relationFields[i], args[2], nil
}

func printTasks(out io.Writer, tasks []record) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, t := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", t.id(), t.status(), t.typ(), t.title())
	}
	return w.Flush()
}

// oneOf accepts an empty value, and anything when allowed is nil (the field
// isn't an enum).
func oneOf(what, v string, allowed []string) error {
	if v == "" || allowed == nil || slices.Contains(allowed, v) {
		return nil
	}
	return fmt.Errorf("unknown %s %q (one of: %s)", what, v, strings.Join(allowed, " "))
}

func printLines(out io.Writer, lines []string) {
	for _, l := range lines {
		fmt.Fprintln(out, l)
	}
}

// parseInterspersed parses flags wherever they appear among the positional
// args, which flag.Parse stops at. Everything after -- is positional, for a
// title that starts with a dash.
func parseInterspersed(fl *flag.FlagSet, args []string) []string {
	var rest, pos []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, rest = args[:i], args[i+1:]
	}
	for {
		fl.Parse(args)
		if fl.NArg() == 0 {
			return append(pos, rest...)
		}
		pos = append(pos, fl.Arg(0))
		args = fl.Args()[1:]
	}
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }
