---
status: amended by [ADR-0006](0006-archive-closed-tasks-to-a-second-file.md)
date: 2026-12-05
---

# Store tasks in a per-project recutils file

## Context and Problem Statement

Tasks should be versioned with the code they describe, in plain text a person
can read and fix. We want integrity checks without writing them. GNU recutils
keeps schema and data in one text file and validates the whole file on every
write.

## Considered Options

- Per-project recutils file in the working tree
- Separate git ref — keeps tasks out of code history and merges, but task
  state no longer travels with the code it describes

## Decision Outcome

- One `tasks.rec` per project, found by walking up from the working
  directory. The schema is its `%rec: Task` descriptor.
- `ptah` reads and writes through the rec tools (`recsel`, `recins`, `recset`,
  `recdel`, `recfix`, `recinf`), not a parser of its own.
- Every command runs `recfix` first. Multi-step writes happen on a scratch
  copy that replaces the file only once valid.
- Exception: recutils can't write conflict markers, so during a conflicted
  git merge `ptah fix -write` parses git's three versions itself and writes the
  merged file directly.

### Consequences

- recutils enforces types, enums, keys and user `%constraint`s for free, and
  users can query the file with `recsel`.
- Tasks live in the working tree, so feature branches conflict on
  `tasks.rec`. That's the price of keeping task state with the code, and the
  reason `fix -write` exists.
- recutils is a runtime dependency; git is too, for `fix -write`.
- recutils checks one record at a time and ignores `rec` references, so rules
  spanning records live in `ptah` (ADR 4).
- `%ptah_closed` and `%ptah_level` rely on recutils tolerating unknown descriptor
  fields, which isn't documented.
- The merge parser handles only what `ptah` writes: one record set, no
  comments between records.
- A git merge driver could reuse the merge so conflicts never surface.
  Deferred: it needs per-clone git config, and a setup command for it should
  install pre-commit hooks too, which every hook manager does differently.
