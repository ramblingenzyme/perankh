---
status: accepted
date: 2026-12-10
---

# The three tools stay independent

## Context and Problem Statement

ptah tracks tasks, ra keeps decisions, thoth keeps the changelog. None calls
another. Should a task be able to point at the ADR it implements or the
release that shipped it?

## Considered Options

- Stay independent: cross-references are free text, checked by nothing.
- Free-text references that each tool's `check` verifies, by agreeing on the
  other's naming.
- ptah reads `docs/adr` and `CHANGELOG.md` to resolve real links.

## Decision Outcome

Stay independent. The tools serve different purposes, so integration costs
more than the convenience of a resolved link. Option three breaks "no tool
calls another" and is out. Option two loses because verifying a reference
still makes one tool know another's file layout and naming — a dependency
without the call.

- No structured link from a task to an ADR or release; a mention is prose.
- No `check` reads another tool's files.
- ptah's discovery work builds with no linking feature, so nothing to undo
  if this is later reversed.

### Consequences

- Each store stays small and independently testable.
- Following a decision through to its task and release is a manual read.
- Adding links later is additive: a plain-text reference plus a `check` rule
  would supersede this ADR, not break it.
