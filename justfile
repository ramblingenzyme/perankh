install:
    go install ./cmd/ptah ./cmd/ra ./cmd/thoth
lint:
    golangci-lint run
