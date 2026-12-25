package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ramblingenzyme/perankh/internal/cli"
)

// Views of the task graph. tree reads it as goals and what they need, in
// text; graph hands it to graphviz, with Parent as nesting and BlockedBy as
// arrows so the two kinds of edge never look alike.

// cmdTree prints work as goals and what they need. Roots are tasks nothing
// waits on; under each, its children, then its open blockers marked
// "needs", recursively, so the deepest lines are where to start. ID and state
// sit in ls's columns, left of the branches, so a title's position means depth.
func cmdTree(d *db, args []string, out io.Writer) error {
	fl := newFlags("tree")
	all := fl.Bool("a", false, "include closed tasks")
	pos := parseInterspersed(fl, args)
	if len(pos) > 1 {
		return cli.ErrUsage
	}
	tp := d.newTreePrinter(d.visible(*all))

	if len(pos) == 1 {
		t, err := d.task(pos[0])
		if err != nil {
			return err
		}
		tp.add(t)
		tp.print(out, gutter(tp.tasks()))
		return nil
	}

	var roots, unlinked []record
	for _, t := range d.tasks {
		switch {
		case !tp.shown(t.id()) || tp.shown(t.parent()) || len(tp.waiters(t)) > 0:
		case len(tp.kids(t)) == 0 && len(tp.shownOnly(t.blockedBy())) == 0:
			unlinked = append(unlinked, t)
		default:
			roots = append(roots, t)
		}
	}
	d.sortByStatusPriority(roots)
	for _, r := range roots {
		tp.add(r)
	}
	// Tasks only reachable through a cycle a merge left have no root; show
	// them rather than drop them.
	for _, t := range d.tasks {
		if tp.shown(t.id()) && !tp.added[t.id()] && !slices.ContainsFunc(unlinked, func(u record) bool { return u.id() == t.id() }) {
			tp.add(t)
		}
	}
	columns := gutter(slices.Concat(tp.tasks(), unlinked))
	tp.print(out, columns)
	// Open tasks with no dependencies are ready by definition: no marker.
	if len(unlinked) > 0 {
		d.sortByStatusPriority(unlinked)
		fmt.Fprintln(out, "\nStandalone:")
		for _, t := range unlinked {
			fmt.Fprintln(out, columns(t)+t.title())
		}
	}
	return nil
}

// treePrinter draws goal trees, for tree and prime. A task reached twice
// prints once in full, then as "(above)". It collects lines before printing
// any, because the columns are as wide as the widest task drawn.
type treePrinter struct {
	d     *db
	shown func(id string) bool
	ready map[string]bool
	added map[string]bool
	lines []treeLine
}

type treeLine struct {
	task   record
	text   string // branches, title and any marker
	repeat bool
}

func (d *db) newTreePrinter(shown func(id string) bool) *treePrinter {
	ready := map[string]bool{}
	for _, t := range d.ready() {
		ready[t.id()] = true
	}
	return &treePrinter{d: d, shown: shown, ready: ready, added: map[string]bool{}}
}

func (tp *treePrinter) shownOnly(ids []string) []record {
	return tp.d.lookup(where(ids, tp.shown))
}

func (tp *treePrinter) kids(t record) []record { return tp.shownOnly(tp.d.from("Parent", t.id())) }

func (tp *treePrinter) waiters(t record) []record {
	return tp.shownOnly(tp.d.from("BlockedBy", t.id()))
}

// add draws the tree under root, below any added before it.
func (tp *treePrinter) add(root record) { tp.walk(root, "", "") }

func (tp *treePrinter) tasks() []record {
	var ts []record
	for _, l := range tp.lines {
		ts = append(ts, l.task)
	}
	return ts
}

func (tp *treePrinter) print(out io.Writer, columns func(record) string) {
	for _, l := range tp.lines {
		left := columns(l.task)
		if l.repeat {
			left = fmt.Sprintf("%-*s", utf8.RuneCountInString(left), l.task.id())
		}
		fmt.Fprintln(out, left+l.text)
	}
}

// walk adds t after lead, and what's under it after indent.
func (tp *treePrinter) walk(t record, lead, indent string) {
	d := tp.d
	text := lead + t.title()
	if tp.added[t.id()] {
		tp.lines = append(tp.lines, treeLine{t, text + " (above)", true})
		return
	}
	tp.added[t.id()] = true
	if tp.ready[t.id()] {
		text += "  ← ready"
	}
	tp.lines = append(tp.lines, treeLine{t, text, false})

	kids := tp.kids(t)
	needs := where(tp.shownOnly(t.blockedBy()), func(b record) bool { return b.parent() != t.id() })
	d.sortByStatusPriority(kids)
	d.sortByStatusPriority(needs)
	// A child its siblings wait on goes first, so it prints in full in its
	// own place rather than under the sibling.
	waitedOn := func(k record) bool {
		return slices.ContainsFunc(kids, func(s record) bool { return slices.Contains(s.blockedBy(), k.id()) })
	}
	slices.SortStableFunc(kids, func(a, b record) int { return boolInt(waitedOn(b)) - boolInt(waitedOn(a)) })
	n := len(kids) + len(needs)
	for i, k := range slices.Concat(kids, needs) {
		rel := ""
		if i >= len(kids) {
			rel = "needs  "
		}
		branch, under := "├─ ", "│  "
		if i == n-1 {
			branch, under = "└─ ", "   "
		}
		tp.walk(k, indent+branch+rel, indent+under)
	}
}

// goals returns the roots above t: up through parents and through the tasks
// waiting on it, to tasks with neither. They're what t is ultimately for.
func (tp *treePrinter) goals(t record) []record {
	seen := []string{t.id()}
	var roots []record
	for i := 0; i < len(seen); i++ {
		cur, _ := tp.d.task(seen[i])
		up := tp.waiters(cur)
		if p, err := tp.d.task(cur.parent()); err == nil && tp.shown(p.id()) {
			up = append(up, p)
		}
		if len(up) == 0 {
			roots = append(roots, cur)
		}
		for _, u := range up {
			seen = union(seen, u.id())
		}
	}
	return roots
}

// meta is a task's ID and state, for views that lead with the title.
func (d *db) meta(t record) string {
	return dotted(t.id(), t.status(), t.priority(), t.typ())
}

// dotted joins the parts that aren't empty.
func dotted(parts ...string) string {
	return strings.Join(where(parts, func(p string) bool { return p != "" }), " · ")
}

// visible keeps open tasks and, so the hierarchy keeps its shape, closed
// ones with an open descendant. all keeps everything that exists.
func (d *db) visible(all bool) func(id string) bool {
	return func(id string) bool {
		if !d.has(id) {
			return false
		}
		return all || slices.ContainsFunc(d.subtree(id), d.isOpen)
	}
}
