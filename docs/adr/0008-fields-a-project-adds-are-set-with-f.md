---
status: accepted
date: 2026-12-08
---

# Fields a project adds are set with -f

## Context and Problem Statement

The descriptor is the schema (ADR 1), so a project can add a field like
`%type: Estimate int` without touching ptah. recutils enforces it, and ptah
leaves it alone in storage. But only `edit` and hand edits could set it, and
`ptah prime` tells agents never to edit `tasks.rec` by hand. A field the
schema made `%mandatory` stopped `add` from working at all.

## Considered Options

- `-f Name=value` on `add` and `set`, validated against the descriptor
- Allow hand edits to `tasks.rec` (breaks prime's rule)
- Require `edit` for custom fields (interactive, unusable by agents)

## Decision Outcome

- `add` and `set` take `-f Name=value`, repeatable. On `set`, an empty
  value clears the field.
- `-f` only sets fields the descriptor names (in `%type`, `%key`,
  `%mandatory`, `%allowed`, `%unique` or `%auto`) that ptah gives no meaning
  to. An undeclared name is refused so a typo can't start a new field. A
  field ptah owns is refused with the command or flag for it.
- recutils checks the values, as it checks every write. ptah adds only what
  recutils' errors leave out: enum values are checked up front with the
  accepted ones listed, now for every enum field and not just
  Status/Type/Priority, and a failed write lists the declared types of its
  `-f` fields.
- `-f` sets one value. Repeated fields still need `edit`.

### Consequences

- Extending the schema is still a one-line edit to `tasks.rec`, and now
  agents can use the new field without breaking prime's rule.
- To use a new field, you declare it first. That's one more step than
  recutils itself asks for, and it buys protection against typos.
- Fields ptah owns keep one way to set them each, so the workflow prime
  teaches doesn't fork.
- A user-declared `rec Task` field isn't checked to point at a real task.
  recutils ignores `rec` references, and ptah checks only its own relations
  (ADR 4).
