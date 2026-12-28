# perankh

bare minimum task graph, ADRs & changelog

In ancient Egypt, the *per ankh*, or "house of life", was where scribes wrote,
copied and kept a temple's texts.

Three gods watch over it:

- **ptah**, a creator god & patron of craftsmen & architects, tracks a task
  graph in a [GNU recutils](https://www.gnu.org/software/recutils/) file,
  `tasks.rec`.
- **ra**, god of order & the sun, manages architecture decision records (ADRs).
- **thoth**, scribe of the gods, writes the changelog. Each change waits in its
  own file until a release gathers them all into `CHANGELOG.md`.

Each rules a separate domain, so you can follow one or all three.

## Why?
These seem to be the bread & butter for building with agents, and the ceremony and complexity of setting up
existing tools like beads or changesets felt too high, whereas working without any structure around these artifacts
just made things really messy.

These are very much small & minimal tools that were originally vibed in a few hours, are almost certainly buggy &
will be very opinionated and strict, but already gave me enough structure to release 0.1.0 without much ceremony.
They're meant to solve these problems at a certain (fairly small) scale, so if you outgrow them, then hopefully that's a good thing.

## Install

Linux, macOS or another Unix. ptah needs GNU recutils; `ptah fix -write` needs
git.

```sh
go install github.com/ramblingenzyme/perankh/cmd/ptah@latest
go install github.com/ramblingenzyme/perankh/cmd/ra@latest
go install github.com/ramblingenzyme/perankh/cmd/thoth@latest
```

Invoke any of them without arguments to see what they can do.

## Tasks - ptah

Bring ptah your goals and the work they need. ptah remembers what's ready,
what's blocked and what it's all for.

```sh
ptah init                         # create tasks.rec here
ptah add -t Bug -P P1 fix login   # prints the new ID, e.g. k7m2
ptah ls                           # goals and what they need; or ptah tree
ptah search login                 # flat list of matches; -h for filters
ptah show k7m2                    # a task, its relations and notes
ptah next                         # the most urgent tasks ready to work on

ptah start k7m2                   # to Doing
ptah note k7m2 "stuck on CORS"    # dated note
ptah close k7m2 "fixed in 3f2a"   # to Done; the note is optional
ptah set k7m2 -l api "new title"  # change fields; an empty value clears one
ptah link k7m2 blocked-by x9pa    # or parent, related; unlink undoes it
```

`ptah <command> -h` lists a command's flags.

**Customizing.** ptah builds to your plans. Edit the top of `tasks.rec` to
change:

- **Statuses**, in workflow order. New tasks get the first one;
  `%ptah_closed` names the first that counts as closed.
- **Types**, like `Epic` and `Bug`. `%ptah_level` lines say which types can
  be parents of which.
- **Priorities**: a list, most urgent first, or a range like
  `%type: Priority range 1 100`. Add `%ptah_urgent: 100` if the high end is
  most urgent.
- **Your own fields**, like `%type: Estimate int`. Set them with
  `-f Estimate=3`.

**Merge conflicts.** If `tasks.rec` conflicts, ptah can mend it: run
`ptah fix -write`. You only have to settle fields that both sides changed.

## Decisions - ra

ra keeps your decisions in order: one markdown file each, in
[MADR](https://adr.github.io/madr/) format.

```sh
ra new Use Postgres             # 0001-use-postgres.md, proposed
ra supersede 1 Use SQLite       # replaces 0001
ra amend 2 Cache the database   # changes part of 0002, which still holds
ra check                        # broken statuses, links, missing sections, shared numbers
ra ls                           # every ADR with its title and status
ra renumber 0002-use-sqlite     # when a merge leaves two 0002s
```

Even ra can't accept a decision for you. To do that, change its `status` line to
`accepted`.

ra looks in `docs/adr`, `docs/decisions`, `doc/adr` and
`docs/architecture/decisions`, up to the repository root. To use another
directory, or one above the repository, put its path in a file named
`.adr-dir`.

## Changelog - thoth

Tell thoth about each change as you make it. thoth writes each one in its own
file, so branches don't conflict over the changelog. When you release, thoth
gathers them into `CHANGELOG.md`, in
[Keep a Changelog](https://keepachangelog.com/) format.

```sh
mkdir changes                                 # once, at the repository root
thoth add fixed patch Login no longer loops   # changes/fixed/login-no-longer-loops.md
thoth add changed major Timeout is now 30s    # major means breaking
thoth ls                                      # pending changes and the next version
thoth release -n                              # preview the release
thoth release                                 # pick the next version, or name one: release 1.0.0
thoth notes 1.3.0                             # one release's notes, for gh release create
thoth check                                   # malformed changes, non-version headings, misordered releases
```

- **Versions.** The largest pending change sets the next version. Before 1.0,
  each counts one level lower: a major change takes 0.4.2 to 0.5.0. thoth
  leaves going to 1.0 up to you. A version you name has to be a semantic
  version like 1.4.0, with no leading v.
- **Breaking changes.** A release lists major changes first, in their own
  section, each labelled with its category.
- **Categories.** Edit `changes/categories` to change them. The first
  `thoth add` creates it.
- **Past releases.** A released section is history: don't rewrite it. Put
  corrections in a new change. (thoth adds sections and never rewrites one,
  but doesn't check a hand edit against the tag — fix a typo if you must.)

## Agents

Ask your agent to run `ptah onboard`, `ra onboard` or `thoth onboard` and
follow the steps. From then on, the god you chose guides the agent at the start
of each session, through its `prime` command: how to work with it, and where
things stand.

Agents keep tasks up to date as you direct the work. They don't work through
the backlog on their own.
