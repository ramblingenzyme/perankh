---
bump: major
---
thoth release takes only a semantic version, like 1.4.0 or 1.4.0-rc.1, and refuses a leading v. It used to take 1.4, which it then couldn't bump, and v1.4.0. Versions already in CHANGELOG.md are still read as they are.
