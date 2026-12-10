package main

import (
	"fmt"
	"io"
	"regexp"
	"text/tabwriter"

	"perankh/internal/cli"
	"perankh/internal/files"
)

// cmdOnboard prints the steps to set a repository up with ra, for an agent
// asked to do it. It prints rather than edits, so the user sees each change
// to their agent files. The first ADRs come from a conversation with the
// user: which past choices deserve a record is the user's call, not
// something to mine from the code.
func cmdOnboard(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	first := `Ask the user where ADRs should live, then create the directory at the
   repository root. For ra's default: mkdir -p ` + adrDirs[0] + `. For anywhere else,
   also write its path, relative to the root, into .adr-dir`
	if dir, err := findDir(); err == nil {
		first = fmt.Sprintf(`Skip: ADRs live in %s. Run ra check: ADRs written in another format
   need a frontmatter status, so convert them with the user's agreement`, files.Display(dir))
	}
	fmt.Fprintf(out, `# Setting up ra in this repository

ra keeps the project's architecture decision records (ADRs): one markdown
file per decision, saying what was decided and why, so nobody reverses it
without knowing.

1. %s
2. Have agents load the decisions at session start. Show the user the change
   before making it.
   - Claude Code: add this SessionStart hook to .claude/settings.json,
     keeping any hooks already there:
     {"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "ra prime"}]}]}}
   - Other agents: add this line to AGENTS.md:
     Run `+"`ra prime`"+` before starting work.
3. Run ra check in CI or a pre-commit hook, so a broken supersede link or two
   ADRs sharing a number fail before they merge.
4. Ask the user which architectural decisions already made should be
   recorded, and record each one with them: ra new <title>, then replace
   each {…} line with what it asks for. The user accepts each by changing
   its status to accepted.
`, first)
	return nil
}

// mdLink matches a markdown link, to show only its label: the number in
// ADR-0006 already finds the file, and prime is read on every session start.
var mdLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

// cmdPrime prints the agent guidance and one line per decision in force. It
// is the one place the guidance is written down, so a SessionStart hook or
// a line in AGENTS.md points at it instead of copying it. Titles stand in
// for scope: the agent judges which decisions bear on its work, which fails
// safe where a stale path list would hide a decision.
func cmdPrime(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	s, err := openSet()
	if err != nil {
		return err
	}
	fmt.Fprint(out, `# Decisions: recorded as ADRs

Each ADR records an architectural decision and why it was made.

- Before changing how something is built, read the ADRs below that bear on it
- To go against an accepted decision, raise it with the user first. If they agree: ra supersede <adr> <title> replaces it, ra amend <adr> <title> changes part of it
- When you and the user make an architectural decision, offer to record it: ra new <title>, then replace each {…} line with what it asks for
- Only the user accepts an ADR: never set a status to accepted, and never rewrite an accepted ADR's reasoning; supersede or amend it
- After changing ADRs or a merge: ra check, which names the fix for each problem. If two ADRs share a number, ask the user which to renumber
- An amended ADR is incomplete without the ADRs its status links to: read them together
- Superseded, rejected and deprecated ADRs are history and left out below; ra ls lists every ADR

`)
	fmt.Fprintf(out, "# Decisions in force or proposed, in %s\n", files.Display(s.dir))
	var inForce []*adr
	for _, a := range s.adrs {
		if a.inForce() {
			inForce = append(inForce, a)
		}
	}
	adrTable(out, inForce)
	if len(inForce) == 0 {
		fmt.Fprintln(out, "(none)")
	}
	return nil
}

// adrTable writes one aligned line per ADR: number, title, and status with
// any markdown link shown as its label. prime passes the decisions in force;
// ra ls passes every ADR, so the two lists can't drift apart.
func adrTable(out io.Writer, adrs []*adr) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, a := range adrs {
		fmt.Fprintf(w, "%s\t%s\t%s\n", a.digits, a.title, mdLink.ReplaceAllString(a.status, "$1"))
	}
	w.Flush()
}
