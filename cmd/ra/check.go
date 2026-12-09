package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"perankh/internal/files"
)

// check lists what would mislead a reader: a status ra can't classify, a
// supersede link to nothing or to a rejected ADR, a cycle of supersedes, and
// two ADRs sharing a number. Each problem names its fix.
func (s *set) check() []string {
	var problems []string
	report := func(a *adr, format string, args ...any) {
		problems = append(problems, files.Display(a.path)+": "+fmt.Sprintf(format, args...))
	}
	for _, a := range s.adrs {
		if a.title == "" {
			report(a, `no "# Title" heading`)
		}
		switch {
		case a.status == "":
			report(a, `no status: make the first three lines "---", "status: proposed" (or accepted, ...), "---"`)
		case slices.Contains(plainStatuses, a.status):
		case strings.HasPrefix(a.status, "amended"):
			names, ok := a.amendments()
			if !ok {
				report(a, "status %q must link each amending ADR by file name: amended by [ADR-NNNN](NNNN-title.md), [ADR-MMMM](MMMM-title.md)", a.status)
			}
			for _, name := range names {
				s.checkTarget(a, "amended", name, report)
			}
		case strings.HasPrefix(a.status, "superseded"):
			s.checkReplacement(a, report)
		default:
			report(a, "status %q isn't one of: %s", a.status, strings.Join(statuses, ", "))
		}
		s.checkBodyLinks(a, report)
	}
	return append(problems, s.sharedNumbers()...)
}

// checkBodyLinks reports a markdown link in an ADR's body to an ADR-named
// file (NNNN-title.md) that isn't in the set. README promises check finds
// broken links, and renumber rewrites body links, so one to a file that was
// never there is a defect, not just prose. Status-line links are checked
// where they're parsed, so this reads only the body.
func (s *set) checkBodyLinks(a *adr, report func(*adr, string, ...any)) {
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
			report(a, "links to %s, which isn't in %s", base, files.Display(s.dir))
		}
	}
}

func (s *set) checkReplacement(a *adr, report func(*adr, string, ...any)) {
	name, ok := a.replacement()
	if !ok {
		report(a, "status %q must link the replacement by file name: superseded by [ADR-NNNN](NNNN-title.md)", a.status)
		return
	}
	s.checkTarget(a, "superseded", name, report)
	next := s.byName(name)
	chain := []string{a.name}
	for next != nil {
		if next == a {
			report(a, "supersede cycle: %s → %s; one of them needs a status other than superseded", strings.Join(chain, " → "), a.name)
			return
		}
		if slices.Contains(chain, next.name) {
			return // a cycle a doesn't belong to, reported from its own members
		}
		chain = append(chain, next.name)
		name, ok := next.replacement()
		if !ok {
			return
		}
		next = s.byName(name)
	}
}

// checkTarget reports a status link, "superseded by" or "amended by", to an
// ADR that doesn't exist or was rejected.
func (s *set) checkTarget(a *adr, verb, name string, report func(*adr, string, ...any)) {
	target := s.byName(name)
	switch {
	case target == nil:
		report(a, "%s by %s.md, which isn't in %s", verb, name, files.Display(s.dir))
	case target.status == "rejected":
		report(a, "%s by %s, which was rejected: point the status at the ADR that did, or set it back to accepted", verb, name)
	}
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
