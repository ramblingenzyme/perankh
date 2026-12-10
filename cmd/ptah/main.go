// Command ptah tracks tasks in a GNU recutils database that lives in, and is
// versioned with, the project it tracks.
package main

import (
	"bufio"
	"cmp"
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
	// acts on a stale read. edit and rm can't hold it while waiting on the
	// user, so they lock only to write and recheck what they read.
	writeDB
	// noDB commands get a nil db: init creates it, onboard runs before it
	// exists, and fix has to work on one that fails validation, so it takes
	// the lock itself.
	noDB
)

// commands is filled in init, not declared with its value: the commands
// reach it through newFlags for their help, which would be an
// initialization cycle.
var commands []command

func init() {
	commands = []command{
		{"init", "", "create tasks.rec in the current directory", noDB, cmdInit},
		{"onboard", "", "steps for an agent setting up ptah here", noDB, cmdOnboard},
		{"prime", "", "agent briefing: workflow, work in progress, goals", readDB, cmdPrime},
		{"ls", "[flags]", "list open tasks; -a for all", readDB, cmdLs},
		{"show", "[-rec] <id>", "a task, its relations and notes", readDB, cmdShow},
		{"next", "[-rec]", "tasks ready to work on, started ones first", readDB, cmdNext},
		{"tree", "[-a] [id]", "goals and what they need", readDB, cmdTree},
		{"board", "[flags]", "kanban board; closed statuses share a column", readDB, cmdBoard},
		{"graph", "[-a]", "the task graph in graphviz DOT; pipe to dot -Tsvg", readDB, cmdGraph},
		{"add", "[flags] title", "add a task, print its ID", writeDB, cmdAdd},
		{"start", "<id>", "mark a task started, e.g. InProgress", writeDB, cmdStart},
		{"close", "<id> [note]", "mark a task done, e.g. Done, with optional note", writeDB, cmdClose},
		{"mv", "<id> <status>", "set a task's status, e.g. WontDo", writeDB, cmdMv},
		{"set", "<id> [flags] [title]", "change fields; an empty value clears one", writeDB, cmdSet},
		{"note", "<id> text", "append a dated note to a task", writeDB, cmdNote},
		{"edit", "<id>", "edit a task in $VISUAL or $EDITOR", readDB, cmdEdit},
		{"link", "<id> <relation> <id>", "link tasks: parent, blocked-by or related", writeDB, cmdLink},
		{"unlink", "<id> <relation> <id>", "remove a link", writeDB, cmdUnlink},
		{"rm", "[-r] <id>", "delete a task and links to it; -r its subtree", readDB, cmdRm},
		{"archive", "[flags] [id...]", "move closed tasks to " + archiveFile, writeDB, cmdArchive},
		{"fix", "[-write]", "report problems; -write repairs what it can", noDB, cmdFix},
	}
}

// errUsage from a command makes run print that command's usage line.
var errUsage = errors.New("usage")

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ptah:", err)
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
	if len(args) > 1 && isHelp(args[1]) {
		return c.run(helpDB(), args[1:], out)
	}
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
		return fmt.Errorf("usage: %s\nptah %s -h for details", c.usage(), c.name)
	}
	return err
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: ptah <command> [flags] [args]\n\n")
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		fmt.Fprintf(w, "  %s %s\t%s\n", c.name, c.args, c.summary)
	}
	w.Flush()
	b.WriteString("\nptah <command> -h for a command's flags.")
	return b.String()
}

func (c command) usage() string {
	return strings.TrimSpace("ptah " + c.name + " " + c.args)
}

func isHelp(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help"
}

// helpDB gives -h the project's schema, so flag descriptions can list this
// project's values, without the lock or the warnings a real run takes.
// Outside a project, or with a broken tasks.rec, help still works, just
// without the values.
func helpDB() *db {
	if path, err := findDB(); err == nil {
		if d, err := loadDB(path); err == nil {
			return d
		}
	}
	return &db{}
}

// newFlags makes a command's flag set, whose -h prints the command's usage,
// summary and flags.
func newFlags(name string) *flag.FlagSet {
	fl := flag.NewFlagSet(name, flag.ExitOnError)
	fl.Usage = func() {
		c := commands[slices.IndexFunc(commands, func(c command) bool { return c.name == name })]
		fmt.Fprintf(fl.Output(), "usage: %s\n%s\n", c.usage(), c.summary)
		hasFlags := false
		fl.VisitAll(func(*flag.Flag) { hasFlags = true })
		if hasFlags {
			fmt.Fprintln(fl.Output(), "\nflags:")
			fl.PrintDefaults()
		}
	}
	return fl
}

