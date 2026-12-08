# 7. Every new ID avoids archived ones

- **Status:** accepted
- **Date:** 2026-12-08
- **Amends:** [ADR 6](0006-archive-closed-tasks-to-a-second-file.md)

## Context

ADR 6 has `rt` read the archive only in `add`, to keep new IDs off
archived ones. But `fix -write` draws IDs too: when it renames a duplicate
left by a clean merge, and when it renames a task both branches created
during a conflicted one. Those drew against `tasks.rec` alone, so a renamed
task could take an archived task's ID, and the next `rt archive` would fail
on it.

## Decision

- Every new ID comes from one allocator, `idPool`, which checks the archive.
  There is no way to draw an ID that skips it.
- The archive is read only when an ID is actually drawn, so commands that
  draw none never touch it.
- An archive with conflict markers is refused, not skipped: `rt` won't draw
  an ID it can't check.

## Consequences

- An archived task's ID is never reused, whichever command creates the ID.
- During a merge that conflicts in both files, `fix -write` must wait for
  the archive to be resolved by hand when it has a collision to rename.
  ADR 6 already leaves archive conflicts to a person.
- `add`, and `fix -write` when it renames, now pay for reading the archive.
