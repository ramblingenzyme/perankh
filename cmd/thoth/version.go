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
// so a project reaches 1.0 only when someone names it. A pre-release bumps
// to the core version it previews, not past it: releasing 1.2.0-rc.1 gives
// 1.2.0.
func nextVersion(version, bump string) (string, error) {
	prefix := ""
	if strings.HasPrefix(version, "v") {
		prefix = "v"
	}
	bad := fmt.Errorf("can't bump %s, which isn't MAJOR.MINOR.PATCH; name the next version, like thoth release 1.4.0", version)
	core, pre := splitVersion(version)
	parts := strings.Split(core, ".")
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
	if pre != "" {
		return fmt.Sprintf("%s%d.%d.%d", prefix, n[0], n[1], n[2]), nil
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

// older reports whether version a comes before b, on semver precedence:
// dotted core numbers, then a pre-release ordering lower than the release it
// previews.
func older(a, b string) bool {
	ac, apre := splitVersion(a)
	bc, bpre := splitVersion(b)
	an, okA := dottedNums(ac)
	bn, okB := dottedNums(bc)
	if !okA || !okB {
		return false
	}
	for i := range min(len(an), len(bn)) {
		if an[i] != bn[i] {
			return an[i] < bn[i]
		}
	}
	if len(an) != len(bn) {
		return len(an) < len(bn)
	}
	return olderPre(apre, bpre)
}

// olderPre orders two pre-release fields by semver: a pre-release is older
// than the release it previews, and between two pre-releases the dot-joined
// identifiers compare numeric-before-alphanumeric, shorter before longer
// when one is a prefix of the other.
func olderPre(a, b string) bool {
	switch {
	case a == b:
		return false
	case a == "":
		return false
	case b == "":
		return true
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		if x[i] == y[i] {
			continue
		}
		xi, xnum := strconv.Atoi(x[i])
		yi, ynum := strconv.Atoi(y[i])
		switch {
		case xnum == nil && ynum == nil:
			return xi < yi
		case xnum == nil:
			return true
		case ynum == nil:
			return false
		default:
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// splitVersion drops any build metadata, then returns the dotted core and
// the pre-release field ("" when the version has none). The leading v is
// not part of either.
func splitVersion(version string) (core, pre string) {
	core, _, _ = strings.Cut(strings.TrimPrefix(version, "v"), "+")
	core, pre, _ = strings.Cut(core, "-")
	return
}

func dottedNums(s string) ([]int, bool) {
	var ns []int
	for part := range strings.SplitSeq(s, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		ns = append(ns, n)
	}
	return ns, true
}

func numbers(version string) ([]int, bool) {
	core, _ := splitVersion(version)
	return dottedNums(core)
}
