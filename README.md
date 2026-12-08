# rt

Task tracking in a [GNU recutils](https://www.gnu.org/software/recutils/) file,
`tasks.rec`, committed with the project it tracks. Plain text: diff it, merge
it, query it with `recsel`.

## Install

Needs GNU recutils on `PATH`, and git for `rt fix -write`. Unix-like systems
only: locking uses `flock`, and `$EDITOR` runs through `sh`.

```sh
go install ./cmd/rt
go install ./cmd/ra   # optional: decision records, see Decisions
```

## Usage

```sh
rt init                        # create tasks.rec here
rt onboard                     # setup steps for an agent; see Agents
rt add -t Bug -l ui fix login  # prints the new ID, e.g. k7m2; flags go
                               # anywhere, also -P priority, -p parent,
                               # -b blocker, -d description,
                               # -f Field=value for fields you add
rt ls                          # open tasks; -a all, -s status, -t type,
                               # -P priority, -l label, -p parent,
                               # -rec raw records
rt show k7m2                   # a task and its relations; -rec raw record
rt next                        # open, unblocked, no open children; -rec
rt prime                       # where things stand, for a session's start
rt board                       # kanban; closed statuses share a column
rt tree                        # goals and what they need, start work last
rt graph | dot -Tsvg > g.svg   # whole graph as DOT; -a includes closed
rt mv k7m2 InProgress
rt set k7m2 -l api new title   # no editor; also -t, -d, -f, -L drops
                               # a label; an empty value clears it
rt note k7m2 stuck on CORS     # append a dated note; show lists them
rt edit k7m2                   # in $VISUAL or $EDITOR; needs a terminal
                               # unless RT_EDIT_NO_TTY=1
rt link k7m2 blocked-by x9pa   # or parent, related; unlink undoes
rt rm k7m2                     # children stay; -r deletes them too
rt archive -before 2026-06-01  # move closed tasks to tasks-archive.rec
rt archive k7m2 p3x9           # only these closed tasks
rt fix                         # report problems and what -write would repair
```

`rt` finds `tasks.rec` by walking up from the current directory, stopping at
the repository root, and checks the whole file before every command. Writes
take a lock, so scripts can run `rt` in parallel. An invalid edit reopens the
editor with the error; empty the file to cancel.

## Agents

rt structures the work; you direct it. Agents keep the structure in step
with what you ask for and use it as context; they don't work through the
backlog on their own.

To set a repository up, have the agent run `rt onboard`: it prints the
steps, including the session-start hook, for the agent to carry out where
you can see them, and ends with building the first goals together. `rt init`
never touches your agent files.

`rt prime` prints where things stand: how to keep the structure in step,
the tasks in progress with their notes, and the goals that work belongs to.
The hook feeds it to the agent at every session start; it reads just as
well when you run it yourself.

## Schema

The descriptor at the top of `tasks.rec` is the schema. Edit it:

- `%type: Status enum ...`: order is workflow order, the first is the
  default. `%rt_closed` names the first closed status. Closing a task
  stamps `Closed` with the date; reopening clears it.
- `%type: Type enum ...`: your types.
- `%type: Priority enum ...`: most urgent first. `next`, `ls` and `board`
  sort by it within a status; unset sorts last. Files from before rt had
  priorities lack the line: add it to use `-P`. To require one on every
  task, add `Priority` to `%mandatory`, after giving existing tasks one.
- `%rt_level`: one line per level, top first. A parent must sit on a higher
  level than its child. Unlisted types nest anywhere.
- Your own fields: declare them, e.g. `%type: Estimate int`, then set them
  with `-f Estimate=3` on `add` and `set`. recutils checks the values;
  enum errors list the accepted ones.
- Any `%constraint` you add is enforced on every write.

## Relations

- `parent`: one per task.
- `blocked-by`: any number, stored on the waiting task.
- `related`: symmetric.

`link` refuses missing tasks, cycles and level breaks. Problems from hand
edits or merges get a warning on every command until fixed.

## Archive

`rt archive` moves closed tasks into `tasks-archive.rec`, next to
`tasks.rec`, so every command stops re-reading them; `-before` keeps recent
closes, and IDs archive only those tasks. A closed task whose children are
still in `tasks.rec` stays with them; named by ID, it's refused until you
name the children too. Links from remaining tasks to archived ones are
dropped, as `rm` drops them; the archived tasks keep their own. `rt`
doesn't read the archive beyond keeping new IDs clear of it: query it with
`recsel tasks-archive.rec`. Because of that check, commands that create IDs
(`add`, and `fix -write` when it renames a duplicate) refuse to run while
the archive has unresolved merge conflicts.

## Merging

Two branches that each add a task conflict at the end of `tasks.rec`.
Mid-merge, run `rt fix -write`: it merges by task and field instead of by
line. Only a field both sides changed differently stays conflicted, between
`<<<<<<< ours (rt)` and `>>>>>>> theirs (rt)`. Fix it, run `rt fix`, then
`git add tasks.rec`.

`rt fix -write` also gives duplicate IDs fresh ones, drops links to deleted
tasks, and clears `Closed` on tasks a merge reopened. A duplicate something links to is ambiguous: rename one copy
by hand. Cycles and level breaks are reported, not fixed.

## Decisions

`ra`, built from this repository too, keeps architecture decision records:
[MADR](https://adr.github.io/madr/) markdown files in `docs/adr`, one per
decision that is expensive to reverse. It needs nothing but the files, so it
works in repositories that don't use rt.

```sh
ra new Use Postgres            # docs/adr/0001-use-postgres.md, proposed
ra supersede 1 Use SQLite      # new proposed ADR; 0001's status becomes
                               # superseded by [ADR-0002](0002-use-sqlite.md)
ra amend 2 Cache the database  # new proposed ADR; 0002 stays in force and
                               # its status lists amendments: amended by
                               # [ADR-0003](0003-cache-the-database.md)
ra renumber 0002-use-sqlite    # after a merge left two 0002s
ra check                       # statuses, supersede links, shared numbers
ra prime                       # agent guidance and the decisions in force
ra onboard                     # setup steps for an agent
```

The status lives in YAML frontmatter, as MADR writes it: `proposed`,
`accepted`, `rejected`, `deprecated`, `superseded by [ADR-NNNN](file.md)`, or
`amended by` one or more such links, comma-separated. MADR leaves room for
statuses of your own; `amended by` is ra's, for a decision that still holds
with changes.
A person accepts an ADR by editing that line; ra never does. Supersede links
name the file, not just the number, so when two branches both add 0002,
`ra renumber` rewrites every link to the one you move. Prose like "see ADR 2"
can't be told apart, so renumber lists those lines for you instead.

`ra prime` lists accepted and proposed ADRs by title, with no per-file scope:
the agent judges which bear on its work, and a title can't go stale the way a
list of paths does.

## Design decisions

How the code is laid out: [`docs/architecture.html`](docs/architecture.html).
Why it's that way: [`docs/adr/`](docs/adr/).
