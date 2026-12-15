---
status: accepted
date: 2026-12-13
---

# Keep released sections by convention, not by a tag check

## Context and Problem Statement

Amends [ADR-0010](0010-record-each-changelog-entry-in-its-own-file.md), which
ended with "`check` compares each released section with the git tag of its
version." The intent was to guard a released section as history, so `thoth
check` read `CHANGELOG.md` at each version's tag and reported a problem on any
difference.

In practice the comparison couldn't tell two cases apart: a deliberate
correction to what shipped, and an honest fix after release (a typo, a broken
link, formatting). Both looked like a rewritten section, so any hand edit to a
released section failed the check, and the only way to clear it was to revert.
That blocked ordinary maintenance of `CHANGELOG.md`.

## Considered Options

- Keep the tag comparison, byte for byte, as history's guard.
- Keep it but only flag structural changes (a section's heading gone, its
  entries reordered), so prose fixes pass.
- Drop the comparison: `check` reports a released section no more than
  `release` writes one.

## Decision Outcome

Drop the comparison. `check` no longer reads the changelog at its git tags, and
a released section stays immutable only in the sense that `release` produces it:
`release` adds a section above the newest and never rewrites an earlier one, but
a hand edit to one is no longer a `check` problem.

- `release` and `preview` were already unaffected: they validate pending
  changes only, never the tag comparison.
- `thoth` no longer shells out to git at all, so it needs a git repository for
  its root, not git on `PATH`.
- `prime` still tells agents not to edit a released section: the immutability
  rule stays, as convention, not as something `check` enforces.

### Consequences

- Fixing a released section's typo clears `check`, which was the point.
- Nothing detects a released section being rewritten. The guard against history
  being falsified is gone; it relied on git tags that a project might not have
  set yet anyway.
- `check` is faster and simpler without up to two `git show` calls per release.
- ADR 10 holds: a file per unreleased change, and `release` adds a section and
  never rewrites one.
