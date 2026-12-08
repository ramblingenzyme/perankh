package main

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Views of the task graph. tree reads it as goals and what they need, in
// text; graph hands it to graphviz, with Parent as nesting and BlockedBy as
// arrows so the two kinds of edge never look alike.

// cmdTree prints work as goals and what they need. Roots are tasks nothing
// waits on; under each, its children, then its open blockers marked
// "needs", recursively, so the deepest lines are where to start.
func cmdTree(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("tree", flag.ExitOnError)
	all := fl.Bool("a", false, "include closed tasks")
	pos := parseInterspersed(fl, args)
	if len(pos) > 1 {
		return errUsage
	}
	tp := d.newTreePrinter(out, d.visible(*all))

	if len(pos) == 1 {
		t, err := d.task(pos[0])
		if err != nil {
			return err
		}
		tp.print(t)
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
		tp.print(r)
	}
	// Tasks only reachable through a cycle a merge left have no root; show
	// them rather than drop them.
	for _, t := range d.tasks {
		if tp.shown(t.id()) && !tp.printed[t.id()] && !slices.ContainsFunc(unlinked, func(u record) bool { return u.id() == t.id() }) {
			tp.print(t)
		}
	}
	// Open tasks with no dependencies are ready by definition: no marker.
	if len(unlinked) > 0 {
		d.sortByStatusPriority(unlinked)
		fmt.Fprintln(out, "\nNo dependencies:")
		for _, t := range unlinked {
			fmt.Fprintf(out, "  %s  %s\n", t.title(), d.meta(t))
		}
	}
	return nil
}

// treePrinter draws goal trees, for tree and prime. A task reached twice
// prints once in full, then as "(above)".
type treePrinter struct {
	d       *db
	out     io.Writer
	shown   func(id string) bool
	ready   map[string]bool
	printed map[string]bool
}

func (d *db) newTreePrinter(out io.Writer, shown func(id string) bool) *treePrinter {
	ready := map[string]bool{}
	for _, t := range d.ready() {
		ready[t.id()] = true
	}
	return &treePrinter{d, out, shown, ready, map[string]bool{}}
}

func (tp *treePrinter) shownOnly(ids []string) []record {
	return tp.d.lookup(slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !tp.shown(id) }))
}

func (tp *treePrinter) kids(t record) []record { return tp.shownOnly(tp.d.from("Parent", t.id())) }

func (tp *treePrinter) waiters(t record) []record {
	return tp.shownOnly(tp.d.from("BlockedBy", t.id()))
}

func (tp *treePrinter) print(root record) { tp.walk(root, "", "", "", "") }

func (tp *treePrinter) walk(t record, prefix, branch, rest, rel string) {
	d := tp.d
	if tp.printed[t.id()] {
		fmt.Fprintf(tp.out, "%s%s%s%s (above)\n", prefix, branch, rel, t.id())
		return
	}
	tp.printed[t.id()] = true
	line := t.title() + "  " + d.meta(t)
	if tp.ready[t.id()] {
		line += "  ← ready"
	}
	fmt.Fprintln(tp.out, prefix+branch+rel+line)

	kids := tp.kids(t)
	needs := slices.DeleteFunc(tp.shownOnly(t.blockedBy()), func(b record) bool { return b.parent() == t.id() })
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
		if i == n-1 {
			tp.walk(k, prefix+rest, "└─ ", "   ", rel)
		} else {
			tp.walk(k, prefix+rest, "├─ ", "│  ", rel)
		}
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
			if !slices.Contains(seen, u.id()) {
				seen = append(seen, u.id())
			}
		}
	}
	return roots
}

// meta is a task's ID and state, for views that lead with the title.
func (d *db) meta(t record) string {
	parts := []string{t.id(), t.status()}
	for _, v := range []string{t.priority(), t.typ()} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " · ")
}

