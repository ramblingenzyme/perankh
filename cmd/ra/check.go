package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/files"
)

// check lists what would mislead a reader: a status ra can't classify, a
// supersede link to nothing or to a rejected ADR, a cycle of supersedes, a
// missing or out-of-order MADR section, and two ADRs sharing a number. Each
// problem names its fix.
func (s *set) check() []string {
	var problems []string
	for _, a := range s.adrs {
		for _, p := range s.checkADR(a) {
			problems = append(problems, files.Display(a.path)+": "+p)
		}
	}
	return append(problems, s.sharedNumbers()...)
}

func (s *set) checkADR(a *adr) []string {
	var problems []string
	if a.title == "" {
		problems = append(problems, `no "# Title" heading`)
	}
	switch {
	case a.status == "":
		problems = append(problems, `no status: make the first three lines "---", "status: proposed" (or accepted, ...), "---"`)
	case slices.Contains(plainStatuses, a.status):
	case strings.HasPrefix(a.status, "amended"):
		names := a.linked(amendedBy)
		if len(names) == 0 {
			problems = append(problems, fmt.Sprintf("status %q must link each amending ADR by file name: amended by [ADR-NNNN](NNNN-title.md), [ADR-MMMM](MMMM-title.md)", a.status))
		}
		for _, name := range names {
			problems = append(problems, s.checkTarget("amended", name)...)
		}
	case strings.HasPrefix(a.status, "superseded"):
		problems = append(problems, s.checkReplacement(a)...)
	default:
		problems = append(problems, fmt.Sprintf("status %q isn't one of: %s", a.status, strings.Join(statuses, ", ")))
	}
	problems = append(problems, checkSections(a)...)
	return append(problems, s.checkBodyLinks(a)...)
}

// madrSections is the required MADR skeleton in order, matching template.md.
var madrSections = []string{
	"## Context and Problem Statement",
	"## Considered Options",
	"## Decision Outcome",
	"### Consequences",
}

// checkSections reports required MADR headings that are absent or appear out
// of order in the body. Scans the body once, recording where each required
// heading first appears.
func checkSections(a *adr) []string {
	at := make([]int, len(madrSections))
	for i := range at {
		at[i] = -1
	}
	line := 0
	for text := range strings.Lines(a.body) {
		trimmed := strings.TrimRight(text, "\r\n")
		for i, want := range madrSections {
			if at[i] == -1 && trimmed == want {
				at[i] = line
			}
		}
		line++
	}

	var problems []string
	for i, sec := range madrSections {
		if at[i] == -1 {
			problems = append(problems, fmt.Sprintf("no %q heading", sec))
		}
	}
	for i := 1; i < len(at); i++ {
		if at[i-1] != -1 && at[i] != -1 && at[i] < at[i-1] {
			problems = append(problems, fmt.Sprintf("%q appears before %q", madrSections[i], madrSections[i-1]))
			break
		}
	}
	return problems
}

// checkBodyLinks reports a markdown link in an ADR's body to an ADR-named
// file (NNNN-title.md) that isn't in the set. README promises check finds
// broken links, and renumber rewrites body links, so one to a file that was
// never there is a defect, not just prose. Status-line links are checked
// where they're parsed, so this reads only the body.
func (s *set) checkBodyLinks(a *adr) []string {
	var problems []string
	for _, m := range linkTarget.FindAllStringSubmatch(a.body, -1) {
		target := m[1]
		// Only links to a file in the set count. Skip external URLs (a
		// scheme or //host), anchors, and absolute paths, none of which
		// name an ADR here.
		if strings.ContainsRune(target, ':') || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "#") {
			continue
		}
		base := filepath.Base(target)
		if !adrFile.MatchString(base) {
			continue
		}
		if s.byName(strings.TrimSuffix(base, ".md")) == nil {
			problems = append(problems, fmt.Sprintf("links to %s, which isn't in %s", base, files.Display(s.dir)))
		}
	}
	return problems
}

func (s *set) checkReplacement(a *adr) []string {
	names := a.linked(supersededBy)
	if len(names) == 0 {
		return []string{fmt.Sprintf("status %q must link the replacement by file name: superseded by [ADR-NNNN](NNNN-title.md)", a.status)}
	}
	problems := s.checkTarget("superseded", names[0])
	next := s.byName(names[0])
	chain := []string{a.name}
	for next != nil {
		if next == a {
			return append(problems, fmt.Sprintf("supersede cycle: %s → %s; one of them needs a status other than superseded", strings.Join(chain, " → "), a.name))
		}
		if slices.Contains(chain, next.name) {
			return problems // a cycle a doesn't belong to, reported from its own members
		}
		chain = append(chain, next.name)
		names := next.linked(supersededBy)
		if len(names) == 0 {
			return problems
		}
		next = s.byName(names[0])
	}
	return problems
}

// checkTarget reports a status link, "superseded by" or "amended by", to an
// ADR that doesn't exist or was rejected.
func (s *set) checkTarget(verb, name string) []string {
	target := s.byName(name)
	switch {
	case target == nil:
		return []string{fmt.Sprintf("%s by %s.md, which isn't in %s", verb, name, files.Display(s.dir))}
	case target.status == "rejected":
		return []string{fmt.Sprintf("%s by %s, which was rejected: point the status at the ADR that did, or set it back to accepted", verb, name)}
	}
	return nil
}

func (s *set) sharedNumbers() []string {
	var problems []string
	byNumber := map[int][]*adr{}
	for _, a := range s.adrs {
		byNumber[a.number] = append(byNumber[a.number], a)
	}
	for _, a := range s.adrs {
		same := byNumber[a.number]
		if len(same) < 2 || same[0] != a {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%d ADRs share number %d; renumber the one merged second:", len(same), a.number)
		for _, x := range same {
			fmt.Fprintf(&b, "\n  ra renumber %s", x.name)
		}
		problems = append(problems, b.String())
	}
	return problems
}
