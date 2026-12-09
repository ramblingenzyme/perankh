# AGENTS.md

perankh holds three tools: ptah (`cmd/ptah`), a task tracker over a GNU
recutils file, ra (`cmd/ra`), for MADR decision records, and thoth
(`cmd/thoth`), for the changelog. None calls another; code they have in
common lives in `internal/`, one package per concern.
Read [`docs/architecture.html`](docs/architecture.html) for how the code is
laid out, and [`docs/adr/`](docs/adr/) for why.

## Build and test

- Needs GNU recutils and git on `PATH`; graphviz (`dot`) is optional.
  Unix-like systems only.
- Test: `go test -count=1 ./...`. `-count=1` because the tests shell out to
  recutils and git, which Go's test cache doesn't track.
- Build: `go build -o /tmp/ptah ./cmd/ptah`, `go build -o /tmp/ra ./cmd/ra`
  and `go build -o /tmp/thoth ./cmd/thoth`.
  A bare `go build ./...` writes binaries into the repository root; don't
  leave them there.
- Lint: `golangci-lint run` (v2; config in `.golangci.yml`). It runs
  `go vet` and checks `gofmt`, so it replaces running those by hand.

## Tests

Tests are end to end: `TestMain` builds the binary with `e2e.Main`, and
each test drives it in a temporary project through `internal/e2e`'s
helpers. Add new tests the same way, not as unit tests of internal
functions. To simulate a hand edit or a git merge, change
`tasks.rec` behind ptah's back with the `recset` helper. Merge tests build a
real git repository with `gitRepo`.

The packages under `internal/` are the exception: their exported functions
are their whole interface, so their own tests call them directly, and keep
`go test -cover ./internal/...` at 100%. The tools' tests can't count
toward it, since the code runs in a child process. To see what they do
cover, run them with `GOCOVERDIR=/tmp/cov` and read the result with
`go tool covdata percent -i /tmp/cov`.

## Rules that aren't obvious from the code

- Writes go through `db.transaction`, never straight to `tasks.rec`. The
  exceptions are `fix -write`'s merge and `archive`, and both are justified
  in their ADRs.
- A command changes a task by handing the new record to `db.change`, which
  checks enum values, stamps `Closed`, and runs `db.replace` in a
  transaction. `replace` touches only values that differ, so `tasks.rec`
  diffs stay reviewable. Don't rewrite whole records or call `recset`
  from a command.
- An ID may be spliced into a recutils expression only after checking it
  belongs to an existing task (see `db.set`).
- Commands an agent may run must never wait on a terminal: `edit` refuses
  without one, and `rm -r` cancels when stdin gives no answer.
- Accepted ADRs are immutable. A changed decision gets a new ADR, and the
  old one's status line points at it.
- ra changes an existing ADR only through `files.Write`, which renames into
  place, and only its status line or links to a renumbered file. The prose
  is the user's.
- thoth writes `CHANGELOG.md` only through `files.Write`, and only to add a
  release's section above the others. A released section is never
  rewritten: `check` compares it against its git tag.

## Text that explains ptah

Agents learn ptah from its own output, not from this repository, so that output
is part of every change, not a follow-up. When you add or change a command,
flag, field or workflow, update in the same change whichever of these it
touches:

- **The `commands` table** in `main.go`: its argument line and summary are
  what `ptah` with no arguments prints, and the usage line a misused command
  shows.
- **Flag descriptions** (`fl.String("t", "", "...")`): what `ptah <command>
  -h` prints. Say what an empty value does where it means something, like
  clearing a field.
- **Error messages**: when a value is refused, list the accepted ones and,
  if there's a better command for the job, name it (like `edit` pointing
  at `set` and `note`). An agent should be able to fix its call from the
  error alone.
- **`ptah prime`'s workflow** (`workflow` in `agent.go`): the only place the
  agent workflow is written down. Change it when a change affects how work
  should be done, not just what's possible: a new step, a better command
  for a step, a rule agents keep breaking. Keep it to one line per rule,
  and take status names from the schema, never hard-coded.
- **`ptah onboard`'s steps** (`agent.go`): when setting up a repository
  changes, such as a new file to commit or a new hook.
- **`README.md`** (the usage block and any section the change affects) and
  **`docs/architecture.html`** (the file map, command table and flows).

The same holds for ra and thoth: each one's command table (`tool` in
`main.go`), error messages, `prime` guidance and `onboard` steps, all in
its own `cmd/` directory.

Check what an agent would see: run `/tmp/ptah`, `/tmp/ptah <command> -h` and
`/tmp/ptah prime` in a scratch project and read the output cold. Where it
matters, assert the text in the end-to-end tests, as `TestPrime` does.
For ra and thoth, the same with `/tmp/ra` and `/tmp/thoth`.
