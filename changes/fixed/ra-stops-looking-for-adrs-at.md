---
bump: patch
---
ra stops looking for ADRs at the repository root. In a repository without any, it used to read and write those of a project in a directory above. To share ADRs kept above the repository, put their path in .adr-dir.