// positional parses a command that has no flags, so that -h still prints
// its help rather than being taken for an ID.
func positional(name string, args []string) []string {
	fl := newFlags(name)
	fl.Parse(args)
	return fl.Args()
}

// choices appends what the schema accepts to a flag's description, so -h
// shows this project's values.
func choices(desc, values string) string {
	if values == "" {
		return desc
	}
	return desc + " (" + values + ")"
}

func cmdInit(_ *db, args []string, _ io.Writer) error {
	if len(positional("init", args)) > 0 {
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
	fl := newFlags("add")
	typ := fl.String("t", "", choices("type", strings.Join(d.types, ", ")))
	prio := fl.String("P", "", choices("priority", d.priorityValues()))
	var labels listFlag
	fl.Var(&labels, "l", "label (repeatable)")
	parent := fl.String("p", "", "parent task's ID")
	var blockers listFlag
	fl.Var(&blockers, "b", "ID of a task this one is blocked by (repeatable)")
	desc := fl.String("d", "", "description")
	var extra listFlag
	fl.Var(&extra, "f", "Name=value for a field you added to tasks.rec's schema (repeatable)")
	title := strings.Join(parseInterspersed(fl, args), " ")
	if title == "" {
		return errUsage
	}
	userFields, err := d.userFields(extra)
	if err != nil {
		return err
	}
	for _, ref := range append(slices.Clone(blockers), *parent) {
		if _, err := d.task(ref); ref != "" && err != nil {
			return err
		}
	}

	id, err := newIDPool(d.path).fresh(d.has)
	if err != nil {
		return err
	}
	r := record{{"Id", id}, {"Title", title}, {"Status", d.statuses[0]}}
	for _, f := range []field{{"Type", *typ}, {"Priority", *prio}, {"Parent", *parent}, {"Description", *desc}} {
		if f.value != "" {
			r = append(r, f)
		}
	}
	for _, l := range labels {
		if !slices.Contains(r.labels(), l) {
			r = append(r, field{"Label", l})
		}
	}
	for _, f := range userFields {
		if f.value != "" {
			r = append(r, f)
		}
	}
	for _, b := range blockers {
		if !slices.Contains(r.blockedBy(), b) {
			r = append(r, field{"BlockedBy", b})
		}
	}
	if err := d.checkValues(nil, r); err != nil {
		return err
	}
	// A transaction, not a bare insert, so a parent on the wrong level is
	// refused like it is in link.
	if err := d.transaction(func(tx *db) error { return tx.insert(r) }); err != nil {
		return d.explainWrite(err, userFields)
	}
	fmt.Fprintln(out, id)
	return nil
}

func cmdLs(d *db, args []string, out io.Writer) error {
	fl := newFlags("ls")
	all := fl.Bool("a", false, "include closed tasks")
	status := fl.String("s", "", choices("only this status", strings.Join(d.statuses, ", "))+", closed or not")
	f := filterFlags(fl, d)
	raw := fl.Bool("rec", false, "print raw recutils records")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return errUsage
	}
	if err := errors.Join(oneOf("status", *status, d.statuses), f.check(d)); err != nil {
		return err
	}

	tasks := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		if *status != "" {
			return t.status() != *status || !f.match(t)
		}
		return !*all && d.isClosed(t.status()) || !f.match(t)
	})
	d.sortByStatusPriority(tasks)

	if *raw {
		printRecords(out, tasks)
		return nil
	}
	return printTasks(out, tasks)
}

// filter is the task selection ls and board share.
type filter struct {
	typ, parent, priority, q  string
	labels                    listFlag
	fields                    fieldFilter
	created, closed           string
	createdRange, closedRange dateRange
}

func filterFlags(fl *flag.FlagSet, d *db) *filter {
	f := &filter{}
	fl.StringVar(&f.typ, "t", "", choices("only this type", strings.Join(d.types, ", ")))
	fl.Var(&f.labels, "l", "only tasks with this label (repeatable: all must match)")
	fl.StringVar(&f.parent, "p", "", "only direct children of this task")
	fl.StringVar(&f.priority, "P", "", choices("only this priority", d.priorityValues()))
	fl.StringVar(&f.q, "q", "", "only tasks whose title or description contains this text, ignoring case")
	fl.Var(&f.fields, "f", "only tasks whose field equals this (Name=value, repeatable: same name is any-of, different names all must match)")
	fl.StringVar(&f.created, "created", "", "only tasks created in this date range: YYYY-MM-DD, or start..end with either side open")
	fl.StringVar(&f.closed, "closed", "", "only tasks closed in this date range (tasks with no Closed date are excluded)")
	return f
}

