---
status: accepted
date: 2026-12-05
---

# Random four-character task IDs

## Context and Problem Statement

Tasks get created on branches.

## Considered Options

- Sequential IDs — collide silently when two branches both add #13
- Stored counter — conflicts on every merge
- recutils `%auto` — reuses IDs after deletes
- Random four-character IDs

## Decision Outcome

IDs are four random characters from `abcdefghjkmnpqrstuvwxyz23456789`, with
no `0/o` or `1/l/i` to misread. The schema enforces format and uniqueness;
`ptah add` redraws on a local clash.

### Consequences

- No counter to conflict on, and deleting is safe.
- A cross-branch collision needs the same draw on both sides: about
  (adds on A × adds on B) / 923,521, or 0.3% at 50 each.
- `ptah fix -write` repairs collisions when it can tell the copies apart. One
  that something links to, after a merge git completed cleanly, needs a hand
  rename.
- IDs carry no order and can't be said as "#12".
- Room for a few hundred thousand tasks; five characters is a regexp and
  `idLen` change.
