# Changelog

## [0.2.0] - 2026-12-28

### Breaking changes

- **Changed:** ptah ls prints the goal tree, the same as ptah tree. The flat list moved to ptah search, with its filters and -rec; the text to look for is now an argument instead of -q. Tasks with no links are sorted in with the goals instead of under a Standalone heading.
- **Removed:** ptah archive, and ptah show finding archived tasks. Closed tasks stay in tasks.rec; an existing tasks-archive.rec is left alone and still reads with recsel.
- **Removed:** ptah board and ptah graph. ptah ls shows the same tasks as a tree, and ptah search filters them.
- **Removed:** ptah edit. ptah set changes the title, type, priority, labels, description and project fields; for anything else, edit tasks.rec by hand and check it with ptah fix.

### Added

- ptah, ra and thoth print their command list for -h and --help, to stdout.
- ra check validates the MADR section skeleton: required headings present and in order

### Changed

- ptah init names the started status Doing instead of InProgress. Existing projects keep the statuses in their tasks.rec.
- ptah next lists only the ready tasks tied for first on status and priority, and counts the rest; -rec still prints every ready task.
- ptah refuses a tasks.rec whose %type: Id differs from the one ptah init writes, since new IDs are drawn from that set and IDs are only quoted safely because nothing else matches it.
- ptah's command list is grouped by what the commands are for, and puts commands that take the same arguments on one line: ls|tree and link|unlink.
- ptah tree and prime's goals put each task's ID, status, priority and type in columns left of the tree, in the same order as ptah search; search, show and rm -r leave out the type column when no task has a type.
- thoth release lists breaking changes first, in their own section, each labelled with its category.

### Fixed

- thoth commands now apply the same rules: check reports a ## heading that isn't a version; release refuses anything check reports, including repeated or misordered release sections it used to let through; add refuses a change check would reject; and ls and prime show the release thoth release would make, or why it would refuse.
- thoth release's next steps commit CHANGELOG.md and changes/ before tagging. They used to go straight to git tag, which tagged the commit before the release.

## [0.1.0] - 2026-12-11

### Added

- prime and onboard commands that brief agents on each tool
- ptah: task tracking in a recutils file committed with the code
- ra: MADR decision records with supersede, amend and renumber
- thoth: changelog entries as files, collected at release
