package main

import (
	_ "embed"
	"fmt"
	"io"
	"regexp"
	"text/tabwriter"

	"github.com/ramblingenzyme/perankh/internal/cli"
	"github.com/ramblingenzyme/perankh/internal/files"
)

//go:embed prime.tmpl
var primeText string

//go:embed onboard.tmpl
var onboardText string

// cmdOnboard prints the steps to set a repository up with ra, for an agent
// asked to do it. It prints rather than edits, so the user sees each change
// to their agent files. The first ADRs come from a conversation with the
// user: which past choices deserve a record is the user's call, not
// something to mine from the code.
func cmdOnboard(args []string, out io.Writer) error {
	if len(args) > 0 {
		return cli.ErrUsage
	}
	data := map[string]string{"default": adrDirs[0]}
	if dir, err := findDir(); err == nil {
		data["dir"] = files.Display(dir)
	}
	return cli.Render(out, onboardText, data)
}

// mdLink matches a markdown link, with its label in group 1.
var mdLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)

// cmdPrime prints the agent guidance and one line per decision in force. It
// is the one place the guidance is written down, so a SessionStart hook or
// a line in AGENTS.md points at it instead of copying it. Titles stand in
// for scope: the agent judges which decisions bear on its work, which fails
// safe where a stale path list would hide a decision.
func cmdPrime(s *set, _ []string, out io.Writer) error {
	if err := cli.Render(out, primeText, files.Display(s.dir)); err != nil {
		return err
	}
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
// any markdown link shown as its label: the number in ADR-0006 already finds
// the file, and prime is read on every session start. prime passes the decisions in force;
// ra ls passes every ADR, so the two lists can't drift apart.
func adrTable(out io.Writer, adrs []*adr) {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, a := range adrs {
		fmt.Fprintf(w, "%s\t%s\t%s\n", a.digits, a.title, mdLink.ReplaceAllString(a.status, "$1"))
	}
	w.Flush()
}