// check rejects values that could only match nothing: a typo deserves an
// error, not an empty list.
func (f *filter) check(d *db) error {
	if err := errors.Join(oneOf("type", f.typ, d.types), d.checkPriority(f.priority)); err != nil {
		return err
	}
	if f.parent != "" {
		if _, err := d.task(f.parent); err != nil {
			return err
		}
	}
	if err := d.checkFieldFilter(f.fields); err != nil {
		return err
	}
	var err error
	if f.createdRange, err = parseRange("-created", f.created); err != nil {
		return err
	}
	if f.closedRange, err = parseRange("-closed", f.closed); err != nil {
		return err
	}
	return nil
}

func (f *filter) match(t record) bool {
	return (f.typ == "" || t.typ() == f.typ) &&
		(f.parent == "" || t.parent() == f.parent) &&
		(f.priority == "" || t.priority() == f.priority) &&
		(f.q == "" || containsFold(t.title()+"\n"+t.description(), f.q)) &&
		!slices.ContainsFunc(f.labels, func(l string) bool { return !slices.Contains(t.labels(), l) }) &&
		f.fields.match(t) &&
		f.createdRange.has(t, "Created") &&
		f.closedRange.has(t, "Closed")
}

// containsFold reports whether s holds substr, ignoring case. Go's
// strings.ContainsFold isn't a thing, so lowercase both.
func containsFold(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// fieldFilter is -f's Name=value list. Values under one name are alternatives
// (any matches), across names all must match.
type fieldFilter []field

func (ff *fieldFilter) String() string { return "" }
func (ff *fieldFilter) Set(v string) error {
	name, value, _ := strings.Cut(v, "=")
	*ff = append(*ff, field{name: name, value: value})
	return nil
}

// match reports whether t satisfies every field constraint. Repeating one
// name is any-of (an OR); different names all must match.
func (ff fieldFilter) match(t record) bool {
	byName := map[string][]string{}
	for _, want := range ff {
		byName[want.name] = append(byName[want.name], want.value)
	}
	for name, values := range byName {
		have := t.all(name)
		if !slices.ContainsFunc(values, func(v string) bool { return slices.Contains(have, v) }) {
			return false
		}
	}
	return true
}

// parseRange turns a "", "date", or "start..end" flag into an inclusive range.
// The end is stored as the next day, so a whole day matches without a time.
func parseRange(flag, v string) (dateRange, error) {
	if v == "" {
		return dateRange{}, nil
	}
	start, end, found := strings.Cut(v, "..")
	if !found {
		end = start
	}
	var r dateRange
	if start != "" {
		at, err := time.ParseInLocation(time.DateOnly, start, time.Local)
		if err != nil {
			return r, fmt.Errorf("%s: want YYYY-MM-DD or start..end, got %q", flag, v)
		}
		r.from = at
	}
	if end != "" {
		at, err := time.ParseInLocation(time.DateOnly, end, time.Local)
		if err != nil {
			return r, fmt.Errorf("%s: want YYYY-MM-DD or start..end, got %q", flag, v)
		}
		r.until = at.AddDate(0, 0, 1)
	}
	return r, nil
}

// dateRange is a [from, until) window; zero bounds are open.
type dateRange struct{ from, until time.Time }

func (r dateRange) open() bool { return r.from.IsZero() && r.until.IsZero() }

// has reports whether t's named date field falls in the range. An open range
// matches anything; a bounded one excludes a task missing that date.
func (r dateRange) has(t record, name string) bool {
	if r.open() {
		return true
	}
	at := recDate(t, name)
	if at.IsZero() {
		return false
	}
	return (r.from.IsZero() || !at.Before(r.from)) && (r.until.IsZero() || at.Before(r.until))
}

func cmdShow(d *db, args []string, out io.Writer) error {
	fl := newFlags("show")
	raw := fl.Bool("rec", false, "print the raw recutils record")
	pos := parseInterspersed(fl, args)
	if len(pos) != 1 {
		return errUsage
	}
	id := pos[0]
	t, err := d.task(id)
	archived := false
	if err != nil {
		// A closed task may have been archived out of tasks.rec. Show it from
		// the archive, read-only, marked as such, rather than as if it never was.
		if view, verr := d.archivedView(); verr != nil {
			return verr
		} else if view != nil {
			if t, err = view.task(id); err == nil {
				d, archived = view, true
			}
		}
		if err != nil {
			return fmt.Errorf("no task %q", id)
		}
	}
	if *raw {
		printRecords(out, []record{t})
		return nil
	}

	title := t.title()
	if archived {
		title += " (archived)"
	}
	fmt.Fprintf(out, "%s  %s\n", id, title)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, f := range []struct{ label, value string }{
		{"Status:", t.status()},
		{"Type:", t.typ()},
		{"Priority:", t.priority()},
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
	if notes := t.notes(); len(notes) > 0 {
		fmt.Fprintf(out, "\nNotes:\n")
		printLines(out, notes)
	}
	return nil
}

func cmdNext(d *db, args []string, out io.Writer) error {
	fl := newFlags("next")
	raw := fl.Bool("rec", false, "print raw recutils records")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return errUsage
	}
	ready := d.ready()
	if *raw {
		printRecords(out, ready)
		return nil
	}
	return printTasks(out, ready)
}

// ready lists tasks that can be worked on now. A task with open children
// is a container, not work, so it waits for its children.
func (d *db) ready() []record {
	ready := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		return d.isClosed(t.status()) ||
			len(d.openBlockers(t)) > 0 ||
			slices.ContainsFunc(d.from("Parent", t.id()), d.isOpen)
	})
	// Furthest along first: work already started outranks work not begun,
	// whatever its priority. Stable, so creation order breaks ties.
	slices.SortStableFunc(ready, func(a, b record) int {
		return cmp.Or(d.rank(b.status())-d.rank(a.status()), d.urgency(a)-d.urgency(b))
	})
	return ready
}

