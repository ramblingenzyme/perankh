# perankh

Plain-text project memory that people and agents keep together, committed
with the code it describes:

- **ptah** tracks tasks in a [GNU recutils](https://www.gnu.org/software/recutils/)
  file, `tasks.rec`.
- **ra** manages architecture decision records (ADRs); see [Decisions](#decisions).
- **thoth** keeps the changelog, one file per change; see [Changelog](#changelog).

## Install

Needs GNU recutils on `$PATH`, and git for `ptah fix -write`. Unix-like
systems only.

```sh
go install github.com/ramblingenzyme/perankh/cmd/ptah@latest
go install github.com/ramblingenzyme/perankh/cmd/ra@latest    # optional, for decision records
go install github.com/ramblingenzyme/perankh/cmd/thoth@latest # optional, for the changelog
```

Each prints its version with `-v` or `--version`.

## Tasks

```sh
ptah init                         # create tasks.rec here
ptah add -t Bug -P P1 fix login   # prints the new ID, e.g. k7m2
ptah ls                           # open tasks; -a for all, -q text, -f Name=value, -created/-closed ranges
ptah show k7m2                    # a task, its relations and notes
ptah next                         # what is ready to work on
ptah tree                         # goals and what they need
ptah board                        # kanban

ptah start k7m2                   # to InProgress
ptah note k7m2 stuck on CORS      # dated note
ptah close k7m2 fixed in 3f2a     # to Done; the note is optional
ptah set k7m2 -l api new title    # change fields; an empty value clears one
ptah edit k7m2                    # the whole task in $EDITOR
ptah link k7m2 blocked-by x9pa    # or parent, related; unlink undoes it
```

Run `ptah` for every command, and `ptah <command> -h` for its flags. ptah
finds `tasks.rec` from any subdirectory, and checks the whole file before
every command. `edit` opens with a guide to what each field accepts; if a
save is invalid, the editor reopens with the error at the top.

**Schema.** The descriptor at the top of `tasks.rec` is yours to edit:

- **Statuses** in workflow order. The first is the default for new tasks,
  and `%ptah_closed` marks the first closed one.
- **Types**, like `Epic` and `Bug`.
- **Priorities**, either an enum, most urgent first, or a range like
  `%type: Priority range 1 100`, with `%ptah_urgent: 100` if the high end
  is most urgent.
- **Levels**: `%ptah_level` lines say which types can be parents of which.
- **Fields of your own**, like `%type: Estimate int`, set with
  `-f Estimate=3`.

**Archive.** `ptah archive` moves closed tasks to `tasks-archive.rec`, so
they stop slowing every command down; `-before 2026-06-01` keeps recent
ones. `ptah show <id>` still finds an archived task, marked `(archived)`;
query the rest with `recsel`.

**Merging.** When a merge conflicts in `tasks.rec`, run `ptah fix -write`:
it merges task by task and field by field, and leaves conflict markers only
where both sides changed the same field. Run `ptah fix` without `-write`
any time to see what's wrong.

### Agents

ptah structures the work and you direct it: agents keep tasks in step with
what you ask for, and don't work through the backlog on their own.

To set up a repository, ask the agent to run `ptah onboard` and follow it.
It adds a session-start hook that runs `ptah prime`, which gives the agent
the workflow, the work in progress and the goals it serves. `ptah prime`
reads just as well for you.

## Decisions

`ra` keeps [MADR](https://adr.github.io/madr/) decision records: one
markdown file per decision. It needs only
the files, so it works without ptah. It finds them in the directory named by
an `.adr-dir` file (as [adr-tools](https://github.com/npryce/adr-tools)
does), or in `docs/adr`, `docs/decisions`, `doc/adr` or
`docs/architecture/decisions`.

```sh
ra new Use Postgres             # 0001-use-postgres.md, proposed
ra supersede 1 Use SQLite       # replaces 0001
ra amend 2 Cache the database   # changes part of 0002, which still holds
ra check                        # broken statuses and links, shared numbers
ra ls                           # every ADR with its title and status, no guidance
ra renumber 0002-use-sqlite     # when a merge leaves two 0002s
```

Each ADR's status is in its frontmatter: `proposed`, `accepted`,
`rejected`, `deprecated`, `superseded by [ADR-0002](0002-use-sqlite.md)`,
or `amended by` one or more such links. You accept an ADR by editing that
line; ra never does. For agents, `ra onboard` and `ra prime` work as
ptah's do. `ra ls` lists the same table `ra prime` shows for the decisions in
force, but every ADR and without the guidance.

## Changelog

`thoth` keeps `CHANGELOG.md` in [Keep a Changelog](https://keepachangelog.com/)
format without the merge conflicts: each change is its own file under
`changes/<category>/`, and a release collects them. It works inside a git
repository, with `changes/` at the root, and runs git only for `check`.

```sh
mkdir changes                            # once, at the repository root
thoth add fixed patch Login no longer loops   # changes/fixed/login-no-longer-loops.md
thoth add changed major Timeout is now 30s    # breaking: rendered as such
thoth ls                                 # pending changes and the next version
thoth release                            # bump the newest version; or release 1.0.0
thoth release -n                          # preview the section a release would write
thoth check                              # malformed entries, edited released sections
thoth notes 1.3.0                        # a released section's body, for gh release create
```

- **Categories** are listed in `changes/categories`, one per line in
  release order. The first `add` writes Keep a Changelog's six; edit it to
  add your own.
- **Link definitions**: if `CHANGELOG.md` ends in Keep a Changelog's
  `[1.2.0]: url` lines, `release` adds the matching line for the new version
  when it follows a compare or tag pattern; files without them are left
  alone.
- **Bumps** are `major`, `minor` or `patch`, chosen per change. `release`
  bumps the newest version by the largest. Before 1.0 each lands one level
  lower, so 0.4.2 with a major change becomes 0.5.0; 1.0 is a version you
  name.
- **Released sections** are history. `check` compares each with
  `CHANGELOG.md` at the git tag named by its version, and reports edits;
  a correction goes in a new change. Since that guard needs a tag, `release`
  prints the next step: `git tag VERSION` (or `gh release create VERSION
  --notes-file <(thoth notes VERSION)`, where `thoth notes` prints the
  section's body).

For agents, `thoth onboard` and `thoth prime` work as ptah's do.

## Design

How the code is laid out: [`docs/architecture.html`](docs/architecture.html).
Why it's that way: [`docs/adr/`](docs/adr/).
