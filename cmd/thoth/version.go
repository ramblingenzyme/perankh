package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/files"
)

// pending returns the largest bump the unreleased changes ask for, or ""
// if none asks for a valid one.
func (p *project) pending() string {
	for _, bump := range bumps {
		if slices.ContainsFunc(p.changes, func(c *change) bool { return c.bump == bump }) {
			return bump
		}
	}
	return ""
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
	core, pre := splitVersion(version)
	n, ok := dottedNums(core)
	if !ok || len(n) != 3 {
		return "", fmt.Errorf("can't bump %s, which isn't MAJOR.MINOR.PATCH; name the next version, like thoth release 1.4.0", version)
	}
	switch {
	case pre != "":
	case n[0] == 0 && bump == "major", n[0] > 0 && bump == "minor":
		n = []int{n[0], n[1] + 1, 0}
	case bump == "major":
		n = []int{n[0] + 1, 0, 0}
	default:
		n[2]++
	}
	return vStyle(version, fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2])), nil
}

// older reports whether version a comes before b, on semver precedence:
// dotted core numbers, then a pre-release ordering lower than the release it
// previews.
func older(a, b string) bool {
	an, okA := numbers(a)
	bn, okB := numbers(b)
	if !okA || !okB {
		return false
	}
	if c := slices.Compare(an, bn); c != 0 {
		return c < 0
	}
	_, apre := splitVersion(a)
	_, bpre := splitVersion(b)
	if apre == "" || bpre == "" {
		return apre != "" && bpre == ""
	}
	return slices.CompareFunc(strings.Split(apre, "."), strings.Split(bpre, "."), comparePre) < 0
}

// comparePre orders two pre-release identifiers by semver: numbers before
// words.
func comparePre(a, b string) int {
	x, xerr := strconv.Atoi(a)
	y, yerr := strconv.Atoi(b)
	switch {
	case xerr == nil && yerr == nil:
		return cmp.Compare(x, y)
	case xerr == nil:
		return -1
	case yerr == nil:
		return 1
	}
	return cmp.Compare(a, b)
}

// trimV drops a leading v, and vStyle rebuilds version in sample's style, so
// a file that tags v1.2.0 keeps the v and one that doesn't stays without.
func trimV(s string) string { return strings.TrimPrefix(s, "v") }

func vStyle(sample, version string) string {
	if strings.HasPrefix(sample, "v") {
		return "v" + trimV(version)
	}
	return trimV(version)
}

// splitVersion drops any build metadata, then returns the dotted core and
// the pre-release field ("" when the version has none). The leading v is
// not part of either.
func splitVersion(version string) (core, pre string) {
	core, _, _ = strings.Cut(trimV(version), "+")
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
