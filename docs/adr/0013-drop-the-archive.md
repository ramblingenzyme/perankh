---
status: proposed
date: 2026-12-17
---

# Drop the archive

## Context and Problem Statement

Replaces [ADR-0006](0006-archive-closed-tasks-to-a-second-file.md).

Replaces [ADR-0006](0006-archive-closed-tasks-to-a-second-file.md), and with
it [ADR-0007](0007-every-new-id-avoids-archived-ones.md), which amended it.

`ptah archive` moved closed tasks into `tasks-archive.rec` to keep
`tasks.rec` small. The second file cost more than it saved. It was written
outside `db.transaction`, so it needed its own ordering rules to never lose a
task. Every new ID had to read it (ADR 7), so a conflicted archive blocked
`add` and `fix -write`. Its merge conflicts had to be resolved by hand. And its
descriptor was copied once, when the file was created, so it drifted from the
live schema: after a status was added to `tasks.rec`, archiving a task in that
status failed `recfix`.

## Considered Options

- Keep the archive, and rewrite its descriptor from the live one on each run.
- Keep the archive, with a loose descriptor that has no enums.
- Drop the archive: closed tasks stay in `tasks.rec`.

## Decision Outcome

Drop the archive. Both fixes keep a second file, a second write path and a
second merge story, all to save time reading closed tasks, which hasn't been
a problem in practice. `ptah archive` is removed, `ptah show` no longer falls
back to the archive, and new IDs only avoid IDs in `tasks.rec`.

### Consequences

- Every write goes through `db.transaction` except `fix -write`'s merge.
- ID draws read nothing but `tasks.rec`, and `add` can't be blocked by
  another file.
- Closed tasks stay in `tasks.rec`, so it grows. `ls` already hides them
  unless given `-a`.
- An existing `tasks-archive.rec` is left alone: ptah ignores it, and recsel
  still reads it. An ID in it may be drawn again for a new task.
