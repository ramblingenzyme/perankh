---
status: amended by [ADR-0012](0012-keep-released-sections-by-convention-not-check.md)
date: 2026-12-09
---

# Record each changelog entry in its own file

## Context and Problem Statement

A hand-kept `CHANGELOG.md` collects pending entries in an `## Unreleased`
section at the top, so every branch that records a change edits the same
lines, and nearly every merge conflicts there. Agents make it worse: they
record changes on every branch, as told. thoth exists to keep a changelog
without that conflict, so how should it store entries before a release?

## Considered Options

- One file per entry under `changes/<category>/`, collected into
  `CHANGELOG.md` by `thoth release`, as towncrier, changie and changesets do.
- Keep the Unreleased section, and merge it entry by entry the way
  `ptah fix -write` merges `tasks.rec`.
- Generate entries from commit messages, as conventional-commit tools do.

## Decision Outcome

One file per entry. Two branches never touch the same file, so there is
nothing to merge, and no merge driver to install. A merge tool would need
running after every conflict; generated entries are written for the
developers who read `git log`, not the users who read a changelog.

- The directory names the category, so moving an entry is a `git mv`.
  `changes/categories` lists the categories in release order, Keep a
  Changelog's six by default.
- Each entry's frontmatter declares its semver bump, so the author decides
  whether it breaks something, and `release` computes the next version.
- `CHANGELOG.md` keeps Keep a Changelog's format. `release` adds a section
  and never rewrites one, and `check` compares each released section with
  the git tag of its version.

### Consequences

- Merges never conflict over pending entries.
- Pending entries are scattered across files: `thoth ls` is how to read
  them together.
- A hand-kept Unreleased section has to be moved into `changes/` before
  the first release, and `release` refuses until it is.
- Within a category, a release lists entries by file name, not by when
  they were written.
