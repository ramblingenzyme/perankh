package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/cli"
)

// cmdGraph prints the task graph as graphviz DOT, for dot -Tsvg. Blockers
// are arrows, flowing left to right like a plan; Parent is drawn as nesting,
// so the two kinds of edge never look alike. Colour carries state: the
// green-bordered tasks are ptah next's.
func cmdGraph(d *db, args []string, out io.Writer) error {
	fl := newFlags("graph")
	all := fl.Bool("a", false, "include closed tasks")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return cli.ErrUsage
	}
	shown := d.visible(*all)
	tp := d.newTreePrinter(out, shown)

	fmt.Fprint(out, `digraph tasks {
  rankdir=LR; nodesep=0.25; ranksep=0.6; pack=true; packmode="array_u";
  fontname="Helvetica"; fontsize=10; fontcolor="#6b7280"; labelloc=b;
  label="arrow: blocker → blocked task    green border: ready (ptah next)    red border: blocked    blue: in progress    box: parent and its subtree";
  node [shape=box, style="rounded,filled", fillcolor=white, color="#9ca3af", fontname="Helvetica", fontsize=11, margin="0.15,0.08"];
  edge [color="#4b5563", arrowsize=0.7];
`)
	var emit func(t record, indent string)
	emit = func(t record, indent string) {
		kids := tp.kids(t)
		if len(kids) == 0 {
			fmt.Fprintf(out, "%s%s\n", indent, d.dotNode(t, tp.ready))
			return
		}
		fmt.Fprintf(out, "%ssubgraph %s {\n", indent, dotID("cluster_"+t.id()))
		fmt.Fprintf(out, "%s  style=\"rounded,filled\"; fillcolor=\"#f3f4f6\"; color=\"#d1d5db\"; label=\"\";\n", indent)
		fmt.Fprintf(out, "%s  %s\n", indent, d.dotNode(t, tp.ready))
		for _, k := range kids {
			emit(k, indent+"  ")
		}
		fmt.Fprintf(out, "%s}\n", indent)
	}
	// Roots only: emit nests the rest. A task whose parent is hidden or
	// missing is a root here. Linked roots go first: dot packs components in
	// input order, and the chains are what the reader came for.
	roots := where(d.tasks, func(t record) bool {
		return shown(t.id()) && !shown(t.parent())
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

func dotID(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s) + `"`
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
