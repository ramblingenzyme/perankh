# rt

Task tracking in a [GNU recutils](https://www.gnu.org/software/recutils/) file,
`tasks.rec`, committed with the project it tracks. Plain text: diff it, merge
it, query it with `recsel`.

## Install

Needs GNU recutils on `PATH`, and git for `rt fix -write`.

```sh
go install ./cmd/rt
```

## Usage

```sh
rt init                        # create tasks.rec here
rt add -t Bug -l ui fix login  # prints the new ID, e.g. k7m2; flags go
                               # anywhere, also -p parent, -d description
rt ls                          # open tasks; -a all, -s status, -t type,
                               # -l label, -p parent, -rec raw records
rt show k7m2                   # a task and its relations
rt next                        # open, unblocked, no open children
rt board                       # kanban; closed statuses share a column
rt mv k7m2 InProgress
rt edit k7m2                   # in $VISUAL or $EDITOR
rt link k7m2 blocked-by x9pa   # or parent, related; unlink undoes
rt rm k7m2                     # children stay; -r deletes them too
rt fix                         # report problems and what -write would repair
```

`rt` finds `tasks.rec` by walking up from the current directory and checks
the whole file before every command. Writes take a lock, so scripts can run
`rt` in parallel. An invalid edit reopens the editor with
the error; empty the file to cancel.

## Schema

The descriptor at the top of `tasks.rec` is the schema. Edit it:

- `%type: Status enum ...`: order is workflow order, the first is the
  default. `%rt_closed` names the first closed status. Closing a task
  stamps `Closed` with the date; reopening clears it.
- `%type: Type enum ...`: your types.
- `%rt_level`: one line per level, top first. A parent must sit on a higher
  level than its child. Unlisted types nest anywhere.
- Any `%constraint` you add is enforced on every write.

## Relations

- `parent`: one per task.
- `blocked-by`: any number, stored on the waiting task.
- `related`: symmetric.

`link` refuses missing tasks, cycles and level breaks. Problems from hand
edits or merges get a warning on every command until fixed.

## Merging

Two branches that each add a task conflict at the end of `tasks.rec`.
Mid-merge, run `rt fix -write`: it merges by task and field instead of by
line. Only a field both sides changed differently stays conflicted, between
`<<<<<<< ours` and `>>>>>>> theirs`. Fix it, run `rt fix`, then
`git add tasks.rec`.

`rt fix -write` also gives duplicate IDs fresh ones, drops links to deleted
tasks, and clears `Closed` on tasks a merge reopened. A duplicate something links to is ambiguous: rename one copy
by hand. Cycles and level breaks are reported, not fixed.

## Design decisions

See [`docs/adr/`](docs/adr/).
