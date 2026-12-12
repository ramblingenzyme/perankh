---
status: amended by [ADR-0009](0009-priority-can-be-a-range-with-a-declared-urgent-end.md)
date: 2026-12-07
---

# Priority is an optional ordered enum

## Context and Problem Statement

`next` ordered work by status, then creation order, so a bug filed today sat
under every older task. Whoever takes the top line, person or agent, worked
on the wrong thing.

## Considered Options

- Optional ordered enum (`P0`–`P4`), most urgent first, as Beads ranks issues
- Creation order alone

## Decision Outcome

- An optional `Priority` field, typed `%type: Priority enum P0 P1 P2 P3 P4`
  in the template. Declared order is urgency order, most urgent first, as
  with Status.
- `next` sorts by status (furthest along first), then priority. `ls` and
  `board` sort by priority within a status. Unset sorts after every value.
- New tasks get no priority by default.
- A file whose descriptor has no Priority enum works as before; `-P` is
  refused there, because ptah can't rank values it doesn't know.

### Consequences

- Urgent work rises without reordering the file.
- Started work still outranks urgent work not begun: finishing beats
  switching.
- Existing files need the `%type` line (and `Priority` in `%unique`) added
  by hand to use it.
- An unset priority means "unranked", not a middle value, so setting P4 on
  one task lifts it above every unranked one.
