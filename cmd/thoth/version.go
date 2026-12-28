package main

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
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

// upcoming describes what a bare thoth release would make, or why it would
// refuse, by running release's own plan.
func (p *project) upcoming() string {
	version, err := p.plan("")
	if err != nil {
		return "Next release: blocked; thoth release says: " + err.Error()
	}
	return fmt.Sprintf("Next release: %s (%s)", version, p.pending())
}

// semver is semver.org's own pattern. Only a version someone names has to
// match it: headings already in a changelog just need an order, so one with
// a 1.2 in its history still works.
var semver = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)` +
	`(-(0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(\.(0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*)?` +
	`(\+[0-9a-zA-Z-]+(\.[0-9a-zA-Z-]+)*)?$`)

// nextVersion applies bump to version the way Cargo reads semver: before
// 1.0, a major bump moves the minor number and anything smaller the patch,
// so a project reaches 1.0 only when someone names it. A pre-release bumps
// to the core version it previews, not past it: releasing 1.2.0-rc.1 gives
// 1.2.0.
func nextVersion(version, bump string) (string, error) {
	n, pre, ok := parseVersion(version)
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
	return fmt.Sprintf("%d.%d.%d", n[0], n[1], n[2]), nil
}

// older reports whether version a comes before b, on semver precedence:
// dotted core numbers, then a pre-release ordering lower than the release it
// previews.
func older(a, b string) bool {
	an, apre, okA := parseVersion(a)
	bn, bpre, okB := parseVersion(b)
	if !okA || !okB {
		return false
	}
	if c := slices.Compare(an, bn); c != 0 {
		return c < 0
	}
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

// parseVersion returns version's dotted core numbers and its pre-release
// field ("" when it has none), ignoring a leading v and any build metadata.
// ok is false when the core isn't all numbers.
func parseVersion(version string) (nums []int, pre string, ok bool) {
	core, _, _ := strings.Cut(trimV(version), "+")
	core, pre, _ = strings.Cut(core, "-")
	for part := range strings.SplitSeq(core, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, "", false
		}
		nums = append(nums, n)
	}
	return nums, pre, true
}
