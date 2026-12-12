---
status: accepted
date: 2026-12-09
---

# Priority can be a range with a declared urgent end

## Context and Problem Statement

Amends [ADR-0005](0005-priority-is-an-optional-ordered-enum.md), which
made Priority an ordered enum so ptah ranks only values it knows. A project
that wants a fine-grained scale like 1–100 could declare a hundred-value
enum, but ptah lists the accepted values wherever it explains `-P`: `prime`,
`-h` and every refusal. A hundred values there cost an agent tokens every
session and help no one.

recutils already has the type: `%type: Priority range 1 100`, which recfix
enforces. A range has no declared order, though, and people split on
whether 1 or 100 is the most urgent.

## Considered Options

- `range` with a `%ptah_urgent` directive naming the urgent end
- Hundred-value enum (works but bloats every prompt and refusal with
  values a person won't enumerate)

## Decision Outcome

- Priority may be typed `range MIN MAX` (or `range MAX`, from 0) as well as
  `enum`. Any other type is refused, naming both forms.
- `%ptah_urgent: N` names the most urgent end; N must be MIN or MAX.
  Without it the low end is most urgent, as P0 is. It is refused on an enum,
  whose declared order already is its urgency.
- Tasks rank by distance from the urgent end; unset still sorts after every
  value.
- `prime`, `-h`, `edit`'s guide and refusals describe a range as
  `1-100, 100 most urgent` rather than listing values.
- The template keeps `enum P0 P1 P2 P3 P4`.

### Consequences

- ADR 5 holds: ptah still ranks only values the schema declares, and a
  range declares them by its bounds.
- One more directive to learn, but only for projects that choose a range;
  the default schema doesn't change.
- recutils' `MIN` and `MAX` keywords in a range are refused: ptah needs
  numbers to rank by.
- Changing `%ptah_urgent` later reverses every task's ranking at once,
  which is what the directive means, not a migration.
