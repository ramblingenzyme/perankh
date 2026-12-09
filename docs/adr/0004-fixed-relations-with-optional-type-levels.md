---
status: accepted
date: 2026-12-05
---

# 4. Three fixed relations, with optional levels by type

## Context

Tasks need hierarchy, dependencies and loose links. Jira ties hierarchy levels
to issue types, which turns changing a type into a conversion ritual. With no
levels at all, "Epic" means nothing. recutils can't check references or rules
spanning records.

## Decision

- Three relations: `Parent` (one), `BlockedBy` (on the waiting task) and
  `Related` (symmetric, stored once).
- Optional `%ptah_level` lines rank types, top first. A parent must be on a
  strictly higher level, at any distance. Untyped tasks and unlisted types
  nest anywhere.
- `ptah` checks references, cycles and levels. Writes are refused only for new
  problems; existing ones warn, so they can still be repaired.
- `next` lists open tasks with no open blockers and no open children. A
  missing task blocks nothing.

## Consequences

- Levels give types meaning without Jira's rigidity.
- Relations are plain fields: `recsel` queries them, `edit` changes them.
- A new relation kind is a code change.
- Hand edits and merges can break the rules, so `ptah` re-checks on every
  command.
- `rm` drops links to the deleted task. Children stay unless `rm -r`.