// cmdGraph prints the task graph as graphviz DOT, for dot -Tsvg. Blockers
// are arrows, flowing left to right like a plan; Parent is drawn as nesting,
// so the two kinds of edge never look alike. Colour carries state: the
// green-bordered tasks are ptah next's.
func cmdGraph(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("graph", flag.ExitOnError)
	all := fl.Bool("a", false, "include closed tasks")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return errUsage
	}
	shown := d.visible(*all)
	ready := map[string]bool{}
	for _, t := range d.ready() {
		ready[t.id()] = true
	}

	fmt.Fprint(out, `digraph tasks {
  rankdir=LR; nodesep=0.25; ranksep=0.6; pack=true; packmode="array_u";
  fontname="Helvetica"; fontsize=10; fontcolor="#6b7280"; labelloc=b;
  label="arrow: blocker → blocked task    green border: ready (ptah next)    red border: blocked    blue: in progress    box: parent and its subtree";
  node [shape=box, style="rounded,filled", fillcolor=white, color="#9ca3af", fontname="Helvetica", fontsize=11, margin="0.15,0.08"];
  edge [color="#4b5563", arrowsize=0.7];
`)
	var emit func(t record, indent string)
	emit = func(t record, indent string) {
		var kids []record
		for _, k := range d.lookup(d.from("Parent", t.id())) {
			if shown(k.id()) {
				kids = append(kids, k)
			}
		}
		if len(kids) == 0 {
			fmt.Fprintf(out, "%s%s\n", indent, d.dotNode(t, ready))
			return
		}
		fmt.Fprintf(out, "%ssubgraph %s {\n", indent, dotID("cluster_"+t.id()))
		fmt.Fprintf(out, "%s  style=\"rounded,filled\"; fillcolor=\"#f3f4f6\"; color=\"#d1d5db\"; label=\"\";\n", indent)
		fmt.Fprintf(out, "%s  %s\n", indent, d.dotNode(t, ready))
		for _, k := range kids {
			emit(k, indent+"  ")
		}
		fmt.Fprintf(out, "%s}\n", indent)
	}
	// Roots only: emit nests the rest. A task whose parent is hidden or
	// missing is a root here. Linked roots go first: dot packs components in
	// input order, and the chains are what the reader came for.
	roots := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		return !shown(t.id()) || shown(t.parent())
	})
	unlinked := func(t record) bool {
		return len(d.linkedFrom(t.id())) == 0 && len(t.blockedBy()) == 0 && len(t.related()) == 0
	}
	slices.SortStableFunc(roots, func(a, b record) int {
		return cmp.Compare(boolInt(unlinked(a)), boolInt(unlinked(b)))
	})
	for _, t := range roots {
		emit(t, "  ")
	}
	for _, t := range d.tasks {
		if !shown(t.id()) {
			continue
		}
		for _, b := range t.blockedBy() {
			if shown(b) {
				fmt.Fprintf(out, "  %s -> %s;\n", dotID(b), dotID(t.id()))
			}
		}
		for _, r := range t.related() {
			if shown(r) {
				fmt.Fprintf(out, "  %s -> %s [style=dotted, dir=none, constraint=false];\n", dotID(t.id()), dotID(r))
			}
		}
	}
	fmt.Fprintln(out, "}")
	return nil
}

// dotNode is one task as a node: title first, since that's what a reader
// scans for, then the ID and state small underneath.
func (d *db) dotNode(t record, ready map[string]bool) string {
	var title []string
	for _, l := range wrap(t.title(), 32, 3) {
		title = append(title, htmlEscape(l))
	}
	label := fmt.Sprintf(`<<b>%s</b><br/><font point-size="9" color="#6b7280">%s</font>>`,
		strings.Join(title, "<br/>"), htmlEscape(d.meta(t)))

	attrs := ""
	switch {
	case d.isClosed(t.status()):
		attrs = `, fillcolor="#f3f4f6", fontcolor="#9ca3af", color="#d1d5db"`
	case len(d.openBlockers(t)) > 0:
		attrs = `, color="#dc2626", penwidth=1.5`
	case ready[t.id()]:
		attrs = `, color="#16a34a", penwidth=2`
	}
	if !d.isClosed(t.status()) && t.status() != d.statuses[0] {
		attrs += `, fillcolor="#dbeafe"`
	}
	return fmt.Sprintf("%s [label=%s%s];", dotID(t.id()), label, attrs)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func dotID(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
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
