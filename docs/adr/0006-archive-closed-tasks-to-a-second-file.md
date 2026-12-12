---
status: amended by [ADR-0007](0007-every-new-id-avoids-archived-ones.md)
date: 2026-12-07
---

# Archive closed tasks to a second file

## Context and Problem Statement

Amends [ADR-0001](0001-store-tasks-in-a-per-project-recutils-file.md).

ADR 1 keeps every task in one `tasks.rec`, and every command runs `recfix`
and `recsel` over the whole file. Closed tasks pile up forever: after a year
they dominate the file, slow every command, and fill diffs and merges with
dead history.

## Considered Options

- Archive closed tasks to a second file
- Keep everything in one file (status quo from ADR 1)
- Compact/delete old closed issues outright, as Beads does

## Decision Outcome

- `ptah archive [-before date]` moves closed tasks into `tasks-archive.rec`,
  beside `tasks.rec`, under the same descriptor so `recsel` can query it.
- A closed task with children still in `tasks.rec` stays, so no `Parent`
  link dangles. Links from remaining tasks to archived ones are dropped;
  the archived records keep their own outgoing links.
- The archive is written and checked with `recfix` before tasks leave
  `tasks.rec`. A failure between the two leaves a copy, never a loss; a
  retry skips copies already archived unchanged.
- `ptah` reads the archive only in `add`, to keep new IDs off archived ones.

### Consequences

- Commands cost what the open work costs, not the project's history.
- `show`, `ls` and relation checks don't see archived tasks; history lives
  in `recsel tasks-archive.rec` and git.
- `BlockedBy` and `Related` links into the archive are lost from the
  remaining tasks.
- Two files to commit, and both can conflict in a merge. `ptah fix -write`
  merges only `tasks.rec`: archive conflicts are resolved by hand.
