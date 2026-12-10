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
