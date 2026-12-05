# 2. Random four-character task IDs

- **Status:** accepted
- **Date:** 2026-12-05

## Context

Tasks get created on branches. Sequential IDs collide silently when two
branches both add #13, a stored counter conflicts on every merge, and
recutils' `%auto` reuses IDs after deletes.

## Decision

IDs are four random characters from `abcdefghjkmnpqrstuvwxyz23456789`, with
no `0/o` or `1/l/i` to misread. The schema enforces format and uniqueness;
`rt add` redraws on a local clash.

## Consequences

- No counter to conflict on, and deleting is safe.
- A cross-branch collision needs the same draw on both sides: about
  (adds on A × adds on B) / 923,521, or 0.3% at 50 each.
- `rt fix -write` repairs collisions when it can tell the copies apart. One
  that something links to, after a merge git completed cleanly, needs a hand
  rename.
- IDs carry no order and can't be said as "#12".
- Room for a few hundred thousand tasks; five characters is a regexp and
  `idLen` change.
