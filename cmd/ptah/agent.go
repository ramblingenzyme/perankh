package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// cmdOnboard prints the steps to set a repository up with ptah, for an agent
// asked to do it. It prints rather than edits, so the user sees each change
// to their agent files, and lives in the binary so the steps match the ptah
// installed. The structure comes from a conversation with the user, not a
// bulk import: a pile of imported TODOs is a backlog, not a plan.
func cmdOnboard(_ *db, args []string, out io.Writer) error {
	if len(positional("onboard", args)) > 0 {
		return errUsage
	}
	first := "Create the task database in the repository root: ptah init"
	if path, err := findDB(); err == nil {
		first = "Skip: the task database already exists at " + path
	}
	fmt.Fprintf(out, `# Setting up ptah in this repository

ptah gives a project's work structure: goals, how they break down, what waits
on what, and what matters most. People and agents both read and keep it.

1. %s
2. Have agents load where things stand at session start. Show the user the
   change before making it.
   - Claude Code: add this SessionStart hook to .claude/settings.json,
     keeping any hooks already there:
     {"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "ptah prime"}]}]}}
   - Other agents: add this line to AGENTS.md:
     Run `+"`ptah prime`"+` before starting work.
3. Commit tasks.rec with the code it describes, and tasks-archive.rec too
   once ptah archive creates it. When a merge conflicts in tasks.rec, run
   ptah fix -write rather than resolving it by hand; a conflict in
   tasks-archive.rec is resolved by hand.
4. Ask the user what they're working towards, and build the first goals with
   them: a task per goal, broken down with -p, ordered with -b, ranked with
   -P. Show the result with ptah tree and adjust until it matches how they see
   the work. Bring in existing TODOs or issues only if the user asks.
`, first)
	return nil
}

// cmdPrime prints what a session needs to start from where things stand:
// how to keep ptah's structure in step with the work, the work in progress
// with its notes, and the goals that work belongs to. It shows context, not
// a queue: the user directs the work. It is the one place the agent
// guidance is written down, so a SessionStart hook or a line in AGENTS.md
// points at it instead of copying it.
func cmdPrime(d *db, args []string, out io.Writer) error {
	if len(positional("prime", args)) > 0 {
		return errUsage
	}
	fmt.Fprint(out, d.workflow())

	started := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		return t.status() == d.statuses[0] || d.isClosed(t.status())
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

	fmt.Fprintln(out, "\n# Where current work fits (ptah tree shows every goal)")
	if len(started) == 0 {
		fmt.Fprintln(out, "(none)")
		return nil
	}
	tp := d.newTreePrinter(out, d.visible(false))
	tp.ready = nil // context, not suggestions: ptah tree marks what's ready
	var goals []record
	for _, t := range shown {
		gs := tp.goals(t)
		if len(gs) == 0 { // only reachable through a cycle: show the task itself
			gs = []record{t}
		}
		for _, g := range gs {
			if !slices.ContainsFunc(goals, func(x record) bool { return x.id() == g.id() }) {
				goals = append(goals, g)
			}
		}
	}
	d.sortByStatusPriority(goals)
	for _, g := range goals {
		tp.print(g)
	}
	return nil
}

// workflow names this schema's statuses and priorities, so it stays true
// when a project renames them.
func (d *db) workflow() string {
	var b strings.Builder
	b.WriteString("# Tasks: tracked in ptah\n\n")
	b.WriteString("ptah holds this project's goals, their breakdown, blockers and priorities. ")
	b.WriteString("The user directs the work; keep ptah matching it.\n\n")

	if d.closed > 1 {
		fmt.Fprintf(&b, "- Starting a task: ptah start <id> (to %s)\n", d.statuses[1])
	}
	fmt.Fprintf(&b, "- Finished: ptah close <id> [note] (to %s)", d.statuses[d.closed])
	dropped := d.statuses[d.closed+1:]
	if len(dropped) > 0 {
		fmt.Fprintf(&b, ". Dropped: ptah mv <id> %s, then ptah note <id> why", strings.Join(dropped, "|"))
	}
	b.WriteString("\n- A request bigger than one sitting: offer to split it into tasks; add them once the user agrees\n")
	prio := ""
	switch r := d.prange; {
	case r != nil:
		prio = fmt.Sprintf("-P %d-%d ", r.min, r.max)
	case d.priority != nil:
		prio = fmt.Sprintf("-P %s ", strings.Join(d.priority, "|"))
	}
	fmt.Fprintf(&b, "- Planning: write the plan into ptah, not just the chat: ptah add %s[-p parent] [-b blocker]... title, then ptah tree to show it\n", prio)
	urgent := ""
	if r := d.prange; r != nil {
		urgent = fmt.Sprintf(" (%d is most urgent)", r.urgent)
	}
	fmt.Fprintf(&b, "- Set priority%s and blockers when adding: unset priority sorts last, and a missing blocker makes ptah next offer work that can't start\n", urgent)
	b.WriteString("- A task turns out to wait on another: ptah link <id> blocked-by <id>\n")
	b.WriteString("- Leave what the next session needs (decisions, dead ends, why it's stuck): ptah note <id> text\n")
	b.WriteString("- Don't pick up tasks unasked; when the user asks what's next, use ptah next and ptah tree\n")
	b.WriteString("- Change fields with ptah set, never by editing tasks.rec, which skips ptah's checks\n")
	if len(dropped) > 0 {
		fmt.Fprintf(&b, "- Don't rm or archive unless asked; close the task, or mv it to %s\n", strings.Join(dropped, "|"))
	} else {
		b.WriteString("- Don't rm or archive unless asked; close the task instead\n")
	}
	b.WriteString("- More: ptah show <id>; ptah lists commands, ptah <command> -h gives flags; -rec on show, ls and next prints parseable records\n")
	return b.String()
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
	fmt.Fprintf(out, "%s  %s\n", t.title(), d.meta(t))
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
