package main

import (
	_ "embed"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/cli"
)

//go:embed prime.tmpl
var primeText string

//go:embed onboard.tmpl
var onboardText string

// cmdOnboard prints the steps to set a repository up with ptah, for an agent
// asked to do it. It prints rather than edits, so the user sees each change
// to their agent files, and lives in the binary so the steps match the ptah
// installed. The structure comes from a conversation with the user, not a
// bulk import: a pile of imported TODOs is a backlog, not a plan.
func cmdOnboard(_ *db, _ []string, out io.Writer) error {
	path, _ := findDB()
	return cli.Render(out, onboardText, path)
}

// cmdPrime prints what a session needs to start from where things stand:
// how to keep ptah's structure in step with the work, the work in progress
// with its notes, and the goals that work belongs to. It shows context, not
// a queue: the user directs the work. It is the one place the agent
// guidance is written down, so a SessionStart hook or a line in AGENTS.md
// points at it instead of copying it.
func cmdPrime(d *db, _ []string, out io.Writer) error {
	if err := cli.Render(out, primeText, d.workflow()); err != nil {
		return err
	}

	started := where(d.tasks, func(t record) bool {
		return t.status() != d.statuses[0] && !d.isClosed(t.status())
	})
	d.sortByStatusPriority(started)
	shown := started[:min(len(started), primeTasks)]
	fmt.Fprintln(out, "\n# In progress, with notes (ptah show <id> for the rest)")
	if len(started) == 0 {
		fmt.Fprintln(out, "(none)")
	}
	for _, t := range shown {
		d.printBrief(out, t)
	}
	if hidden := len(started) - len(shown); hidden > 0 {
		fmt.Fprintf(out, "(%d more in progress: ptah ls)\n", hidden)
	}

	fmt.Fprintln(out, "\n# Where current work fits (ptah ls shows every goal)")
	if len(started) == 0 {
		fmt.Fprintln(out, "(none)")
		return nil
	}
	tp := d.newTreePrinter(d.visible(false))
	tp.ready = nil // context, not suggestions: ptah ls marks what's ready
	var ids []string
	for _, t := range shown {
		gs := tp.goals(t)
		if len(gs) == 0 { // only reachable through a cycle: show the task itself
			gs = []record{t}
		}
		for _, g := range gs {
			ids = union(ids, g.id())
		}
	}
	goals := d.lookup(ids)
	d.sortByStatusPriority(goals)
	for _, g := range goals {
		tp.add(g)
	}
	tp.print(out)
	return nil
}

// workflow is this schema's statuses and priorities, so prime stays true
// when a project renames them.
func (d *db) workflow() map[string]string {
	w := map[string]string{
		"done":     d.statuses[d.closed],
		"dropped":  strings.Join(d.statuses[d.closed+1:], "|"),
		"priority": strings.Join(d.priority, "|"),
	}
	if d.closed > 1 {
		w["start"] = d.statuses[1]
	}
	if r := d.prange; r != nil {
		w["priority"] = fmt.Sprintf("%d-%d", r.min, r.max)
		w["urgent"] = fmt.Sprint(r.urgent)
	}
	return w
}

// prime runs at every session start, so it shows the work at hand, not all
// of it: the most urgent started tasks, each with its description's first
// line and latest notes. Three notes reach back past the last session's
// end; five tasks is more than one person juggles at once.
const (
	primeTasks = 5
	primeNotes = 3
)

// printBrief writes a task as one line, then its description's first line
// and latest notes indented: what a session needs to resume it, pointing at
// ptah show for the rest.
func (d *db) printBrief(out io.Writer, t record) {
	state := where([]string{t.id(), t.status(), t.priority(), t.typ()}, func(s string) bool { return s != "" })
	fmt.Fprintf(out, "%s  %s\n", t.title(), strings.Join(state, " · "))
	desc, rest, _ := strings.Cut(t.description(), "\n")
	notes := t.notes()
	recent := notes[max(0, len(notes)-primeNotes):]
	for _, l := range slices.Concat([]string{desc}, recent) {
		if l != "" {
			fmt.Fprintln(out, "  "+l)
		}
	}
	if rest != "" || len(recent) < len(notes) {
		fmt.Fprintf(out, "  (more: ptah show %s)\n", t.id())
	}
}