func cmdLink(d *db, args []string, _ io.Writer) error {
	from, rel, to, err := parseLink(d, "link", args)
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

	if rel == "Parent" {
		return d.change(from, source.with(rel, to))
	}
	return d.change(from, source.plus(rel, to))
}

func cmdMv(d *db, args []string, _ io.Writer) error {
	if args = positional("mv", args); len(args) != 2 {
		return errUsage
	}
	return d.move(args[0], args[1], "")
}

// cmdStart and cmdClose are mv to the status a workflow step means, so an
// agent needn't learn this schema's status names to follow it.
func cmdStart(d *db, args []string, _ io.Writer) error {
	if args = positional("start", args); len(args) != 1 {
		return errUsage
	}
	if d.closed < 2 {
		return fmt.Errorf("this schema has no status between %s and the closed ones, so there's nothing to start; ptah close <id> when it's done", d.statuses[0])
	}
	return d.move(args[0], d.statuses[1], "")
}

func cmdClose(d *db, args []string, _ io.Writer) error {
	if args = positional("close", args); len(args) == 0 {
		return errUsage
	}
	return d.move(args[0], d.statuses[d.closed], strings.Join(args[1:], " "))
}

// move warns rather than refuses when starting blocked work: next is
// advice, not a workflow gate. Closing a blocked task needs no warning. A
// note lands in the same write as the status.
func (d *db) move(id, status, note string) error {
	t, err := d.task(id)
	if err != nil {
		return err
	}
	next := t.with("Status", status)
	if note != "" {
		next = next.plus("Note", newNote(note))
	}
	if err := d.change(id, next); err != nil {
		return err
	}
	if open := d.openBlockers(t); status != d.statuses[0] && !d.isClosed(status) && len(open) > 0 {
		fmt.Fprintf(os.Stderr, "ptah: warning: %s is still blocked by %s\n", id, strings.Join(open, ", "))
	}
	return nil
}

