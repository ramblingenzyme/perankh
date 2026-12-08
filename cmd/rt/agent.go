package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// cmdOnboard prints the steps to set a repository up with rt, for an agent
// asked to do it. It prints rather than edits, so the user sees each change
// to their agent files, and lives in the binary so the steps match the rt
// installed. The structure comes from a conversation with the user, not a
// bulk import: a pile of imported TODOs is a backlog, not a plan.
func cmdOnboard(_ *db, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errUsage
	}
	first := "Create the task database in the repository root: rt init"
	if path, err := findDB(); err == nil {
		first = "Skip: the task database already exists at " + path
	}
	fmt.Fprintf(out, `# Setting up rt in this repository

rt gives a project's work structure: goals, how they break down, what waits
on what, and what matters most. People and agents both read and keep it.

1. %s
2. Have agents load where things stand at session start. Show the user the
   change before making it.
   - Claude Code: add this SessionStart hook to .claude/settings.json,
     keeping any hooks already there:
     {"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "rt prime"}]}]}}
   - Other agents: add this line to AGENTS.md:
     Run `+"`rt prime`"+` before starting work.
3. Commit tasks.rec with the code it describes, and tasks-archive.rec too
   once rt archive creates it. When a merge conflicts in tasks.rec, run
   rt fix -write rather than resolving it by hand; a conflict in
   tasks-archive.rec is resolved by hand.
4. Ask the user what they're working towards, and build the first goals with
   them: a task per goal, broken down with -p, ordered with -b, ranked with
   -P. Show the result with rt tree and adjust until it matches how they see
   the work. Bring in existing TODOs or issues only if the user asks.
`, first)
	return nil
}

// cmdPrime prints what a session needs to start from where things stand:
// how to keep rt's structure in step with the work, the work in progress
// with its notes, and the goals that work belongs to. It shows context, not
// a queue: the user directs the work. It is the one place the agent
// guidance is written down, so a SessionStart hook or a line in AGENTS.md
// points at it instead of copying it.
func cmdPrime(d *db, args []string, out io.Writer) error {
	if len(args) > 0 {
		return errUsage
	}
	fmt.Fprint(out, d.workflow())

	started := slices.DeleteFunc(slices.Clone(d.tasks), func(t record) bool {
		return t.status() == d.statuses[0] || d.isClosed(t.status())
	})
	d.sortByStatusPriority(started)
	fmt.Fprintln(out, "\n# In progress, with notes")
	printRecordsOrNone(out, started)

	fmt.Fprintln(out, "\n# Where current work fits (rt tree shows every goal)")
	if len(started) == 0 {
		fmt.Fprintln(out, "(none)")
		return nil
	}
	tp := d.newTreePrinter(out, d.visible(false))
	tp.ready = nil // context, not suggestions: rt tree marks what's ready
	var goals []record
	for _, t := range started {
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
	b.WriteString("# Tasks: this project's work is structured in rt\n\n")
	b.WriteString("rt holds the project's goals, how they break down, what waits on what, and what matters most. ")
	b.WriteString("The user directs the work: keep this structure in step with it, and use it for context.\n\n")

	finish := strings.Join(d.statuses[d.closed:], "|")
	if d.closed > 1 {
		fmt.Fprintf(&b, "- When the user asks for something a task covers, keep the task in step: rt mv <id> %s as you start, rt mv <id> %s when it's done\n", d.statuses[1], finish)
	} else {
		fmt.Fprintf(&b, "- When the user asks for something a task covers, close it when it's done: rt mv <id> %s\n", finish)
	}
	b.WriteString("- When a request is bigger than one sitting, offer to break it into tasks; create them once the user agrees\n")
	prio := ""
	if d.priority != nil {
		prio = fmt.Sprintf("-P %s ", strings.Join(d.priority, "|"))
	}
	fmt.Fprintf(&b, "- When asked to plan, write the plan into rt, not only the chat: rt add %s[-p parent] [-b blocker]... title, then show it with rt tree\n", prio)
	b.WriteString("- Give a task its priority and blockers when you create it: an unset priority sorts last, and a missing blocker makes rt next offer work that can't start\n")
	b.WriteString("- When a task turns out to wait on another: rt link <id> blocked-by <id>\n")
	b.WriteString("- Record what the next session needs, like decisions, dead ends and why something is stuck: rt note <id> text\n")
	b.WriteString("- Don't pick up tasks on your own: rt next and rt tree answer \"what's next?\" when the user asks it\n")
	b.WriteString("- Change fields with rt set; never edit tasks.rec directly, which skips rt's checks\n")
	b.WriteString("- Don't delete (rt rm) or archive (rt archive) tasks unless the user asks: close them with rt mv instead\n")
	b.WriteString("- More: rt show <id>, rt ls -h, rt (no arguments) for every command; -rec on show, ls and next prints records to parse\n")
	return b.String()
}

func printRecordsOrNone(out io.Writer, tasks []record) {
	if len(tasks) == 0 {
		fmt.Fprintln(out, "(none)")
		return
	}
	printRecords(out, tasks)
}
