# Build/test helpers. Bare `just` runs the first recipe (install).

# Install the three binaries to $GOBIN.
install:
    go install ./cmd/ptah ./cmd/ra ./cmd/thoth

# The CI gate: lint then test.
check: lint test

# Build all three into the repo root (gitignored).
build:
    go build -o ptah ./cmd/ptah
    go build -o ra ./cmd/ra
    go build -o thoth ./cmd/thoth

# Remove the binaries `build` leaves in the repo root.
clean:
    rm -f ptah ra thoth

# Run every test; -count=1 because the tests shell out to recutils and git.
test:
    go test -count=1 ./...

# Coverage; internal/ is held to 100%.
cover:
    go test -count=1 -cover ./...

# Static checks; runs go vet and gofmt too.
lint:
    golangci-lint run

# Release a version, like 0.2.0: changelog, commit, tag, push, GitHub release.
[confirm("This pushes to main and publishes a GitHub release. Continue? [y/N]")]
release version: check
    #!/usr/bin/env bash
    set -euo pipefail
    version={{ quote(trim_start_match(version, "v")) }}
    if [ "$(git branch --show-current)" != main ] || [ -n "$(git status --porcelain)" ]; then
        echo "release from main, with everything committed" >&2
        exit 1
    fi
    gh auth status >/dev/null
    git pull --ff-only
    go run ./cmd/thoth release "$version"
    git add CHANGELOG.md changes
    git commit -m "Release $version"
    git tag "v$version"
    git push --atomic origin main "v$version"
    go run ./cmd/thoth notes "$version" | gh release create "v$version" --verify-tag --title "v$version" --notes-file -