// cmdSet is edit for scripts and agents. An empty -t, -P, -d or -f value
// clears it; Status has mv, and relations have link and unlink.
func cmdSet(d *db, args []string, _ io.Writer) error {
	fl := newFlags("set")
	fl.String("t", "", choices("type", strings.Join(d.types, ", "))+"; empty clears it")
	fl.String("P", "", choices("priority", d.priorityValues())+"; empty clears it")
	fl.String("d", "", "description; empty clears it")
	var add, drop listFlag
	fl.Var(&add, "l", "add a label (repeatable)")
	fl.Var(&drop, "L", "remove a label (repeatable)")
	var extra listFlag
	fl.Var(&extra, "f", "Name=value for a field you added to tasks.rec's schema (repeatable); an empty value clears it")
	pos := parseInterspersed(fl, args)
	if len(pos) == 0 || len(pos) == 1 && fl.NFlag() == 0 {
		return errUsage
	}
	id, title := pos[0], strings.Join(pos[1:], " ")
	t, err := d.task(id)
	if err != nil {
		return err
	}

	next := t
	if title != "" {
		next = next.with("Title", title)
	}
	userFields, err := d.userFields(extra)
	if err != nil {
		return err
	}
	for _, f := range userFields {
		next = next.with(f.name, f.value)
	}
	var errs []error
	fl.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "t":
			next = next.with("Type", f.Value.String())
		case "P":
			next = next.with("Priority", f.Value.String())
		case "d":
			next = next.with("Description", f.Value.String())
		}
	})
	for _, l := range drop {
		if !slices.Contains(t.labels(), l) {
			errs = append(errs, fmt.Errorf("%s has no label %q", id, l))
		}
	}
	for _, l := range drop {
		next = next.without("Label", l)
	}
	for _, l := range add {
		if !slices.Contains(next.labels(), l) {
			next = next.plus("Label", l)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return d.explainWrite(d.change(id, next), userFields)
}

// cmdNote appends rather than edits, so a later session finds the history,
// and two branches' notes merge as a set instead of conflicting the way
// Description does.
func cmdNote(d *db, args []string, _ io.Writer) error {
	if args = positional("note", args); len(args) < 2 {
		return errUsage
	}
	id, text := args[0], strings.Join(args[1:], " ")
	t, err := d.task(id)
	if err != nil {
		return err
	}
	return d.change(id, t.plus("Note", newNote(text)))
}

// cmdRm leaves children in place, parentless, unless -r asks for the whole
// subtree; that path lists what goes and asks first.
func cmdRm(d *db, args []string, out io.Writer) error {
	fl := newFlags("rm")
	recursive := fl.Bool("r", false, "also delete children, recursively, after confirmation")
	fl.Parse(args)
	if fl.NArg() != 1 {
		return errUsage
	}
	id := fl.Arg(0)
	if _, err := d.task(id); err != nil {
		return err
	}

	selected := func(d *db) []string {
		if *recursive {
			return d.subtree(id)
		}
		return []string{id}
	}
	doomed := selected(d)
	if len(doomed) > 1 {
		if err := printTasks(os.Stderr, d.lookup(doomed)); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Delete these %d tasks? [y/N] ", len(doomed))
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("rm cancelled")
		}
	}

	unlock, err := lockDB()
	if err != nil {
		return err
	}
	defer unlock()
	if d, err = loadDB(d.path); err != nil {
		return err
	}
	if _, err := d.task(id); err != nil {
		return err
	}
	if !slices.Equal(selected(d), doomed) {
		return errors.New("tasks changed while you were confirming; run rm again")
	}

	return d.apply(d.removeSteps(doomed), out)
}

// cmdUnlink doesn't require the target to exist, so it can repair a
// reference left dangling by a merge.
func cmdUnlink(d *db, args []string, _ io.Writer) error {
	from, rel, to, err := parseLink(d, "unlink", args)
	if err != nil {
		return err
	}
	owner, _ := d.task(from)
	other := to
	if target, err := d.task(to); !slices.Contains(owner.all(rel), to) && rel == "Related" && err == nil {
		owner, other = target, from
	}
	if !slices.Contains(owner.all(rel), other) {
		return fmt.Errorf("%s has no %s link to %s", from, rel, to)
	}
	return d.change(owner.id(), owner.without(rel, other))
}

// parseLink accepts relation names in any case, with or without hyphens:
// parent, blocked-by, BlockedBy.
func parseLink(d *db, cmd string, args []string) (from, rel, to string, err error) {
	if args = positional(cmd, args); len(args) != 3 {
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

// printRecords writes tasks in recutils format, for scripts: unlike the
// tables, an empty field can't shift the columns.
func printRecords(out io.Writer, tasks []record) {
	for i, t := range tasks {
		if i > 0 {
			fmt.Fprintln(out)
		}
		fmt.Fprint(out, t)
	}
}

// printTasks leaves out the priority column when no task has one, so
// projects that don't use priorities don't pay for it.
func printTasks(out io.Writer, tasks []record) error {
	prioritized := slices.ContainsFunc(tasks, func(t record) bool { return t.priority() != "" })
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, t := range tasks {
		cols := []string{t.id(), t.status(), t.priority(), t.typ(), t.title()}
		if !prioritized {
			cols = slices.Delete(cols, 2, 3)
		}
		fmt.Fprintln(w, strings.Join(cols, "\t"))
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
