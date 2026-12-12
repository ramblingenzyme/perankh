---
status: accepted
date: 2026-12-05
---

# Statuses are an ordered enum with one closed cut point

## Context and Problem Statement

Each project should pick its own statuses, including several closed ones
(`Done`, `WontDo`). `next` and `ls` must know which are closed.

## Considered Options

- Ordered enum with a single closed cut point
- Status categories plus a Resolution field plus transition rules (Jira's
  model) — the complexity ptah avoids

## Decision Outcome

- `%type: Status enum` order is workflow order; the first is the default.
- `%ptah_closed` names the first closed status. It and every status after it
  are closed.
- No transition rules. `mv` warns when starting blocked work, never refuses.

### Consequences

- One value carries open vs. closed, checked against the enum.
- Closed statuses must come last.
- No Resolution field: the closed status is the reason.
- `mv` and `edit` stamp a `Closed` date when a task crosses the cut point
  and clear it on reopening, so "recently closed" means something. Tasks
  closed before that stay undated.
- Renaming a status means editing the enum and `recset`-ing the records;
  `recfix` catches any missed.
