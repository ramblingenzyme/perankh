package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"perankh/internal/files"
)

// pending returns the largest bump the unreleased changes ask for, or ""
// if none asks for a valid one.
func (p *project) pending() string {
	best := ""
	for _, c := range p.changes {
		if i := slices.Index(bumps, c.bump); i >= 0 && (best == "" || i < slices.Index(bumps, best)) {
			best = c.bump
		}
	}
	return best
}

// upcoming describes what a bare thoth release would make, or "" when
// there is nothing to release.
func (p *project) upcoming() string {
	bump := p.pending()
	if bump == "" {
		return ""
	}
	cl, err := p.readChangelog()
	if err != nil {
		return ""
	}
	if len(cl.releases) == 0 {
		return fmt.Sprintf("Next release: a %s bump, but %s has no release to bump from; the first needs a version, like thoth release 0.1.0", bump, files.Display(cl.path))
	}
	v, err := nextVersion(cl.releases[0].version, bump)
	if err != nil {
		return "Next release: " + err.Error()
	}
	return fmt.Sprintf("Next release: %s (%s)", v, bump)
}

// nextVersion applies bump to version the way Cargo reads semver: before
// 1.0, a major bump moves the minor number and anything smaller the patch,
// so a project reaches 1.0 only when someone names it.
func nextVersion(version, bump string) (string, error) {
	prefix := ""
	if strings.HasPrefix(version, "v") {
		prefix = "v"
	}
	bad := fmt.Errorf("can't bump %s, which isn't MAJOR.MINOR.PATCH; name the next version, like thoth release 1.4.0", version)
	parts := strings.Split(strings.TrimPrefix(version, "v"), ".")
	if len(parts) != 3 {
		return "", bad
	}
	var n [3]int
	for i, part := range parts {
		v, err := strconv.Atoi(part)
		if err != nil {
			return "", bad
		}
		n[i] = v
	}
	switch {
	case n[0] == 0 && bump == "major", n[0] > 0 && bump == "minor":
		n = [3]int{n[0], n[1] + 1, 0}
	case bump == "major":
		n = [3]int{n[0] + 1, 0, 0}
	default:
		n[2]++
	}
	return fmt.Sprintf("%s%d.%d.%d", prefix, n[0], n[1], n[2]), nil
}

// older reports whether version a comes before b, comparing dotted numbers.
//
// ponytail: versions it can't read as dotted numbers, and pre-releases of
// the same version, are never older, so their order goes unchecked. Full
// semver precedence would cover them, if a project needs it.
func older(a, b string) bool {
	x, okA := numbers(a)
	y, okB := numbers(b)
	if !okA || !okB {
		return false
	}
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

func numbers(version string) ([]int, bool) {
	core, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), "-")
	core, _, _ = strings.Cut(core, "+")
	var ns []int
	for part := range strings.SplitSeq(core, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		ns = append(ns, n)
	}
	return ns, true
}
